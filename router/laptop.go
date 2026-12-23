package main

import (
 "errors"
 "net/http"
 "sort"
 "strings"
 "time"
)

// Pair keys are independent per site. The common ID is a public label, never
// an authentication factor. No PC credential is accepted by an admin API.
type laptopPair struct { Hash, Tail string }
type laptopSample struct {
 ID, Name, OS, Link, Previous, Ack string
 CPU, Battery int
 RAMMiB, TotalMiB, FreeMiB int64
 Lock, Power, OK, Charging bool
}
type laptopView struct {
 ID, Tail, MAC, Name, OS, Link, Previous, Result string
 CPU, Battery int
 RAMMiB, TotalMiB, FreeMiB, Age int64
 Lock, Power, Charging, Online bool
}
type laptopState struct{
 pcState
 view laptopView
 path string
}
func laptopID(id string)bool{return validToken(id)&&strings.ToLower(id)==id}
func (s laptopSample)valid()bool{
 return laptopID(s.ID)&&cleanHostname(s.Name)!=""&&len(s.Name)<=64&&
 cleanHostname(s.OS)!=""&&len(s.OS)<=48&&(s.Link=="LAN"||s.Link=="WLAN"||s.Link=="Tailscale")&&
 (s.Previous==""||validHouse(s.Previous))&&(s.Ack==""||validToken(s.Ack))&&
 s.CPU>=-1&&s.CPU<=100&&s.Battery>=-1&&s.Battery<=100&&
 s.RAMMiB>=0&&s.TotalMiB>=s.RAMMiB&&s.TotalMiB<=1<<30&&s.FreeMiB>=0&&s.FreeMiB<=1<<40
}
func (p laptopPair)permits(mac,tail,token string)bool{
 if !authorized(p.Hash,token){return false}
 if tail!=""{return mac==""&&tsAddr(tail)&&p.Tail==tail}
 return mac!=""&&normalizeMAC(mac)==mac
}
// The firewall gates the port. The original, narrower allowlist still gates
// every Master endpoint. Read fresh pairings again on every laptop poll.
func pcFirewallSources(p remoteConfig)remoteConfig{
 prefs,e:=preferences();if e!=nil{return p}
 return addLaptopSources(p,prefs.Laptops)
}
func addLaptopSources(p remoteConfig,pairs map[string]laptopPair)remoteConfig{
 p.Allowed=append([]string(nil),p.Allowed...)
 var extra []string
 for id,v:=range pairs{
  if laptopID(id)&&validToken(v.Hash)&&tsAddr(v.Tail)&&v.Tail!=p.LocalIP{extra=append(extra,v.Tail)}
 }
 sort.Strings(extra)
 for _,ip:=range extra{if !p.allows(ip){p.Allowed=append(p.Allowed,ip)}}
 return p
}
func (m *manager)laptopCommand(q netCommand,p netPrefs)error{
 id:=q.Laptop
 if !laptopID(id){return errors.New("Ungültige PC-ID")}
 n:=&m.center
 n.mu.Lock();defer n.mu.Unlock()
 pair,paired:=p.Laptops[id]
 switch q.Kind{
 case "laptop-pair":
  if !laptopID(q.Hash)||q.Hash==id||paired&&pair.Hash!=q.Hash{return errors.New("Neuer Schlüssel erfordert vorheriges Entkoppeln")}
  if q.IP!=""&&(m.remote==nil||!tsAddr(q.IP)||q.IP==m.remote.cfg.LocalIP||m.cluster!=nil&&q.IP==m.cluster.cfg.PeerIP){return errors.New("Tailscale-Adresse oder Fernzugang prüfen")}
  for k,v:=range p.Laptops{if k!=id&&v.Hash==q.Hash{return errors.New("PC bereits gekoppelt")}}
  p.Laptops[id]=laptopPair{q.Hash,q.IP}
 case "laptop-remove":
  if !paired{return errors.New("PC nicht gekoppelt")}
  delete(p.Laptops,id)
 default:
  if !paired||n.laptopLive[id]==nil{return errors.New("Agent offline")}
  return n.laptopLive[id].queue(q.Kind,time.Now())
 }
 if e:=savePreferences(p);e!=nil{return e}
 delete(n.laptopLive,id)
 return nil
}
func (s *laptopState)queue(kind string,now time.Time)error{
 if kind=="laptop-cancel"{s.action="";s.id="";s.view.Result="Warteschlange geleert";return nil}
 if now.Before(s.seen)||now.Sub(s.seen)>25*time.Second{return errors.New("Agent offline")}
 switch kind{
 case "laptop-lock":if !s.view.Lock{return errors.New("Sperren am Laptop deaktiviert")}
 case "laptop-shutdown":if !s.view.Power{return errors.New("Herunterfahren am Laptop deaktiviert")}
 default:return errors.New("Unbekannte PC-Aktion")
 }
 if s.action!=""&&now.Sub(s.issued)<25*time.Second{return errors.New("Auftrag ausstehend")}
 id,e:=randomToken();if e!=nil{return e}
 s.id=id;s.action="pc-"+strings.TrimPrefix(kind,"laptop-");s.issued=now;s.view.Result="Auftrag ausstehend"
 return nil
}
func (s *laptopState)accept(q laptopSample,mac,tail string,now time.Time)pcResponse{
 path:=mac+"/"+tail
 result:=s.view.Result
 if s.path!=path||now.Sub(s.seen)>25*time.Second||now.Before(s.seen){
  if s.action!=""{result="Verbindung gewechselt · Auftrag verworfen"}
  s.id="";s.action=""
 }
 if s.id!=""&&q.Ack==s.id&&s.action==""{
  result="Abgelehnt oder fehlgeschlagen";if q.OK{result="Von Windows angenommen"}
  s.id=""
 }
 if s.action!=""&&now.Sub(s.issued)>25*time.Second{result="Auftrag abgelaufen"}
 if !q.Lock&&s.action=="pc-lock"||!q.Power&&s.action=="pc-shutdown"{s.action="";s.id="";result="Am PC deaktiviert"}
 s.view=laptopView{ID:q.ID,MAC:mac,Name:q.Name,OS:q.OS,Link:q.Link,Previous:q.Previous,Result:result,
  CPU:q.CPU,Battery:q.Battery,RAMMiB:q.RAMMiB,TotalMiB:q.TotalMiB,FreeMiB:q.FreeMiB,Lock:q.Lock,Power:q.Power,Charging:q.Charging}
 s.seen=now;s.path=path
 reply:=s.deliver(now)
 if reply.Action==""{return pcResponse{}}
 result="Vom Agenten abgerufen · Rückmeldung offen"
 s.view.Result=result
 return reply
}
func (m *manager)pollLaptop(w http.ResponseWriter,r *http.Request,mac,tail string){
 var q laptopSample
 if readJSON(w,r,&q,2048)!=nil||!q.valid()||(tail!="")!=(q.Link=="Tailscale"){problem(w,400,"Invalid agent report");return}
 n:=&m.center
 n.change.Lock();defer n.change.Unlock()
 p,e:=preferences()
 if e!=nil||!p.Laptops[q.ID].permits(mac,tail,bearer(r)){problem(w,403,"PC pairing required");return}
 n.mu.Lock()
 if n.laptopLive==nil{n.laptopLive=map[string]*laptopState{}}
 s:=n.laptopLive[q.ID];if s==nil{s=&laptopState{};n.laptopLive[q.ID]=s}
 reply:=s.accept(q,mac,tail,time.Now())
 n.mu.Unlock()
 w.Header().Set("Cache-Control","no-store")
 jsonOut(w,200,struct{House,Action,ID string}{m.c.House,reply.Action,reply.ID})
}
func (m *manager)laptopViews()[]laptopView{
 n:=&m.center
 n.change.Lock();defer n.change.Unlock()
 p,e:=preferences();if e!=nil{return nil}
 n.mu.Lock();defer n.mu.Unlock()
 out:=[]laptopView{}
 for id,pair:=range p.Laptops{
  v:=laptopView{ID:id,Age:-1,CPU:-1,Battery:-1}
  if s:=n.laptopLive[id];s!=nil{
   v=s.view
   v.Age=time.Since(s.seen).Milliseconds()
   v.Online=v.Age>=0&&v.Age<=25000
  }
  v.Tail=pair.Tail
  out=append(out,v)
 }
 sort.Slice(out,func(i,j int)bool{return out[i].ID<out[j].ID})
 return out
}
