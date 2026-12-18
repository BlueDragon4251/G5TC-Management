package main

import (
 "context"
 "errors"
 "fmt"
 "io"
 "net/http"
 "net/netip"
 "os"
 "os/exec"
 "sort"
 "strings"
 "time"
)
const s2sPath="/data/g5tc-s2s/s2s.sh"
const adPath="/data/g5tc-adblock/adblock.sh"
type s2sView struct {
 Installed bool
 Active bool
 RemoteRoute bool
 Persistent bool
 Hooks string
 Blocked []string
 Error string
}
type routerView struct {
 House string
 Online bool
 Healthy bool
 PeerState string
 TailscaleIP string
 RemoteAdmin string
 Devices []adminDevice
 Manual []string
 S2S s2sView
 Uptime string
 MemoryAvailable string
 Error string
 WOL *wolView `json:",omitempty"`
 TailDNS *tailDNSView `json:",omitempty"`
}
type fleetView struct { Sites []routerView }
type manageRequest struct { House string; Action string; IP string; MAC string; ID string; Seconds int; Confirm bool; Name string `json:",omitempty"` }
func readJSON(w http.ResponseWriter,r *http.Request,dst any,max int64)error{
 if !strings.HasPrefix(r.Header.Get("Content-Type"),"application/json"){return errors.New("JSON required")}
 return strictReader(http.MaxBytesReader(w,r.Body,max),dst)
}
func parseS2S(s string,c config)(s2sView,error){
 v:=s2sView{Blocked:[]string{}}
 fields:=map[string]string{}
 for _,line:=range strings.Split(s,"\n"){
  k,value,ok:=strings.Cut(strings.TrimSpace(line),"=");if !ok{continue}
  if k=="blocked"{
   a,e:=netip.ParseAddr(value);if e!=nil||!validIP(c,a){return v,errors.New("invalid S2S exclusion")}
   v.Blocked=append(v.Blocked,value)
  }else{fields[k]=value}
 }
 wantSite:=otherHouse(c.House)
 if fields["version"]!="1"||fields["site"]!=wantSite||fields["local"]!=c.LAN.String()||fields["remote"]!=strings.TrimSuffix(houseGateway(otherHouse(c.House)),"1")+"0/24"{
  return v,errors.New("S2S configuration does not match physical house")
 }
 if (fields["active"]!="0"&&fields["active"]!="1")||(fields["remote_route"]!="0"&&fields["remote_route"]!="1"){return v,errors.New("invalid S2S status")}
 v.Installed=true;v.Active=fields["active"]=="1";v.RemoteRoute=fields["remote_route"]=="1";v.Persistent=fields["persistent"]=="1";v.Hooks=fields["hooks"]
 sort.Strings(v.Blocked);return v,nil
}
func (m *manager) s2sStatus()s2sView{
 out,e:=m.run(s2sPath,"status")
 if e!=nil{return s2sView{Blocked:[]string{},Error:"Site-to-Site not available or status failed"}}
 v,e:=parseS2S(out,m.c);if e!=nil{v.Error=e.Error()};return v
}
func (m *manager) localRouter()routerView{
 m.mu.Lock();a:=m.adminSnapshotLocked();m.mu.Unlock()
 v:=routerView{House:m.c.House,Online:true,Healthy:a.Healthy,Devices:a.Devices,Manual:[]string{},PeerState:"not_configured"}
 if m.cluster!=nil{v.PeerState=m.cluster.syncState()}
 v.TailscaleIP=localTS()
 v.RemoteAdmin=m.remoteStatus()
 v.S2S=m.s2sStatus()
 if b,e:=os.ReadFile(ad+"/devices");e==nil{
  for _,s:=range strings.Fields(string(b)){if ip,e:=netip.ParseAddr(s);e==nil&&validIP(m.c,ip){v.Manual=append(v.Manual,s)}}
 }
 if b,e:=os.ReadFile("/proc/uptime");e==nil{f:=strings.Fields(string(b));if len(f)>0{v.Uptime=f[0]}}
 if b,e:=os.ReadFile("/proc/meminfo");e==nil{
  for _,line:=range strings.Split(string(b),"\n"){if strings.HasPrefix(line,"MemAvailable:"){v.MemoryAvailable=strings.TrimSpace(strings.TrimPrefix(line,"MemAvailable:"));break}}
 }
 sort.Slice(v.Devices,func(i,j int)bool{return v.Devices[i].MAC<v.Devices[j].MAC})
 return v
}
func (m *manager) fleet()fleetView{
 local:=m.localRouter()
 local.WOL=m.wolStatus()
 local.TailDNS=m.tailDNSStatus()
 remote:=routerView{House:otherHouse(m.c.House),Devices:[]adminDevice{},Manual:[]string{},Error:"Partnerrouter noch nicht gekoppelt"}
 if m.cluster!=nil{
  deadline:=12*time.Second
  if m.cluster.writable()&&m.cluster.syncState()=="offline"{deadline=3*time.Second}
  reply,e:=m.cluster.call(peerRequest{Op:"fleet-wol"},deadline)
  if e!=nil&&e.Error()=="unsupported peer operation"{reply,e=m.cluster.call(peerRequest{Op:"fleet"},12*time.Second)}
  if e==nil&&reply.Router!=nil&&reply.Router.House==remote.House{
   remote=*reply.Router;m.cluster.markPeer()
  }else{remote.Error="Partnerrouter derzeit nicht erreichbar";m.cluster.includeOffline(&local)}
 }
 sites:=[]routerView{local,remote};sort.Slice(sites,func(i,j int)bool{return sites[i].House<sites[j].House})
 return fleetView{sites}
}
func runManagement(name string,args ...string)error{
 ctx,cancel:=context.WithTimeout(context.Background(),90*time.Second);defer cancel()
 cmd:=exec.CommandContext(ctx,name,args...)
 // Never return arbitrary script output to the phone (it can contain local
 // diagnostics). A subsequent read-only status call verifies actual state.
 cmd.Stdout=io.Discard;cmd.Stderr=io.Discard
 if e:=cmd.Run();e!=nil{return errors.New("operation failed or timed out; refresh router status before retrying")}
 return nil
}
func (m *manager) manage(q manageRequest,allowRemote bool)error{
 if !validHouse(q.House){return errors.New("invalid house")}
 if q.House!=m.c.House{
  if !allowRemote||m.cluster==nil{return errors.New("target router not paired")}
  if strings.HasPrefix(q.Action,"device-") && m.cluster.writable(){
   if q.IP!=""||q.MAC!=""||!validToken(q.ID){return errors.New("invalid device ID")}
   return m.deviceAction("",q.ID,strings.TrimPrefix(q.Action,"device-"),q.Seconds)
  }
  _,e:=m.cluster.call(peerRequest{Op:"manage",Manage:q},120*time.Second);return e
 }
 if strings.HasPrefix(q.Action,"wol-"){return m.manageWOL(q)}
 // No arbitrary shell, command names, paths, or user-generated shell strings.
 if strings.HasPrefix(q.Action,"device-"){
  if q.IP!=""||q.MAC!=""||!validToken(q.ID){return errors.New("invalid device ID")}
  return m.deviceAction("",q.ID,strings.TrimPrefix(q.Action,"device-"),q.Seconds)
 }
 m.management.Lock();defer m.management.Unlock()
 if strings.HasPrefix(q.Action,"taildns-"){return m.manageTailDNSLocked(q)}
 if strings.HasPrefix(q.Action,"s2s-"){
  v:=m.s2sStatus();if !v.Installed||v.Error!=""{return errors.New("S2S status or site mapping invalid")}
  action:=strings.TrimPrefix(q.Action,"s2s-")
  var args []string
  switch action{
  case "add","remove":
   ip,e:=netip.ParseAddr(q.IP);if e!=nil||!validIP(m.c,ip){return errors.New("only local host IPs are allowed")}
   args=[]string{action,ip.String()}
  case "pause":args=[]string{"pause"}
  case "enable":
   if !q.Confirm{return errors.New("explicit confirmation required")}
   if m.cluster==nil{return errors.New("pair both routers and review both exclusion lists first")}
   // A live authenticated partner is necessary but does not approve routes or
   // prove the other site's forwarding active. User must review both lists.
   reply,e:=m.cluster.call(peerRequest{Op:"fleet"},12*time.Second)
   if e!=nil||reply.Router==nil||!reply.Router.S2S.Installed||reply.Router.S2S.Error!=""||reply.Router.S2S.Hooks!="first"||v.Hooks!="first"{
    return errors.New("both router policies must be available and verified")
   }
   args=[]string{"enable"}
  default:return errors.New("unsupported S2S action")
  }
  // Restore dedicated management hooks before sending the write response.
  // The legacy script may rebuild G5S2S_IN, including on partial failure.
  // The management lock is already held; never reacquire it here.
  e:=runManagement(s2sPath,args...)
  if m.cluster!=nil{_ = m.peerFirewall()}
  m.restoreRemoteLocked()
  m.reconcileTailDNSLocked()
  return e
 }
 if strings.HasPrefix(q.Action,"manual-"){
  action:=strings.TrimPrefix(q.Action,"manual-")
  ip,e:=netip.ParseAddr(q.IP);if e!=nil||!validIP(m.c,ip){return errors.New("only local host IPs are allowed")}
  args:=[]string{action,ip.String()}
  switch action{
  case "add","bind-mac":
   // Avoid an independent manual opt-in bypassing the shared opt-out.
   m.mu.Lock()
   lm,_:=m.leaseMap()
   for mac:=range m.devices{if l,ok:=lm[mac];ok&&l.IP==ip{m.mu.Unlock();return errors.New("already managed by Home Protect")}}
   if action=="bind-mac"{
    mac:=normalizeMAC(q.MAC)
    if mac==""{m.mu.Unlock();return errors.New("invalid MAC")}
    if _,ok:=m.devices[mac];ok{m.mu.Unlock();return errors.New("already managed by Home Protect")}
    l,ok:=lm[mac];if !ok||l.IP!=ip{m.mu.Unlock();return errors.New("MAC must match a DHCP lease")}
    args=append(args,mac)
   }
   m.mu.Unlock()
  case "remove","resume","unbind-mac":
  case "pause":
   if q.Seconds<1||q.Seconds>3600{return errors.New("invalid duration")};args=append(args,fmt.Sprint(q.Seconds))
  default:return errors.New("unsupported manual adblock action")
  }
  return runManagement(adPath,args...)
 }
 return errors.New("unsupported management action")
}
