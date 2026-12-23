package main

import (
 "errors"
 "net/http"
 "time"
)

type pcStatus struct{
 Name,OS,Result string
 RAMMiB,FreeMiB int64
 Online bool
}
type pcState struct{
 status pcStatus
 seen,issued time.Time
 action,id string
}
type pcResponse struct{Action,ID string}

func (pc *pcState)deliver(now time.Time)pcResponse{
 if pc.id==""||now.Sub(pc.issued)>25*time.Second||now.Before(pc.issued){pc.action="";return pcResponse{}}
 result:=pcResponse{pc.action,pc.id}
 pc.action=""
 return result
}
func(m *manager) pcCommand(q netCommand,p netPrefs)error{
 if q.MAC==""||normalizeMAC(q.MAC)!=q.MAC||p.PCs[q.MAC]==""{return errors.New("PC nicht gekoppelt")}
 n:=&m.center
 n.mu.Lock();defer n.mu.Unlock()
 if q.Kind=="pc-remove"{delete(p.PCs,q.MAC);delete(n.computers,q.MAC);return savePreferences(p)}
 pc:=n.computers[q.MAC]
 if pc==nil||time.Since(pc.seen)>25*time.Second{return errors.New("PC-Agent offline")}
 if q.Kind=="pc-cancel"{pc.action="";pc.id="";pc.status.Result="Warteschlange geleert";return nil}
 if q.Kind!="pc-lock"&&q.Kind!="pc-shutdown"{return errors.New("Unzulässige PC-Aktion")}
 if pc.action!=""&&time.Since(pc.issued)<25*time.Second{return errors.New("Auftrag ausstehend")}
 id,e:=randomToken();if e!=nil{return e}
 pc.id=id;pc.action=q.Kind;pc.issued=time.Now();pc.status.Result="Auftrag ausstehend"
 return nil
}
// Only served by the LAN handler after DHCP/ARP validation. The PC credential
// cannot be used for administration. Commands are volatile and delivered once.
func(m *manager) pollComputer(w http.ResponseWriter,r *http.Request,l lease,token string){
 var q struct{Name,OS,Ack string; RAMMiB,FreeMiB int64;OK bool}
 if readJSON(w,r,&q,1024)!=nil||cleanHostname(q.Name)==""||len(q.Name)>64||len(q.OS)>48||cleanHostname(q.OS)==""||q.RAMMiB<0||q.FreeMiB<0{problem(w,400,"PC status");return}
 n:=&m.center
 n.change.Lock();defer n.change.Unlock()
 p,e:=preferences()
 if e!=nil||!authorized(p.PCs[l.MAC],token){problem(w,403,"PC pairing required");return}
 n.mu.Lock()
 if n.computers==nil{n.computers=map[string]*pcState{}}
 pc:=n.computers[l.MAC];if pc==nil{pc=&pcState{};n.computers[l.MAC]=pc}
 pc.seen=time.Now()
 pc.status=pcStatus{q.Name,q.OS,pc.status.Result,q.RAMMiB,q.FreeMiB,true}
 if pc.id!=""&&q.Ack==pc.id&&pc.action==""{
  pc.status.Result="Abgelehnt oder fehlgeschlagen";if q.OK{pc.status.Result="Von Windows angenommen"}
  pc.id=""
 }
 if pc.action!=""&&time.Since(pc.issued)>25*time.Second{pc.status.Result="Auftrag abgelaufen"}
 reply:=pc.deliver(pc.seen)
 n.mu.Unlock()
 jsonOut(w,200,reply)
}
