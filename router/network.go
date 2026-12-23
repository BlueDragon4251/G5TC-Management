package main

import (
 "bufio"
 "context"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "net/netip"
 "os"
 "os/exec"
 "sort"
 "strconv"
 "strings"
 "sync"
 "time"
)

const netPrefsFile=base+"/network.json"
const trendFile=base+"/network-trends.json"
type netPrefs struct {
 Monitor,Security,AutoBlock,Mirror,Exit bool
 Known map[string]bool
 Laptops map[string]laptopPair `json:",omitempty"`
 PCs map[string]string
}
type netCommand struct{
 Confirm,Enable bool
 Laptop string `json:",omitempty"`
 Kind,MAC,IP,Hash string
 Up,Down int
}
type netDevice struct {
 MAC,IP,Name,Link,Signal string
 Active,Known,Blocked,Paired bool
 Down,Up int64
 Computer *pcStatus
}
type netPoint struct {
 At int64
 Ping,Jitter,Loss,Peer int
 Down,Up int64
 Band,Cell,RSRP,RSRQ,SINR,WAN string
}
type netPeriod struct{
 Days,Samples,Probes,Changes int
 Ping,Loss,Jitter,Down,Up int64
}
type netView struct{
 Monitor,Security,AutoBlock,Mirror,Exit,WG,TC,Accounting,Synced bool
 Laptops []laptopView `json:",omitempty"`
 Devices []netDevice
 Now netPoint
 Trend []netPoint
 Periods []netPeriod
 Copy,Received,Mode,DNS,Fault,Hint string
 Free int64
}
type networkCenter struct {
 mu,change sync.Mutex
 view netView
 previous map[string]volume
 measured,lastView time.Time
 laptopLive map[string]*laptopState
 computers map[string]*pcState
 security edge
 lastDNS time.Time
 copyMu sync.Mutex
 sending sync.Mutex
 sessionMu sync.Mutex
 session *netSession
}
func preferences()(netPrefs,error){
 var p netPrefs
 b,e:=os.ReadFile(netPrefsFile)
 if !os.IsNotExist(e)&&(e!=nil||len(b)>131072||json.Unmarshal(b,&p)!=nil){return p,errors.New("Netzwerkeinstellungen nicht lesbar")}
 if p.Known==nil{p.Known=map[string]bool{}}
 if p.Laptops==nil{p.Laptops=map[string]laptopPair{}}
 if p.PCs==nil{p.PCs=map[string]string{}}
 return p,nil
}
func savePreferences(p netPrefs)error{
 if len(p.Laptops)>16||len(p.Known)>1024||len(p.PCs)>32{return errors.New("Gerätelimit erreicht")}
 b,_:=json.Marshal(p);return atomic(netPrefsFile,b)
}
func (m *manager) netChange(q netCommand)error{
 n:=&m.center
 n.change.Lock();defer n.change.Unlock()
 if site,e:=readTrim(ad+"/site");e!=nil||site!=m.c.House||!q.Confirm{return errors.New("Standort oder Bestätigung fehlt")}
 p,e:=preferences();if e!=nil{return e}
 switch q.Kind{
 case "laptop-pair","laptop-lock","laptop-shutdown","laptop-remove","laptop-cancel":return m.laptopCommand(q,p)
 case "monitor":p.Monitor=q.Enable
 case "security":
  p.Security=q.Enable
  if !q.Enable{p.AutoBlock=false}
 case "auto":
  if q.Enable{
   if !p.Security{return errors.New("Sicherheit zuerst aktivieren")}
   lm,e:=m.leaseMap();if e!=nil||len(lm)==0{return errors.New("DHCP-Bestand fehlt")}
   if e=m.quarantineReady();e!=nil{return e}
   for mac:=range lm{p.Known[mac]=true}
  }
  p.AutoBlock=q.Enable
 case "mirror":p.Mirror=q.Enable
 case "exit":
  p.Exit=q.Enable
  if !q.Enable{if e=m.stopSession("server");e!=nil{return e}}
 case "copy":
  if !p.Mirror||m.cluster==nil{return errors.New("Kopie auf beiden Routern freigeben")}
  return m.startCopy()
 case "stop":return m.stopSession("")
 case "pc-remove","pc-lock","pc-shutdown","pc-cancel":
  return m.pcCommand(q,p)
 case "trust","block","unblock","game","route","pc-pair":
  addr,e:=netip.ParseAddr(q.IP)
  if e!=nil||!validIP(m.c,addr)||addr.As4()[3]==254||normalizeMAC(q.MAC)!=q.MAC||q.MAC==""{return errors.New("Ungültiges LAN-Gerät")}
  if q.Kind=="unblock"{return m.block(q.MAC,false)}
  l,e:=m.identifyIP(addr)
  if e!=nil||l.MAC!=q.MAC{return errors.New("DHCP und Nachbartabelle stimmen nicht überein. Neu laden.")}
  switch q.Kind{
  case "trust":
   if q.Enable{p.Known[q.MAC]=true}else{delete(p.Known,q.MAC)}
  case "block":return m.block(q.MAC,true)
  case "game","route":return m.beginSession(q)
  case "pc-pair":
   if !validToken(q.Hash){return errors.New("Kopplungscode ungültig")}
   p.PCs[q.MAC]=q.Hash
   n.mu.Lock();delete(n.computers,q.MAC);n.mu.Unlock()
  }
 default:return errors.New("Unbekannte Netzwerkaktion")
 }
 return savePreferences(p)
}

func (m *manager) networkView()*netView{
 n:=&m.center
 n.mu.Lock();n.lastView=time.Now();v:=n.view;v.Devices=append([]netDevice{},v.Devices...);n.mu.Unlock()
 p,_:=preferences()
 v.Monitor,v.Security,v.AutoBlock,v.Mirror,v.Exit=p.Monitor,p.Security,p.AutoBlock,p.Mirror,p.Exit
 if len(v.Devices)==0{
  if lm,e:=m.leaseMap();e==nil{
   for mac,l:=range lm{v.Devices=append(v.Devices,netDevice{MAC:mac,IP:l.IP.String(),Name:l.Hostname,Up:-1,Down:-1})}
   sort.Slice(v.Devices,func(i,j int)bool{return v.Devices[i].MAC<v.Devices[j].MAC})
  }
 }
 v.Free=storageKiB(backupDir)/1024
 v.Received=receivedDay(m.c.House)
 v.Mode=m.sessionLabel()
 if m.cluster!=nil{m.cluster.mu.Lock();v.Synced=time.Since(m.cluster.lastSync)<30*time.Second;m.cluster.mu.Unlock()}
 _,e:=exec.LookPath("wg");v.WG=e==nil
 _,e=exec.LookPath("tc");v.TC=e==nil
 seen:=map[string]bool{}
 for _,d:=range v.Devices{seen[d.MAC]=true}
 for mac:=range p.PCs{if !seen[mac]{v.Devices=append(v.Devices,netDevice{MAC:mac,Down:-1,Up:-1})}}
 n.mu.Lock();defer n.mu.Unlock()
 for i,d:=range v.Devices{
  v.Devices[i].Known=p.Known[d.MAC]
  v.Devices[i].Paired=p.PCs[d.MAC]!=""
  if pc:=n.computers[d.MAC];pc!=nil&&p.PCs[d.MAC]!=""{
   s:=pc.status;s.Online=time.Since(pc.seen)<35*time.Second;v.Devices[i].Computer=&s
  }
 }
 return &v
}
func (m *manager) faultSnapshot(reason string)bool{
 n:=&m.center
 n.mu.Lock();point:=n.view.Now;n.mu.Unlock()
 mem,_:=readTrim("/proc/meminfo")
 label:=func(ms int)string{if ms<0{return "offen"};return fmt.Sprintf("%d ms",ms)}
 detail:="Internet unbestätigt"
 if point.Ping>=0&&time.Since(time.Unix(point.At,0))<90*time.Second{detail="ICMP zuletzt erreichbar"}
 if point.WAN==""{detail="keine bekannte Mobilfunkroute"}
 if strings.Contains(reason,"DNS")||strings.Contains(reason,"AdGuard"){
  if m.cmd(ad+"/dnsprobe",m.c.Gateway.String()+":53")==nil{detail+=" · Router-DNS antwortet"}else{detail+=" · auch Port 53 ohne Antwort"}
 }
 msg:=fmt.Sprintf("%s · %s · RAM %d MiB · CPU %d °C · WAN %s · Partner %s · %s",reason,detail,kb(mem,"MemAvailable")/1024,cpuPeak(),label(point.Ping),label(point.Peer),memoryTop())
 if e:=atomic(base+"/network-fault",[]byte(time.Now().UTC().Format(time.RFC3339)+" "+msg));e!=nil{event(msg+" · Diagnose nicht gespeichert");return false}
 n.mu.Lock();n.view.Fault=msg;n.mu.Unlock()
 event(msg);return true
}
type volume struct{rx,tx int64}
func flowCounters(reader io.Reader,c config)map[string]volume{
 s:=bufio.NewScanner(io.LimitReader(reader,4<<20))
 out:=map[string]volume{}
 for s.Scan(){
  var ip string
  vals:=[2]int64{}
  i:=0
  for _,field:=range strings.Fields(s.Text()){
   if ip==""&&strings.HasPrefix(field,"src="){ip=field[4:]}
   if strings.HasPrefix(field,"bytes=")&&i<2{v,e:=strconv.ParseInt(field[6:],10,64);if e!=nil||v<0||v>1<<52{break};vals[i]=v;i++}
  }
  if a,e:=netip.ParseAddr(ip);i==2&&e==nil&&validIP(c,a){
   v:=out[ip];out[ip]=volume{v.rx+vals[1],v.tx+vals[0]}
  }
 }
 return out
}
func rate(old,cur int64,secs float64)int64{
 if secs<=0||old<0||cur<old{return -1}
 return int64(float64(cur-old)*8/1000/secs)
}
func wan(m *manager)string{
 data,_:=m.run("ip","-4","route","get","1.1.1.1")
 f:=strings.Fields(data)
 for i,x:=range f{if x=="dev"&&i+1<len(f){
  name:=f[i+1]
  if len(name)<=15&&cleanHostname(name)==name&&(strings.HasPrefix(name,"rmnet")||strings.HasPrefix(name,"wwan")||strings.HasPrefix(name,"ppp")){return name}
 }}
 return ""
}
func wanBytes(w string)volume{
 get:=func(key string)int64{
  s,e:=readTrim("/sys/class/net/"+w+"/statistics/"+key+"_bytes");if e!=nil{return -1}
  v,e:=strconv.ParseInt(s,10,64);if e!=nil{return -1};return v
 }
 return volume{get("rx"),get("tx")}
}
func stations(m *manager,bytes map[string]volume)map[string][2]string{
 out:=map[string][2]string{}
 raw,e:=m.run("iw","dev");if e!=nil{return out}
 for _,line:=range strings.Split(raw,"\n"){
  f:=strings.Fields(line);if len(f)!=2||f[0]!="Interface"||cleanHostname(f[1])==""{continue}
  dump,_:=m.run("iw","dev",f[1],"station","dump")
  mac:=""
  for _,r:=range strings.Split(dump,"\n"){
   a:=strings.Fields(r);if len(a)<2{continue}
   if a[0]=="Station"{mac=normalizeMAC(a[1]);if mac!=""{out[mac]=[2]string{f[1],""}}}
   if mac!=""&&len(a)>=3&&a[1]=="bytes:"{
    val,e:=strconv.ParseInt(a[2],10,64)
    if e==nil&&val>=0{v:=bytes[mac];if a[0]=="tx"{v.rx=val}else if a[0]=="rx"{v.tx=val};bytes[mac]=v}
   }
   if mac!=""&&a[0]=="signal:"{out[mac]=[2]string{f[1],short(a[1],8)+" dBm"}}
  }
 }
 return out
}
func (m *manager) deviceSample(p netPrefs){
 n:=&m.center
 lm,e:=m.leaseMap();if e!=nil{return}
 counts:=map[string]volume{}
 wifi:=stations(m,counts)
 neigh,_:=m.run("ip","-4","neigh","show","dev",iface)
 live:=map[string]bool{}
 for _,line:=range strings.Split(neigh,"\n"){
  f:=strings.Fields(line);if len(f)<3{continue}
  ip,e:=netip.ParseAddr(f[0]);if e!=nil||!validIP(m.c,ip){continue}
  mac:=neighborMAC(line,ip);if mac==""{continue}
  if _,ok:=lm[mac];!ok{lm[mac]=lease{MAC:mac,IP:ip}}
  if lm[mac].IP==ip&&strings.Contains(line,"REACHABLE"){live[mac]=true}
 }
 for mac:=range wifi{if _,ok:=lm[mac];!ok{lm[mac]=lease{MAC:mac}}}
 if f,e:=os.Open("/proc/net/nf_conntrack");e==nil{
  for ip,v:=range flowCounters(f,m.c){counts[ip]=v};f.Close()
 }
 now:=time.Now();secs:=now.Sub(n.measured).Seconds()
 rows:=[]netDevice{}
 blocked,_:=m.run("ipset","list","g5net_hold")
 w:=wan(m);tot:=wanBytes(w)
 var last volume;last,ok:=n.previous["@"+w];counts["@"+w]=tot
 down,up:=int64(-1),int64(-1)
 if ok{down=rate(last.rx,tot.rx,secs);up=rate(last.tx,tot.tx,secs)}
 for mac,l:=range lm{
  d:=netDevice{MAC:mac,Name:l.Hostname,Active:live[mac],Down:-1,Up:-1,Blocked:strings.Contains(strings.ToLower(blocked),mac)}
  if l.IP.IsValid(){d.IP=l.IP.String()}
  if s,ok:=wifi[mac];ok{d.Link=s[0];d.Signal=s[1];d.Active=true}
  key:=d.IP
  if _,ok:=counts[mac];ok{key=mac}
  if old,ok:=n.previous[key];ok{
   if cur,ok:=counts[key];ok{d.Down=rate(old.rx,cur.rx,secs);d.Up=rate(old.tx,cur.tx,secs)}
  }
  if d.Down>0||d.Up>0{d.Active=true}
  rows=append(rows,d)
 }
 sort.Slice(rows,func(i,j int)bool{return rows[i].MAC<rows[j].MAC})
 n.mu.Lock()
 n.view.Devices=rows;n.view.Accounting=len(counts)>1
 n.view.Now.WAN=w;n.view.Now.Down=down;n.view.Now.Up=up
 n.mu.Unlock()
 n.previous=counts;n.measured=now
 if p.Security{m.securityScan(p,rows)}else{n.security=nil}
}

func radioValues(text string)map[string]string{
 out:=map[string]string{}
 for _,line:=range strings.Split(text,"\n"){
  key,value,ok:=strings.Cut(line,"=");if !ok{continue}
  key=key[strings.LastIndex(key,".")+1:]
  value=strings.Trim(value,"' ")
  if len(value)>0&&len(value)<48&&value!="-273000"{out[key]=value}
 }
 return out
}
func (m *manager) radio(point *netPoint){
 s,_:=m.run("uci","show","zte_nwinfo")
 data:=radioValues(s)
 get:=func(keys ...string)string{for _,k:=range keys{if data[k]!=""{return data[k]}};return ""}
 point.Band=get("nr5g_band","nr5g_band_info","nr_band","lte_band")
 point.Cell=get("nr5g_cell_id","nr5g_cellid","nr_cell_id","cell_id","cellid")
 point.RSRP=get("nr5g_rsrp","lte_rsrp")
 point.RSRQ=get("nr5g_rsrq","lte_rsrq")
 point.SINR=get("nr5g_sinr","nr5g_snr","lte_snr")
}
func pingStats(output string,count int)(int,int,int){
 times:=[]float64{}
 for _,s:=range strings.Fields(output){
  if strings.HasPrefix(s,"time=")||strings.HasPrefix(s,"time<"){
   v,e:=strconv.ParseFloat(strings.TrimSuffix(s[5:],"ms"),64)
   if e==nil&&v>=0&&v<60000{times=append(times,v)}
  }
 }
 if len(times)==0||count<1{return -1,-1,100}
 var sum,j float64
 for i,v:=range times{sum+=v;if i>0{diff:=v-times[i-1];j+=max(diff,-diff)}}
 jitter:=-1;if len(times)>1{jitter=int(j/float64(len(times)-1)+.5)}
 return int(sum/float64(len(times))+.5),jitter,max(0,100-100*len(times)/count)
}
func periods(points []netPoint,now int64)[]netPeriod{
 result:=[]netPeriod{}
 for _,days:=range []int{1,7,30}{
  s:=netPeriod{Days:days}
  var n,j,d,u int64
  cell:=""
  for _,p:=range points{
   if p.At>now||p.At<=now-int64(days*86400){continue}
   s.Samples++
   if p.Cell!=""{if cell!=""&&cell!=p.Cell{s.Changes++};cell=p.Cell}
   if p.Loss>=0{s.Loss+=int64(p.Loss);s.Probes++}
   if p.Ping>=0{s.Ping+=int64(p.Ping);n++}
   if p.Jitter>=0{s.Jitter+=int64(p.Jitter);j++}
   if p.Down>=0{s.Down+=p.Down;d++}
   if p.Up>=0{s.Up+=p.Up;u++}
  }
  for ptr,num:=range map[*int64]int64{&s.Loss:int64(s.Probes),&s.Ping:n,&s.Jitter:j,&s.Down:d,&s.Up:u}{
   if num>0{*ptr/=num}else{*ptr=-1}
  }
  result=append(result,s)
 }
 return result
}
// Treat latency as a hint only; the tower load cannot be measured here.
func congestion(points []netPoint,p netPoint)string{
 if p.Ping<0||p.Loss<0{return ""}
 var baseline []int
 for _,a:=range points{
  if a.At<p.At&&a.At>=p.At-86400&&a.Cell==p.Cell&&a.Ping>0{baseline=append(baseline,a.Ping)}
 }
 if len(baseline)<6{return ""}
 sort.Ints(baseline);mid:=baseline[len(baseline)/2]
 if p.Ping<max(70,mid*2)&&p.Loss<30{return ""}
 if p.Up>10000||p.Down>50000{return "Hohe Latenz oder Verluste bei hohem lokalem Durchsatz. Auslastung prüfen."}
 return "Latenz oder Verlust auffällig. Funkqualität, Zelllast und Gegenstelle prüfen."
}
func (m *manager) networkLoop(){
 n:=&m.center
 m.recoverSession()
 var history []netPoint
 if b,e:=os.ReadFile(trendFile);e==nil&&len(b)<3<<20{_=json.Unmarshal(b,&history)}
 var sampled,saved,copyAt time.Time
 var previousCell string
 var failed int
 fault,_:=readTrim(base+"/network-fault")
 n.mu.Lock();n.view.Fault=fault;n.view.Now=netPoint{Ping:-1,Peer:-1,Jitter:-1,Loss:-1,Down:-1,Up:-1};n.mu.Unlock()
 for ;;time.Sleep(8*time.Second){
  p,e:=preferences();if e!=nil{continue}
  n.mu.Lock();recent:=time.Since(n.lastView)<55*time.Second;n.mu.Unlock()
  if p.Mirror&&m.cluster!=nil&&time.Since(copyAt)>time.Hour&&maintenanceWindow(time.Now()){
   copyAt=time.Now();_ = m.startCopy()
  }
  if !p.Monitor&&!p.Security&&!recent{
   if n.previous!=nil{
    n.previous=nil;n.security=nil
    n.mu.Lock();n.view.Devices=nil;n.view.Accounting=false
    n.view.Now.Down=-1;n.view.Now.Up=-1;n.view.Now.Peer=-1;n.view.Now.Ping=-1;n.view.Now.Jitter=-1;n.view.Now.Loss=-1
    n.mu.Unlock()
   }
   continue
  }
  m.deviceSample(p)
  if time.Since(sampled)<time.Minute{continue}
  sampled=time.Now()
  n.mu.Lock();point:=n.view.Now;n.mu.Unlock()
  point.At=sampled.Unix()
  m.radio(&point)
  point.Ping,point.Jitter,point.Loss,point.Peer=-1,-1,-1,-1
  if !p.Monitor{failed=0;previousCell=""}
  if p.Monitor{
   raw,e:=m.run("ping","-c","3","-W","1","1.1.1.1")
   if e==nil||strings.Contains(raw,"packets transmitted"){point.Ping,point.Jitter,point.Loss=pingStats(raw,3)}
   if m.cluster!=nil{raw,_=m.run("ping","-c","1","-W","1",m.cluster.cfg.PeerIP);point.Peer,_,_=pingStats(raw,1)}
   if point.Cell!=""{
    if previousCell!=""&&point.Cell!=previousCell{event("Funkzelle gewechselt · "+previousCell+" → "+point.Cell)}
    previousCell=point.Cell
   }
   if point.Loss==100{failed++;if failed==3{m.faultSnapshot("Drei ICMP-Messungen ohne Antwort")}}else{failed=0}
   if len(history)==0||history[len(history)-1].At/600!=point.At/600{
    history=append(history,point)
    if len(history)>4320{history=history[len(history)-4320:]}
    if time.Since(saved)>time.Hour{if b,e:=json.Marshal(history);e==nil&&atomic(trendFile,b)==nil{saved=sampled}}
   }
  }
  n.mu.Lock()
  n.view.Now=point;n.view.Hint=congestion(history,point);n.view.Periods=periods(history,point.At)
  n.view.Trend=append([]netPoint{},history[max(0,len(history)-144):]...)
  n.mu.Unlock()
 }
}
func (m *manager) securityScan(p netPrefs,rows []netDevice){
 n:=&m.center
 first:=n.security==nil
 if first{n.security=edge{}}
 for _,d:=range rows{
  if d.IP==""||p.Known[d.MAC]{continue}
  if n.security.rising(d.MAC,true){
   if first{continue}
   msg:="Unbekanntes Gerät · "+d.IP
   if p.AutoBlock&&d.IP!=strings.TrimSuffix(m.c.Gateway.String(),"1")+"254"{
    ip,_:=netip.ParseAddr(d.IP)
    if l,e:=m.identifyIP(ip);e==nil&&l.MAC==d.MAC{
     if m.block(d.MAC,true)==nil{msg+=" · Weiterleitung 15 Min. gesperrt"}else{msg+=" · Sperre fehlgeschlagen"}
    }
   }
   event(msg)
  }
 }
 for _,d:=range rows{
  if n.security.rising("rate"+d.MAC,d.Down>100000||d.Up>25000){event("Hoher Durchsatz · "+d.IP+" · über 100 Mbit/s ↓ oder 25 Mbit/s ↑")}
 }
 if len(n.security)>4096{n.security=nil;return}
 if time.Since(n.lastDNS)<time.Minute{return}
 n.lastDNS=time.Now()
 cred,e:=loadAGHCredentials()
 var queries []dnsQuery
 if e==nil{
  ctx,cancel:=context.WithTimeout(context.Background(),3*time.Second)
  queries,e=newAGHClient(cred).queryRows(ctx,"",0,200);cancel()
 }
 count:=0
 for _,q:=range queries{
  t,err:=time.Parse(time.RFC3339Nano,q.Time)
  if err==nil&&time.Since(t)>=0&&time.Since(t)<time.Minute&&(q.Reason=="FilteredSafeBrowsing"||q.Reason=="FilteredPhishing"||q.Status=="NXDOMAIN"){count++}
 }
 label:="AdGuard-Protokoll nicht verfügbar"
 if e==nil{
  label=fmt.Sprintf("%d Warnungen oder NXDOMAIN in 60 s · max. 200 Abfragen",count)
  if n.security.rising("dns",count>=10){event("DNS auffällig · "+label)}
 }
 n.mu.Lock();n.view.DNS=label;n.mu.Unlock()
}
