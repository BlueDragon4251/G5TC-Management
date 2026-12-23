package main

import (
 "encoding/base64"
 "encoding/json"
 "errors"
 "fmt"
 "net/netip"
 "os"
 "os/exec"
 "strings"
 "syscall"
 "time"
)

const holdSet="g5net_hold"
func (m *manager) quarantineReady()error{
 m.management.Lock();defer m.management.Unlock()
 if e:=m.cmd("ipset","create",holdSet,"hash:mac","timeout","900","-exist");e!=nil{return errors.New("MAC-Timeout nicht verfügbar")}
 for _,bin:=range []string{"iptables","ip6tables"}{
  check:=[]string{"-w","2","-t","mangle","-C","FORWARD","-i",iface,"-m","set","--match-set",holdSet,"src","-j","DROP"}
  if m.cmd(bin,check...)!=nil{
   check[4]="-I"
   if m.cmd(bin,check...)!=nil{return errors.New("IPv4/IPv6-Sperre nicht verfügbar")}
  }
 }
 return nil
}
func (m *manager) block(mac string,on bool)error{
 if !on{return m.cmd("ipset","del",holdSet,mac,"-exist")}
 if e:=m.quarantineReady();e!=nil{return e}
 return m.cmd("ipset","add",holdSet,mac,"timeout","900","-exist")
}

// Only one short-lived network experiment per router. The journal stores
// typed intent, never executable strings. Rollback uses exact owned rules.
const sessionPath="/tmp/g5tc-network-session"
const exitDev="g5exit0"
const exitPort="51945"
const exitLocal="10.249.97.1"
const exitRemote="10.249.97.2"
type exitHandshake struct{Key,ID string;Stop bool}
type netSession struct{
 Kind,MAC,IP,WAN,ID string
 Down,Up int
 Minutes int
 adjust tuner
 End time.Time
 Steps int
}
type step struct{add,undo string}
func allowedWAN(s string)bool{
 return len(s)>0&&len(s)<=15&&cleanHostname(s)==s&&(strings.HasPrefix(s,"rmnet")||strings.HasPrefix(s,"wwan")||strings.HasPrefix(s,"ppp"))
}
func (s netSession) valid(c config)bool{
 if !allowedWAN(s.WAN)||!validToken(s.ID){return false}
 if s.Kind=="server"{return s.IP==""&&s.MAC==""}
 ip,e:=netip.ParseAddr(s.IP)
 if e!=nil||!validIP(c,ip)||ip.As4()[3]==254||s.MAC==""||normalizeMAC(s.MAC)!=s.MAC{return false}
 return s.Kind=="route"||s.Kind=="game"&&s.Up>=2&&s.Down>=2&&s.Up<=2000&&s.Down<=2000
}
func validWG(s string)bool{
 b,e:=base64.StdEncoding.Strict().DecodeString(s)
 return e==nil&&len(s)==44&&len(b)==32&&base64.StdEncoding.EncodeToString(b)==s
}
func (s netSession) plan(p peerConfig)[]step{
 var result []step
 add:=func(cmd,undo string){result=append(result,step{cmd,undo})}
 rule:=func(table,chain,pos,args string){
  prefix:="iptables -w 2 -t "+table
  add(prefix+" -I "+chain+" "+pos+" "+args,prefix+" -D "+chain+" "+args)
 }
 if s.Kind=="game"{
  // Upload classification happens before source NAT. A tc filter on the
  // LAN bridge classifies downloads after destination NAT.
  rule("mangle","POSTROUTING","1","-o "+s.WAN+" -s "+s.IP+"/32 -j CLASSIFY --set-class 5a1:10")
  for _,dir:=range []struct{dev string;speed int}{{s.WAN,s.Up},{iface,s.Down}}{
   dev:="dev "+dir.dev
   cap:=fmt.Sprint(dir.speed)+"mbit"
   add("tc qdisc add "+dev+" root handle 5a1: htb default 20","tc qdisc del "+dev+" root handle 5a1:")
   add("tc class add "+dev+" parent 5a1: classid 5a1:1 htb rate "+cap+" ceil "+cap,"")
   for i,cl:=range []string{"10","20"}{
    add("tc class add "+dev+" parent 5a1:1 classid 5a1:"+cl+" htb rate "+fmt.Sprint(dir.speed*500)+"kbit ceil "+cap+" prio "+fmt.Sprint(i),"")
    add("tc qdisc add "+dev+" parent 5a1:"+cl+" fq_codel","")
   }
   if dir.dev==iface{add("tc filter add "+dev+" parent 5a1: protocol ip prio 1 u32 match ip dst "+s.IP+"/32 flowid 5a1:10","")}
  }
  return result
 }
 self,other:=exitLocal,exitRemote
 if s.Kind=="server"{self,other=other,self}
 add("ip link add dev "+exitDev+" type wireguard","ip link del dev "+exitDev)
 rule("filter","INPUT","2","! -i tailscale0 -p udp --dport "+exitPort+" -j DROP")
 rule("filter","G5S2S_IN","3","-i tailscale0 -s "+p.PeerIP+"/32 -d "+p.LocalIP+"/32 -p udp --dport "+exitPort+" -j ACCEPT")
 rule("filter","INPUT","2","-i "+exitDev+" -j DROP")
 rule("filter","INPUT","2","-i "+exitDev+" -s "+other+" -d "+self+" -p icmp -j ACCEPT")
 add("ip addr add "+self+"/30 dev "+exitDev,"")
 add("ip link set dev "+exitDev+" mtu 1180 up","")
 rule("filter","FORWARD","2","-i "+exitDev+" -j DROP")
 rule("filter","FORWARD","2","-o "+exitDev+" -j DROP")
 rule("mangle","FORWARD","1","-o "+exitDev+" -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu")
 if s.Kind=="server"{
  rule("nat","POSTROUTING","1","-s "+exitLocal+"/32 -o "+s.WAN+" -j MASQUERADE")
  rule("filter","FORWARD","2","-i "+s.WAN+" -o "+exitDev+" -d "+exitLocal+" -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT")
  rule("filter","FORWARD","2","-i "+exitDev+" -s "+exitLocal+" -o "+s.WAN+" -j ACCEPT")
  for _,cidr:=range nonPublic{rule("filter","FORWARD","2","-i "+exitDev+" -d "+cidr+" -j DROP")}
 }else{
  add("sysctl -w net.ipv4.conf."+exitDev+".rp_filter=2","")
  rule("nat","POSTROUTING","1","-o "+exitDev+" -s "+s.IP+"/32 -j MASQUERADE")
  rule("filter","FORWARD","2","-i "+exitDev+" -o br-lan -d "+s.IP+" -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT")
  rule("filter","FORWARD","2","-i br-lan -s "+s.IP+"/32 -m mac --mac-source "+s.MAC+" -o "+exitDev+" -j ACCEPT")
  for _,cidr:=range nonPublic{
   args:="throw "+cidr+" table 19445"
   add("ip route add "+args,"ip route del "+args)
  }
  add("ip route add default dev "+exitDev+" table 19445","ip route del default dev "+exitDev+" table 19445")
  args:="pref 4945 iif br-lan from "+s.IP+"/32 table 19445"
  add("ip rule add "+args,"ip rule del "+args)
 }
 return result
}
var nonPublic=[]string{"0.0.0.0/8","10.0.0.0/8","100.64.0.0/10","127.0.0.0/8","169.254.0.0/16","172.16.0.0/12","192.0.0.0/24","192.168.0.0/16","198.18.0.0/15","224.0.0.0/4","240.0.0.0/4"}
func (m *manager) netExec(cmd string)error{
 fields:=strings.Fields(cmd)
 return m.cmd(fields[0],fields[1:]...)
}
func (m *manager) peerSettings()peerConfig{
 if m.cluster==nil{return peerConfig{}}
 return m.cluster.cfg
}
func (m *manager) rollback(s *netSession)error{
 if !s.valid(m.c)||s.Steps<0{return errors.New("Sitzungsdaten ungültig")}
 steps:=s.plan(m.peerSettings())
 failed:=false
 for i:=min(s.Steps,len(steps))-1;i>=0;i--{
  cmd:=steps[i].undo
  if cmd==""{continue}
  if strings.HasPrefix(cmd,"tc "){
   out,e:=m.run("tc","qdisc","show","dev",strings.Fields(cmd)[4])
   if e!=nil{failed=true;continue}
   if !strings.Contains(out,"htb 5a1: root"){continue}
  }
  if m.netExec(cmd)!=nil{
   if strings.HasPrefix(cmd,"iptables ")&&m.netExec(strings.Replace(cmd," -D "," -C ",1))!=nil{continue}
   if strings.HasPrefix(cmd,"ip link del")&&m.cmd("ip","link","show",exitDev)!=nil{continue}
   if strings.HasPrefix(cmd,"ip route del default")&&m.cmd("ip","link","show",exitDev)!=nil{continue}
   if strings.HasPrefix(cmd,"ip route del"){
    out,e:=m.run("ip","route","show","table","19445");if e==nil&&!strings.Contains(out,strings.Fields(cmd)[4]){continue}
   }
   if strings.HasPrefix(cmd,"ip rule del"){
    out,e:=m.run("ip","rule","show");if e==nil&&!strings.Contains(out,"4945:"){continue}
   }
   failed=true
  }
 }
 if failed{return errors.New("Rücknahme unvollständig · Regeln prüfen")}
 if e:=os.Remove(sessionPath);e!=nil&&!os.IsNotExist(e){return e}
 return nil
}
func loadSessionJournal()([]byte,error){
 fi,e:=os.Lstat(sessionPath)
 if e!=nil{return nil,e}
 st,ok:=fi.Sys().(*syscall.Stat_t)
 if !ok||st.Uid!=0||!fi.Mode().IsRegular()||fi.Mode().Perm()!=0600||fi.Size()>2048{return nil,errors.New("Ungültiges Sitzungsprotokoll")}
 return os.ReadFile(sessionPath)
}
func (m *manager) recoverSession(){
 n:=&m.center;n.sessionMu.Lock();defer n.sessionMu.Unlock()
 if n.session!=nil{return}
 if b,e:=loadSessionJournal();e==nil{
  var s netSession
  if json.Unmarshal(b,&s)!=nil||m.rollback(&s)!=nil{event("Netzwerkregel nach Dienststart prüfen")}
 }
}
func (m *manager) sessionLabel()string{
 n:=&m.center;n.sessionMu.Lock();defer n.sessionMu.Unlock()
 if s:=n.session;s!=nil{
  if s.Kind=="game"&&s.End.IsZero(){return "Gaming · "+s.IP+" · bis zum Stoppen"}
  return fmt.Sprintf("%s · %s · noch %d s",map[string]string{"server":"Ausgang für Partner","route":"IPv4 über Partner","game":"Gaming"}[s.Kind],s.IP,max(0,int(time.Until(s.End).Seconds())))
 }
 if _,e:=os.Lstat(sessionPath);e==nil{return "Rücknahme prüfen"}
 return ""
}
func (m *manager) stopSession(kind string)error{
 n:=&m.center;n.sessionMu.Lock();defer n.sessionMu.Unlock()
 s:=n.session
 if s==nil&&kind==""{
  b,e:=loadSessionJournal()
  if os.IsNotExist(e){return nil}
  var prior netSession
  if e!=nil||json.Unmarshal(b,&prior)!=nil{return errors.New("Sitzungsprotokoll prüfen")}
  return m.rollback(&prior)
 }
 if s==nil||kind!=""&&kind!=s.Kind{return nil}
 return m.finishSession(s)
}
func (m *manager) finishSession(s *netSession)error{
 e:=m.rollback(s)
 if e!=nil{event(e.Error());return e}
 m.center.session=nil
 if s.Kind=="route"&&m.cluster!=nil{
  go m.cluster.call(peerRequest{Op:"net-exit",Exit:&exitHandshake{ID:s.ID,Stop:true}},8*time.Second)
 }
 event("Netzwerksitzung beendet · "+s.Kind)
 return nil
}
func (m *manager) watchSession(s *netSession){
 n:=&m.center
 failures:=0
 for{
  time.Sleep(8*time.Second)
  n.sessionMu.Lock()
  if n.session!=s{n.sessionMu.Unlock();return}
  ok:=s.End.After(time.Now())&&wan(m)==s.WAN
  if s.Kind!="server"{
   l,e:=m.identifyIP(netip.MustParseAddr(s.IP));ok=ok&&e==nil&&l.MAC==s.MAC
  }
  if s.Kind!="game"{
   v:=m.s2sStatus();ok=ok&&v.Active&&v.Hooks=="first"
   if s.Kind=="route"{
    for _,a:=range v.Blocked{if s.IP==a{ok=false}}
    if m.cmd("ping","-c","1","-W","2",exitRemote)!=nil{failures++}else{failures=0}
    ok=ok&&failures<2
   }
  }
  if !ok{if m.finishSession(s)!=nil{n.sessionMu.Unlock();return}}
  n.sessionMu.Unlock()
  if !ok{return}
 }
}
func (m *manager) beginSession(q netCommand)error{
 id,e:=randomToken();if e!=nil{return e}
 s:=&netSession{Kind:q.Kind,MAC:q.MAC,IP:q.IP,Up:q.Up,Down:q.Down,ID:id,WAN:wan(m)}
 if s.Kind=="game"{s.Minutes=15;s.adjust=newTuner(gameProfile{Down:q.Down,Up:q.Up})}
 _,e=m.openSession(s,"")
 return e
}
func (m *manager) exitPeer(q *exitHandshake)(string,error){
 if q==nil||!validToken(q.ID){return "",errors.New("Ungültige Sitzung")}
 n:=&m.center
 if q.Stop{
  n.sessionMu.Lock();defer n.sessionMu.Unlock()
  if s:=n.session;s!=nil&&s.Kind=="server"&&s.ID==q.ID{return "",m.finishSession(s)}
  return "",nil
 }
 if !validWG(q.Key){return "",errors.New("Ungültiger Partner")}
 return m.openSession(&netSession{Kind:"server",WAN:wan(m),ID:q.ID},q.Key)
}
func (m *manager) openSession(s *netSession,peerKey string)(key string,err error){
 n:=&m.center
 if !n.sessionMu.TryLock(){return "",errors.New("Sitzung beschäftigt")}
 defer n.sessionMu.Unlock()
 if n.session!=nil||n.gaming.probe.Running||!s.valid(m.c)||!maintenanceWindow(time.Now())||backupBusy(){return "",errors.New("Sitzung belegt, Wartung aktiv oder WAN ungeeignet")}
 if _,e:=os.Lstat(sessionPath);!os.IsNotExist(e){return "",errors.New("Alte Sitzung prüfen")}
 p:=m.peerSettings()
 if s.Kind=="game"{
  for _,dev:=range []string{s.WAN,iface}{
   text,e:=m.run("tc","qdisc","show","dev",dev)
   if e!=nil||!strings.Contains(text,"qdisc noqueue 0: root"){return "",errors.New("tc fehlt oder bestehendes QoS geschützt")}
  }
 }else{
  pref,e:=preferences()
  if e!=nil||!p.valid()||s.Kind=="server"&&!pref.Exit{return "",errors.New("Partner muss IPv4-Ausgang freigeben")}
  if _,e=exec.LookPath("wg");e!=nil{return "",errors.New("WireGuard-Werkzeug fehlt")}
  v:=m.s2sStatus()
  if !v.Active||v.Hooks!="first"||v.Error!=""{return "",errors.New("Site-to-Site prüfen")}
  for _,ip:=range v.Blocked{if ip==s.IP{return "",errors.New("Gerät für Site-to-Site gesperrt")}}
  rules,e:=m.run("ip","rule","show");routes,re:=m.run("ip","route","show","table","all")
  if e!=nil||re!=nil||strings.Contains(rules,"4945:")||strings.Contains(rules,"19445")||strings.Contains(routes,"table 19445")||strings.Contains(routes,"10.249.97.")||m.cmd("ip","link","show",exitDev)==nil{return "",errors.New("Routing-Konflikt")}
 }
 steps:=s.plan(p)
 defer func(){if err!=nil{
  if m.rollback(s)!=nil{event("Netzwerksitzung · Rücknahme prüfen")}
  if s.Kind=="route"{go m.cluster.call(peerRequest{Op:"net-exit",Exit:&exitHandshake{ID:s.ID,Stop:true}},8*time.Second)}
 }}()
 for i,step:=range steps{
  if i==len(steps)-1&&s.Kind=="route"{
   if m.cmd("ping","-c","1","-W","2",exitRemote)!=nil{return "",errors.New("Tunnelfunktion nicht bestätigt")}
   lease,e:=m.identifyIP(netip.MustParseAddr(s.IP))
   if e!=nil||lease.MAC!=s.MAC{return "",errors.New("Gerät hat sich geändert")}
  }
  s.Steps=i+1
  b,_:=json.Marshal(s)
  if e:=atomic(sessionPath,b);e!=nil{s.Steps--;return "",e}
  if m.netExec(step.add)!=nil{s.Steps--;return "",fmt.Errorf("Netzwerkfunktion fehlt · Schritt %d",i+1)}
  if step.add=="ip link set dev "+exitDev+" mtu 1180 up"{
   key,err=m.configureWG(s,peerKey,p)
   if err!=nil{return "",err}
  }
 }
 if s.Kind=="route"{
  out,e:=m.run("ip","route","get","1.1.1.1","from",s.IP,"iif",iface)
  if e!=nil||!strings.Contains(out,"dev "+exitDev){return "",errors.New("IPv4-Ausleitung nicht bestätigt")}
 }
 duration:=15
 if s.Kind=="game"{duration=s.Minutes}
 label:="bis zum Stoppen"
 if duration>0{s.End=time.Now().Add(time.Duration(duration)*time.Minute);label=fmt.Sprint(duration)+" Min."}
 n.session=s
 if s.Kind=="game"{go m.watchGame(s)}else{go m.watchSession(s)}
 event("Netzwerksitzung gestartet · "+s.Kind+" · "+label)
 return key,nil
}
func (m *manager) configureWG(s *netSession,peerKey string,p peerConfig)(string,error){
 secret,e:=m.run("wg","genkey");if e!=nil||!validWG(strings.TrimSpace(secret)){return "",errors.New("WireGuard-Schlüssel nicht verfügbar")}
 file,e:=os.CreateTemp("/tmp","g5wg-");if e!=nil{return "",e}
 defer os.Remove(file.Name())
 _,e=file.WriteString(secret);ce:=file.Close()
 if e!=nil||ce!=nil||m.cmd("wg","set",exitDev,"private-key",file.Name(),"listen-port",exitPort)!=nil{return "",errors.New("WireGuard-Initialisierung fehlgeschlagen")}
 _=os.Remove(file.Name())
 pub,e:=m.run("wg","show",exitDev,"public-key");pub=strings.TrimSpace(pub)
 if e!=nil||!validWG(pub){return "",errors.New("WireGuard-Schlüssel fehlt")}
 allowed:=exitLocal+"/32"
 if s.Kind=="route"{
  r,e:=m.cluster.call(peerRequest{Op:"net-exit",Exit:&exitHandshake{Key:pub,ID:s.ID}},15*time.Second)
  if e!=nil||!validWG(r.Ack){return "",errors.New("Partnerfreigabe, Version und WireGuard prüfen")}
  peerKey=r.Ack;allowed="0.0.0.0/0"
 }
 if m.cmd("wg","set",exitDev,"peer",peerKey,"allowed-ips",allowed,"endpoint",p.PeerIP+":"+exitPort)!=nil{return "",errors.New("Partnerkonfiguration fehlgeschlagen")}
 return pub,nil
}
