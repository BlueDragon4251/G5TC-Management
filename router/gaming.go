package main

import (
 "errors"
 "fmt"
 "net/netip"
 "os"
 "strings"
 "time"
)

// A profile belongs to this router only. Zero minutes means until stopped.
// The original game action stays at 15 min and never arms a profile.
type gameProfile struct{
 MAC string
 Down,Up,Minutes int
 Adaptive,Auto bool
}
func (g gameProfile) valid()bool{
 return g.MAC!=""&&normalizeMAC(g.MAC)==g.MAC&&g.Down>=2&&g.Down<=2000&&g.Up>=2&&g.Up<=2000&&
  (g.Minutes==0||g.Minutes==15||g.Minutes==60||g.Minutes==180)
}
type gameMetrics struct{
 Ping,Idle,Extra,Loss int
 Down,Up int
 LoadDown,LoadUp int64
 Adaptive bool
 State string
}
type gameView struct{
 Profile *gameProfile
 Active *gameMetrics
 Probe probeResult
 Status string
 Sources map[string]string
 Diagnostic string
}
type gameEdge struct{
 mac string
 hits,misses int
 latched bool
}
func (e *gameEdge) observe(mac string,online bool)bool{
 if e.mac!=mac{*e=gameEdge{mac:mac}}
 if !online{
  e.hits=0;e.misses=min(4,e.misses+1)
  if e.misses>=4{e.latched=false}
  return false
 }
 e.misses=0;e.hits=min(2,e.hits+1)
 if e.hits<2||e.latched{return false}
 e.latched=true
 return true
}
type gameControl struct{
 edge gameEdge // changed only under center.change
 note string
 probe probeResult // protected by sessionMu
 lastProbe time.Time
}
func (m *manager) gamingView()*gameView{
 n:=&m.center
 n.change.Lock();defer n.change.Unlock()
 p,_:=preferences()
 v:=&gameView{Profile:p.Game,Status:n.gaming.note}
 n.mu.Lock();v.Diagnostic=n.diagnostic;v.Sources=n.rateSources;n.mu.Unlock()
 n.sessionMu.Lock();defer n.sessionMu.Unlock()
 v.Probe=n.gaming.probe
 if s:=n.session;s!=nil&&s.Kind=="game"{a:=s.adjust.gameMetrics;v.Active=&a}
 return v
}
func (m *manager) gamingChange(q netCommand,p netPrefs)error{
 n:=&m.center
 if q.Kind=="game-disarm"{
  if p.Game==nil{return nil}
  g:=*p.Game;g.Auto=false;p.Game=&g
  if e:=savePreferences(p);e!=nil{return e}
  n.gaming.edge=gameEdge{};n.gaming.note=""
  return nil
 }
 if q.Game==nil||!q.Game.valid()||q.Game.MAC!=q.MAC{return errors.New("Gaming-Profil ungültig")}
 g:=*q.Game
 addr,e:=netip.ParseAddr(q.IP)
 if e!=nil||!validIP(m.c,addr)||addr.As4()[3]==254{return errors.New("LAN-Adresse prüfen")}
 l,e:=m.identifyIP(addr)
 if e!=nil||l.MAC!=g.MAC{return errors.New("Gerät über DHCP und Nachbartabelle bestätigen")}
 if q.Kind=="game-start"{
  blocked,err:=m.run("ipset","list",holdSet)
  if err==nil&&strings.Contains(strings.ToLower(blocked),g.MAC){return errors.New("Gerät gesperrt")}
 }
 if g.Auto&&!p.Known[g.MAC]{return errors.New("Gerät zuerst als bekannt markieren")}
 if q.Kind=="game-start"{
  if e=m.startGame(g,q.IP);e!=nil{return e}
 }
 p.Game=&g
 if e=savePreferences(p);e!=nil{
  if q.Kind=="game-start"{_ = m.stopSession("game")}
  return e
 }
 // Saving a profile while the PC is on must not trigger a new session.
 n.gaming.edge=gameEdge{mac:g.MAC,latched:true}
 n.gaming.note=""
 if g.Auto{n.gaming.note="Bereit für die nächste Verbindung"}
 return nil
}
func (m *manager) startGame(g gameProfile,ip string)error{
 if !g.valid(){return errors.New("Profil prüfen")}
 id,e:=randomToken();if e!=nil{return e}
 s:=&netSession{Kind:"game",WAN:wan(m),MAC:g.MAC,IP:ip,ID:id,Up:g.Up,Down:g.Down,Minutes:g.Minutes}
 s.adjust=newTuner(g)
 _,e=m.openSession(s,"")
 return e
}

func hasReachable(out string)bool{
 for _,s:=range strings.Fields(out){if s=="REACHABLE"{return true}}
 return false
}

// DHCP alone can outlive a power-off. A fresh neighbour state or a reply
// plus a matching MAC is required. Never infer presence from a stale lease.
func (m *manager) gamePresent(ip netip.Addr,mac string)bool{
 if !validIP(m.c,ip)||ip.As4()[3]==254{return false}
 out,e:=m.run("ip","-4","neigh","show","to",ip.String(),"dev",iface)
 if e!=nil{return false}
 if neighborMAC(out,ip)==mac&&hasReachable(out){return true}
 e=m.cmd("ping","-I",iface,"-c","1","-W","1",ip.String())
 after,err:=m.run("ip","-4","neigh","show","to",ip.String(),"dev",iface)
 return err==nil&&neighborMAC(after,ip)==mac&&(e==nil||hasReachable(after))
}
func (m *manager) gameAuto(){
 n:=&m.center
 if !n.change.TryLock(){return}
 defer n.change.Unlock()
 p,e:=preferences();if e!=nil{return}
 g:=p.Game
 if g==nil||!g.Auto||!g.valid()||!p.Known[g.MAC]{return}
 if !n.sessionMu.TryLock(){return}
 busy:=n.session!=nil||n.gaming.probe.Running
 n.sessionMu.Unlock()
 if busy{return}
 if site,e:=readTrim(ad+"/site");e!=nil||site!=m.c.House{return}
 lm,e:=m.leaseMap();if e!=nil{return}
 l,found:=lm[g.MAC]
 online:=found&&m.gamePresent(l.IP,g.MAC)
 if !n.gaming.edge.observe(g.MAC,online){
  if !n.gaming.edge.latched{n.gaming.note="Warte auf Gaming-Gerät"}
  return
 }
 if !maintenanceWindow(time.Now())||backupBusy(){n.gaming.edge.latched=false;return}
 // Re-check that this IP still represents exactly the saved device.
 checked,e:=m.identifyIP(l.IP)
 if e!=nil||checked.MAC!=g.MAC{n.gaming.edge.latched=false;return}
 blocked,err:=m.run("ipset","list",holdSet)
 if err==nil&&strings.Contains(strings.ToLower(blocked),g.MAC){n.gaming.note="Start übersprungen · Gerät gesperrt";return}
 if e=m.startGame(*g,l.IP.String());e!=nil{n.gaming.note="Autostart fehlgeschlagen · "+e.Error();event(n.gaming.note);return}
 n.gaming.note="Autostart bereit nach erneuter Verbindung"
}

// Only react to repeated latency increases under measurable load.
// Integer Mbps caps never exceed the saved ceilings or fall below half.
type tuner struct{
 gameMetrics
 maxDown,maxUp,highD,highU,goodD,goodU int
 prev volume
 at time.Time
 idleHistory []int
}
func newTuner(g gameProfile)tuner{
 return tuner{gameMetrics:gameMetrics{Idle:-1,Ping:-1,Loss:-1,Extra:-1,Down:g.Down,Up:g.Up,LoadDown:-1,LoadUp:-1,Adaptive:g.Adaptive,State:"Warte auf Ruhemessung"},maxDown:g.Down,maxUp:g.Up}
}
func adaptLimit(cap,ceiling int,kbps int64,extra int,high,good *int)int{
 loaded:=kbps>=int64(cap)*500
 if !loaded||extra<0{*high=0;*good=0;return cap}
 if extra>=30{
  *good=0;(*high)++
  if *high>=2{*high=0;return max(2,(ceiling+1)/2,cap-max(1,cap/10))}
 }else if extra<=10{
  *high=0;(*good)++
  if *good>=3{*good=0;return min(ceiling,cap+max(1,ceiling/20))}
 }else{*high=0;*good=0}
 return cap
}
func (t *tuner)update(ping,loss int,down,up int64){
 t.Ping=ping;t.Loss=loss;t.LoadDown=down;t.LoadUp=up;t.Extra=-1
 t.State="Warte auf Ruhemessung"
 switch{
 case ping<0||loss!=0||down<0||up<0:
  t.State="Messung unvollständig · Limits bleiben gleich"
 case down<int64(t.Down)*100&&up<int64(t.Up)*100:
  t.idleHistory=append(t.idleHistory,ping)
  if len(t.idleHistory)>12{t.idleHistory=t.idleHistory[1:]}
  if len(t.idleHistory)>=2{
   t.Idle=t.idleHistory[0]
   for _,v:=range t.idleHistory{t.Idle=min(t.Idle,v)}
   t.State="Geringe Last · Referenz erfasst"
  }
 case t.Idle>=0:
  t.State="Mittlere Last"
  if down>=int64(t.Down)*500||up>=int64(t.Up)*500{
   t.Extra=max(0,ping-t.Idle);t.State="Unter Last"
   if t.Extra>=30{t.State="Mehr Latenz unter Last · mögliches Bufferbloat"}
  }
 }
 if !t.Adaptive{return}
 t.Down=adaptLimit(t.Down,t.maxDown,down,t.Extra,&t.highD,&t.goodD)
 t.Up=adaptLimit(t.Up,t.maxUp,up,t.Extra,&t.highU,&t.goodU)
}
func (m *manager) changeLimit(dev string,mbps int)error{
 if (dev!=iface&&!allowedWAN(dev))||mbps<2||mbps>2000{return errors.New("Unzulässiges Limit")}
 out,e:=m.run("tc","qdisc","show","dev",dev)
 if e!=nil||!strings.Contains(out,"htb 5a1: root"){return errors.New("Gaming-Klasse fehlt")}
 cap:=fmt.Sprint(mbps)+"mbit"
 for _,v:=range []struct{id,parent,rate,extra string}{
  {"1","5a1:",cap,""},{"10","5a1:1",fmt.Sprint(mbps*500)+"kbit"," prio 0"},{"20","5a1:1",fmt.Sprint(mbps*500)+"kbit"," prio 1"},
 }{
  if m.netExec("tc class change dev "+dev+" parent "+v.parent+" classid 5a1:"+v.id+" htb rate "+v.rate+" ceil "+cap+v.extra)!=nil{return errors.New("Anpassung nicht möglich")}
 }
 return nil
}
func (m *manager) watchGame(s *netSession){
 n:=&m.center;absent:=0
 for{
  time.Sleep(8*time.Second)
  n.sessionMu.Lock();current:=n.session==s;n.sessionMu.Unlock()
  if !current{return}
  ip:=netip.MustParseAddr(s.IP)
  l,err:=m.identifyIP(ip)
  ok:=(s.End.IsZero()||time.Now().Before(s.End))&&wan(m)==s.WAN
  if err==nil&&l.MAC!=s.MAC{ok=false}
  if err!=nil||!m.gamePresent(ip,s.MAC){absent++}else{absent=0}
  if absent>=3{ok=false}
  now:=time.Now();vol:=wanBytes(s.WAN)
  raw,_:=m.run("ping","-c","2","-W","1","1.1.1.1")
  ping,_,loss:=pingStats(raw,2)
  n.sessionMu.Lock()
  if n.session!=s{n.sessionMu.Unlock();return}
  if !s.End.IsZero()&&!time.Now().Before(s.End){ok=false}
  if ok{
   t:=&s.adjust
   down,up:=int64(-1),int64(-1)
   if !t.at.IsZero(){
    dt:=now.Sub(t.at).Seconds()
    down=rate(t.prev.rx,vol.rx,dt);up=rate(t.prev.tx,vol.tx,dt)
   }
   t.prev=vol;t.at=now
   d,u:=t.Down,t.Up
   t.update(ping,loss,down,up)
   if (d!=t.Down&&m.changeLimit(iface,t.Down)!=nil)||(u!=t.Up&&m.changeLimit(s.WAN,t.Up)!=nil){
    event("Gaming · Anpassung fehlgeschlagen, Sitzung wird beendet");ok=false
   }
  }
  if !ok{_ = m.finishSession(s);n.sessionMu.Unlock();return}
  n.sessionMu.Unlock()
 }
}

func gameDiagnostic(wifi stationMap,counts map[string]volume,rows []netDevice,flows bool)string{
 measured,counters,ipCounters,idle:=0,0,0,0
 for _,s:=range wifi{if s[1]!=""{measured++}}
 for _,r:=range rows{
  if _,ok:=counts[r.MAC];ok{counters++}
  if _,ok:=counts[r.IP];ok{ipCounters++}
  if r.Down==0&&r.Up==0{idle++}
 }
 source:="IPv4-Tabelle nicht lesbar"
 if flows{source=fmt.Sprintf("IPv4-Zähler bei %d Geräten",ipCounters)}
 return fmt.Sprintf("%d direkte WLAN-Stationen · %d mit Empfangswert · %d mit WLAN-Zählern\n%s · %d mit unter 1 kbit/s in beiden Richtungen",len(wifi),measured,counters,source,idle)
}

func (m *manager) launchProbe()error{
 n:=&m.center;n.sessionMu.Lock();defer n.sessionMu.Unlock()
 if n.session!=nil||n.gaming.probe.Running||!maintenanceWindow(time.Now())||backupBusy(){return errors.New("Sitzung oder Wartung aktiv")}
 if _,e:=os.Lstat(sessionPath);!os.IsNotExist(e){return errors.New("Alte Sitzung prüfen")}
 if time.Since(n.gaming.lastProbe)<time.Minute{return errors.New("Bitte eine Minute zwischen zwei Tests warten")}
 w:=wan(m);if !allowedWAN(w){return errors.New("Kein Mobilfunk-WAN")}
 n.gaming.probe=probeResult{Running:true};n.gaming.lastProbe=time.Now()
 go func(){
  v:=measureLine()
  if wan(m)!=w{v=probeResult{Error:"WAN gewechselt · erneut messen"}}
  v.At=time.Now().Unix()
  n.sessionMu.Lock();n.gaming.probe=v;n.sessionMu.Unlock()
 }()
 return nil
}

// Prefer station totals. Fall back independently in each direction on
// counter reset or a stalled WLAN driver. Never sum overlapping sources.
func deviceRates(prev,cur map[string]volume,mac,ip string,secs float64)(int64,int64,string){
 read:=func(key string)(int64,int64){
  a,first:=prev[key];b,second:=cur[key]
  if key==""||!first||!second{return -1,-1}
  return rate(a.rx,b.rx,secs),rate(a.tx,b.tx,secs)
 }
 wd,wu:=read(mac);fd,fu:=read(ip)
 pick:=func(w,f int64)(int64,string){
  if f>=0&&(w<0||w==0&&f>0){return f,"IPv4"}
  if w>=0{return w,"WLAN"}
  return -1,""
 }
 d,ds:=pick(wd,fd);u,us:=pick(wu,fu)
 if ds==""&&us==""{
  if _,ok:=cur[mac];ok{return d,u,"WLAN-Zähler · Vergleich fehlt"}
  if _,ok:=cur[ip];ok{return d,u,"IPv4-Zähler · Vergleich fehlt"}
  return d,u,"Kein auslesbarer Zähler"
 }
 if ds==us{return d,u,ds+"-Zähler"}
 if ds==""{return d,u,"↑ "+us+"-Zähler"}
 if us==""{return d,u,"↓ "+ds+"-Zähler"}
 return d,u,"↓ "+ds+" · ↑ "+us
}
