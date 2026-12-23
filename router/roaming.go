package main

// Optional two-router federation. Both paired houses write locally after the first v2 handshake.
// Local DNS filtering stays local; House 2 supplies the initial snapshot.
// No device bearer tokens are sent to the peer: only their SHA-256 hashes.
import (
 "bytes"
 "crypto/sha256"
 "crypto/subtle"
 "crypto/tls"
 "encoding/hex"
 "encoding/json"
 "errors"
 "io"
 "log"
 "net"
 "net/http"
 "net/netip"
 "os"
 "reflect"
 "strings"
 "sync"
 "time"
)
const peerPort="9444"
const peerPath="/peer/v1"
const hubHouse="2"

type peerConfig struct { LocalIP string; PeerIP string; PeerPin string; SharedKey string }
type roamRecord struct { Bindings map[string]string; PauseUntil int64 }
type registry map[string]roamRecord
type roamRequest struct { House string; MAC string; Hash string; Action string; Seconds int; ID string }
type peerRequest struct { Exit *exitHandshake `json:",omitempty"`; Ops *opsRequest `json:",omitempty"`; Sync *replicaRequest `json:",omitempty"`; Diag []string `json:",omitempty"`; Op string; Change roamRequest; Manage manageRequest; DNS *dnsRequest `json:",omitempty"` }
type peerReply struct { Ops *opsResult `json:",omitempty"`; Sync *replicaReply `json:",omitempty"`; Ack string `json:",omitempty"`; Registry registry; Router *routerView; Error string; DNS *dnsResult `json:",omitempty"` }
type cluster struct {
 mu sync.Mutex
 opMu sync.Mutex
 cfg peerConfig
 house string
 path string
 records registry
 lastPeer time.Time
 db replica
 dbPath string
 lastSync time.Time
 syncDigest string
}
func otherHouse(h string)string{if h=="1"{return "2"};return "1"}
func houseGateway(h string)string{if h=="1"{return "192.168.8.1"};return "192.168.254.1"}
func validHouse(h string)bool{return h=="1"||h=="2"}
func tsAddr(s string)bool{
 a,e:=netip.ParseAddr(s)
 return e==nil&&a.Is4()&&a.String()==s&&netip.MustParsePrefix("100.64.0.0/10").Contains(a)
}
func (p peerConfig) valid()bool{
 return tsAddr(p.LocalIP)&&tsAddr(p.PeerIP)&&p.LocalIP!=p.PeerIP&&validToken(p.PeerPin)&&p.PeerPin==strings.ToLower(p.PeerPin)&&validToken(p.SharedKey)
}
func localTS()string{
 s,e:=runCommand("ip","-4","addr","show","dev","tailscale0");if e!=nil{return ""}
 for _,line:=range strings.Split(s,"\n"){
  f:=strings.Fields(line)
  if len(f)>=2&&f[0]=="inet"{a:=strings.Split(f[1],"/")[0];if tsAddr(a){return a}}
 }
 return ""
}
func strictReader(r io.Reader,dst any)error{
 d:=json.NewDecoder(r);d.DisallowUnknownFields()
 if e:=d.Decode(dst);e!=nil{return e}
 var extra any;if d.Decode(&extra)!=io.EOF{return errors.New("trailing data")};return nil
}
func configurePeer(c config)error{
 var p peerConfig
 if e:=strictReader(io.LimitReader(os.Stdin,4097),&p);e!=nil{return errors.New("invalid peer JSON")}
 if !p.valid()||p.LocalIP!=localTS(){return errors.New("invalid peer configuration or local Tailscale IPv4 mismatch")}
 if fp,e:=fingerprint();e!=nil||fp==p.PeerPin{return errors.New("peer certificate must be distinct from local certificate")}
 // Existing authority must not be silently reconfigured to another peer.
 if b,e:=os.ReadFile(base+"/peer.json");e==nil{
  var old peerConfig;if json.Unmarshal(b,&old)!=nil||old!=p{return errors.New("peer already configured; changing trust requires an explicit migration")}
  return nil
 }else if !os.IsNotExist(e){return e}
 if c.House=="1"{
  b,e:=os.ReadFile(base+"/companion.json")
  if e==nil{
   var old map[string]device
   if json.Unmarshal(b,&old)!=nil||len(old)!=0{return errors.New("secondary has standalone registrations; migrate them before pairing")}
  }else if !os.IsNotExist(e){return e}
 }
 b,e:=json.Marshal(p);if e!=nil{return e}
 return atomic(base+"/peer.json",b)
}
func copyRegistry(r registry)registry{
 out:=registry{}
 for h,v:=range r{b:=map[string]string{};for k,m:=range v.Bindings{b[k]=m};out[h]=roamRecord{b,v.PauseUntil}}
 return out
}
func validateRegistry(r registry)error{
 if r==nil||len(r)>254{return errors.New("invalid registry size")}
 owners:=map[string]bool{}
 for hash,rec:=range r{
  if !validToken(hash)||hash!=strings.ToLower(hash)||len(rec.Bindings)<1||len(rec.Bindings)>2||rec.PauseUntil<0{return errors.New("invalid registry record")}
  for house,mac:=range rec.Bindings{
   if !validHouse(house)||mac==""||normalizeMAC(mac)!=mac||owners[house+"/"+mac]{return errors.New("duplicate or invalid site binding")}
   owners[house+"/"+mac]=true
  }
 }
 return nil
}
func deviceID(hash string)string{return digest("g5tc-device-id:"+hash)}
func hashForID(r registry,id string)string{
 for hash:=range r{if deviceID(hash)==id{return hash}}
 return ""
}
// Prefer an explicit binding. A MAC already known only at the other site
// is a candidate for roaming, never allowed to override an explicit binding.
func bindingOwner(r registry,house,mac string)(string,bool){
 for hash,rec:=range r{if rec.Bindings[house]==mac{return hash,false}}
 owner:=""
 for hash,rec:=range r{if rec.Bindings[house]==""&&rec.Bindings[otherHouse(house)]==mac{
  if owner!=""&&owner!=hash{return "",true};owner=hash
 }}
 return owner,false
}
func migrateRegistry(house string,old map[string]device)(registry,error){
 r:=registry{}
 for mac,d:=range old{
  if _,ok:=r[d.TokenHash];ok{return nil,errors.New("duplicate identity in standalone registry")}
  r[d.TokenHash]=roamRecord{Bindings:map[string]string{house:mac}}
 }
 return r,validateRegistry(r)
}
func openCluster(c config,old map[string]device)(*cluster,error){
 b,e:=os.ReadFile(base+"/peer.json")
 path:=base+"/roaming.json";if c.House!=hubHouse{path=base+"/roaming-cache.json"}
 if os.IsNotExist(e){
  if _,se:=os.Stat(base+"/roaming-v2.json");!os.IsNotExist(se){return nil,errors.New("missing peer configuration for replicated registry")}
  if _,se:=os.Stat(path);se==nil{return nil,errors.New("paired registry exists without peer configuration; refusing unsafe standalone fallback")}
  return nil,nil
 }
 if e!=nil{return nil,e}
 var p peerConfig
 if json.Unmarshal(b,&p)!=nil||!p.valid(){return nil,errors.New("invalid peer configuration")}
 cl:=&cluster{cfg:p,house:c.House,path:path,records:registry{},dbPath:base+"/roaming-v2.json"}
 if data,err:=os.ReadFile(cl.dbPath);err==nil{
  db,err:=readReplica(data,c.House);if err!=nil{return nil,err}
  cl.db=db;cl.records=db.project();return cl,nil
 }else if !os.IsNotExist(err){return nil,err}
 if data,e:=os.ReadFile(path);e==nil{
  if json.Unmarshal(data,&cl.records)!=nil||validateRegistry(cl.records)!=nil{return nil,errors.New("invalid saved roaming registry")}
 }else if !os.IsNotExist(e){return nil,e}else if c.House==hubHouse{
  cl.records,e=migrateRegistry(c.House,old);if e!=nil{return nil,e}
  if e=cl.persist(cl.records);e!=nil{return nil,e}
 }else if len(old)!=0{return nil,errors.New("secondary standalone registrations require migration")}
 return cl,nil
}
func (c *cluster) persist(r registry)error{
 b,e:=json.Marshal(r);if e!=nil{return e};return atomic(c.path,b)
}
func (c *cluster) snapshot()registry{c.mu.Lock();defer c.mu.Unlock();return copyRegistry(c.records)}
func (c *cluster) has(hash string)bool{c.mu.Lock();defer c.mu.Unlock();_,ok:=c.records[hash];return ok}
func (c *cluster) syncState()string{
 c.mu.Lock();defer c.mu.Unlock()
 if c.db!=nil{if time.Since(c.lastSync)<=45*time.Second{return "connected"};return "offline"}
 if time.Since(c.lastPeer)<=45*time.Second{return "connected"}
 return "offline"
}
// Apply only a verified local identity or a separately authenticated admin ID.
// Unknown visits never enroll; a different key cannot take over an existing MAC.
func applyRoam(old registry,q roamRequest,now time.Time)(registry,error){
 r:=copyRegistry(old)
 if !validHouse(q.House){return nil,errors.New("invalid house")}
 if q.Action=="snapshot"{
  if q.Hash!=""||q.MAC!=""||q.ID!=""||q.Seconds!=0{return nil,errors.New("invalid snapshot request")}
  return r,nil
 }
 admin:=q.ID!=""
 hash:=q.Hash
 if admin{
  if q.Hash!=""||q.MAC!=""||!validToken(q.ID){return nil,errors.New("invalid admin device ID")}
  hash=hashForID(r,q.ID);if hash==""{return nil,errors.New("unknown device")}
  if q.Action!="pause"&&q.Action!="resume"&&q.Action!="remove"{return nil,errors.New("invalid admin action")}
 }else{
  if !validToken(hash)||hash!=strings.ToLower(hash)||q.MAC==""||normalizeMAC(q.MAC)!=q.MAC{return nil,errors.New("invalid device identity")}
  if owner,ambiguous:=bindingOwner(r,q.House,q.MAC);ambiguous||(owner!=""&&owner!=hash){
   return nil,errors.New("MAC belongs to a different registration; administrator removal required")
  }
 }
 rec,exists:=r[hash]
 switch q.Action{
 case "visit":
  if !exists{return r,nil}
 case "enroll":
  if !exists{
   if len(r)>=254{return nil,errors.New("registration limit")}
   rec=roamRecord{Bindings:map[string]string{}}
  }
 case "pause":
  if !exists||q.Seconds<1||q.Seconds>3600{return nil,errors.New("invalid pause or unknown registration")}
  rec.PauseUntil=now.Unix()+int64(q.Seconds)
 case "resume":
  if !exists{return nil,errors.New("not enrolled")};rec.PauseUntil=0
 case "remove":
  if !exists{return nil,errors.New("not enrolled")};delete(r,hash);return r,nil
 default:return nil,errors.New("unsupported registry action")
 }
 if !admin{rec.Bindings[q.House]=q.MAC}
 r[hash]=rec
 return r,validateRegistry(r)
}
func (c *cluster) authority(q roamRequest)(registry,error){
 // Legacy path is sealed once v2 has started.
 if c.db!=nil{return nil,errors.New("registry v2 required")}
 if c.house!=hubHouse{return nil,errors.New("not registry authority")}
 updated,e:=applyRoam(c.records,q,time.Now());if e!=nil{return nil,e}
 if !reflect.DeepEqual(updated,c.records){
  if e=c.persist(updated);e!=nil{return nil,errors.New("could not save registry")}
  c.records=updated
 }
 return copyRegistry(c.records),nil
}
func (c *cluster) transact(q roamRequest)error{
 if q.House!=c.house{return errors.New("wrong local house")}
 c.mu.Lock();defer c.mu.Unlock()
 if c.db!=nil{return c.localEdit(q,time.Now())}
 if c.house==hubHouse{_,e:=c.authority(q);return e}
 return errors.New("initial device sync pending")
}
func (c *cluster) markPeer(){c.mu.Lock();c.lastPeer=time.Now();c.mu.Unlock()}
func (c *cluster) call(q peerRequest,timeout time.Duration)(peerReply,error){
 var result peerReply
 payload,e:=json.Marshal(q);if e!=nil{return result,e}
 client:=c.peerClient(timeout)
 defer client.CloseIdleConnections()
 req,e:=http.NewRequest(http.MethodPost,"https://"+net.JoinHostPort(c.cfg.PeerIP,peerPort)+peerPath,bytes.NewReader(payload));if e!=nil{return result,e}
 req.Header.Set("Authorization","Bearer "+c.cfg.SharedKey);req.Header.Set("Content-Type","application/json")
 resp,e:=client.Do(req);if e!=nil{return result,errors.New("partner router unavailable or TLS verification failed")}
 defer resp.Body.Close()
 if e=strictReader(io.LimitReader(resp.Body,1024*1024),&result);e!=nil{return result,errors.New("invalid peer response")}
 if resp.StatusCode!=200||result.Error!=""{if result.Error!=""{return result,errors.New(result.Error)};return result,errors.New("peer request failed")}
 return result,nil
}
func(c *cluster)peerClient(timeout time.Duration)*http.Client{
 // An IP SAN for the remote LAN identity is deliberately checked even though
 // the TCP connection goes to its Tailscale IP. The exact leaf pin is mandatory.
 cfg:=&tls.Config{MinVersion:tls.VersionTLS12,InsecureSkipVerify:true,VerifyConnection:func(cs tls.ConnectionState)error{
  if len(cs.PeerCertificates)<1{return errors.New("missing peer certificate")}
  leaf:=cs.PeerCertificates[0];sum:=sha256.Sum256(leaf.Raw)
  if subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])),[]byte(c.cfg.PeerPin))!=1{return errors.New("peer certificate pin mismatch")}
  now:=time.Now();if now.Before(leaf.NotBefore)||now.After(leaf.NotAfter){return errors.New("peer certificate expired or not yet valid")}
  return leaf.VerifyHostname(houseGateway(otherHouse(c.house)))
 }}
 dialer:=&net.Dialer{Timeout:4*time.Second,LocalAddr:&net.TCPAddr{IP:net.ParseIP(c.cfg.LocalIP)}}
 transport:=&http.Transport{TLSClientConfig:cfg,DialContext:dialer.DialContext,TLSHandshakeTimeout:4*time.Second,DisableKeepAlives:true}
 return &http.Client{Transport:transport,Timeout:timeout,CheckRedirect:func(*http.Request,[]*http.Request)error{return errors.New("peer redirects forbidden")}}
}
func (m *manager) peerFirewall()error{
 if m.cluster==nil{return nil}
 // Reuse the S2S INPUT chain without moving its early hook. The explicit
 // peer-only rule is inserted after INVALID drop and before the final drop.
 out,e:=m.run("iptables","-S","INPUT")
 if e!=nil{return e}
 first:="";for _,line:=range strings.Split(out,"\n"){if strings.HasPrefix(line,"-A INPUT "){first=line;break}}
 if first!="-A INPUT -j G5S2S_IN"{return errors.New("S2S INPUT hook not first")}
 p:=m.cluster.cfg
 args:=[]string{"-i","tailscale0","-s",p.PeerIP+"/32","-d",p.LocalIP+"/32","-p","tcp","--dport",peerPort,"-j","ACCEPT"}
 if m.cmd("iptables",append([]string{"-w","2","-C","G5S2S_IN"},args...)...)==nil{return nil}
 return m.cmd("iptables",append([]string{"-w","2","-I","G5S2S_IN","3"},args...)...)
}
func (m *manager) servePeer(){
 c:=m.cluster
 for {
  ln,index,e:=listenTail(c.cfg.LocalIP,peerPort)
  if e!=nil{time.Sleep(10*time.Second);continue}
  srv:=&http.Server{Handler:http.HandlerFunc(m.peerHandler),ReadHeaderTimeout:4*time.Second,ReadTimeout:10*time.Second,WriteTimeout:150*time.Second,IdleTimeout:10*time.Second,MaxHeaderBytes:8192,TLSConfig:&tls.Config{MinVersion:tls.VersionTLS12}}
  log.Printf("Private router peer service listening on Tailscale port %s",peerPort)
  done:=make(chan error,1)
  go func(){done<-srv.ServeTLS(ln,base+"/cert.pem",base+"/key.pem")}()
  ticker:=time.NewTicker(5*time.Second);stopped:=false
  for !stopped{select{
   case e=<-done:
    log.Printf("Peer listener stopped: %v",e);stopped=true
   case <-ticker.C:
    if !tailBindingCurrent(index,c.cfg.LocalIP,tailIndex){
     log.Printf("Tailscale binding changed; reopening peer listener");stopped=true
    }
  }}
  ticker.Stop();_=srv.Close();_=ln.Close();time.Sleep(2*time.Second)
 }
}
func (m *manager) peerHandler(w http.ResponseWriter,r *http.Request){
 c:=m.cluster
 host,_,e:=net.SplitHostPort(r.RemoteAddr)
 if e!=nil||host!=c.cfg.PeerIP||r.URL.Path!=peerPath||r.Method!="POST"||r.Header.Get("Origin")!=""||!authorized(digest(c.cfg.SharedKey),bearer(r)){
  jsonOut(w,403,peerReply{Error:"peer authentication failed"});return
 }
 var q peerRequest
 if e=readJSON(w,r,&q,dnsRequestLimit);e!=nil{jsonOut(w,400,peerReply{Error:"invalid peer request"});return}
 if q.Op=="net-copy"{m.sendCopy(w);return}
 if q.Op=="net-exit"{
  ack,err:=m.exitPeer(q.Exit)
  if err!=nil{jsonOut(w,409,peerReply{Error:err.Error()});return}
  jsonOut(w,200,peerReply{Ack:ack});return
 }
 if q.Op=="diag-v2"{m.receiveOrdered(w,q.Diag);return}
 if q.Op=="diag-v1"{m.receiveDiagnostics(w,q.Diag);return}
 if q.Op=="sync-v2"{
  if c.house!=hubHouse||q.Sync==nil{jsonOut(w,403,peerReply{Error:"invalid sync destination"});return}
  answer,changed,err:=c.respondReplica(*q.Sync)
  if err!=nil{jsonOut(w,409,peerReply{Error:"registry synchronization failed"});return}
  if changed{m.projectNow()}
  jsonOut(w,200,peerReply{Sync:&answer});return
 }
 c.markPeer()
 switch q.Op{
 case "ops-v1":
  if q.Ops==nil{problem(w,400,"missing operation");return}
  v,err:=m.localOps(*q.Ops)
  if err!=nil{problem(w,409,err.Error());return}
  jsonOut(w,200,peerReply{Ops:v})
 case "registry":
  if c.house!=hubHouse||q.Change.House!=otherHouse(c.house){jsonOut(w,403,peerReply{Error:"invalid registry authority or site"});return}
  c.mu.Lock();reg,e:=c.authority(q.Change);c.mu.Unlock()
  if e!=nil{jsonOut(w,409,peerReply{Error:e.Error()});return}
  if q.Change.Action!="snapshot"{m.projectNow()}
  jsonOut(w,200,peerReply{Registry:reg})
 case "fleet","fleet-wol":
  v:=m.localRouter();if q.Op=="fleet-wol"{v.WOL=m.wolStatus();v.TailDNS=m.tailDNSStatus()}else{for i:=range v.Devices{v.Devices[i].Hostname=""}};jsonOut(w,200,peerReply{Router:&v})
 case "dns-read","dns-write":
  if q.DNS==nil||q.DNS.House!=m.c.House{jsonOut(w,400,peerReply{Error:"wrong DNS target"});return}
  result,e:=m.dnsOperation(*q.DNS,q.Op=="dns-write",false)
  if e!=nil{jsonOut(w,409,peerReply{Error:e.Error()});return}
  jsonOut(w,200,peerReply{DNS:&result})
 case "manage":
  // A paired router is a trusted administrative peer. Never proxy recursively.
  if q.Manage.House!=m.c.House{jsonOut(w,403,peerReply{Error:"wrong target site"});return}
  if e=m.manage(q.Manage,false);e!=nil{jsonOut(w,409,peerReply{Error:e.Error()});return}
  jsonOut(w,200,peerReply{})
 default:jsonOut(w,404,peerReply{Error:"unsupported peer operation"})
 }
}
func projectRegistry(r registry,house string,lm map[string]lease,now time.Time)(map[string]device,map[string]time.Time){
 desired:=map[string]device{};pauses:=map[string]time.Time{}
 for hash,rec:=range r{
  mac:=rec.Bindings[house]
  if mac==""{
   mac=rec.Bindings[otherHouse(house)]
   owner,ambiguous:=bindingOwner(r,house,mac)
   if _,ok:=lm[mac];!ok||ambiguous||owner!=hash{continue}
  }
  desired[mac]=device{TokenHash:hash}
  until:=time.Unix(rec.PauseUntil,0)
  if until.After(now)&&until.Before(now.Add(3601*time.Second)){pauses[mac]=until}
 }
 return desired,pauses
}
func (m *manager) projectLocked(lm map[string]lease){
 if m.cluster==nil{return}
 now:=time.Now()
 desired,pauses:=projectRegistry(m.cluster.snapshot(),m.c.House,lm,now)
 for mac,d:=range m.devices{
  next,ok:=desired[mac]
  if !ok||next.TokenHash!=d.TokenHash||(pauses[mac].After(now)&&!m.paused[mac].After(now)){
   if e:=m.deactivate(mac,lm);e!=nil{m.failopen(lm)}
  }else if m.paused[mac].After(now)&&!pauses[mac].After(now){m.forget(mac,lm)}
 }
 m.devices=desired;m.paused=pauses
}
func (m *manager) projectNow(){
 m.mu.Lock();defer m.mu.Unlock()
 lm,e:=m.leaseMap();if e!=nil{m.failopen(nil);return}
 m.projectLocked(lm)
}
func (m *manager) roamingSelf(w http.ResponseWriter,r *http.Request,l lease,token string){
 action:="visit";seconds:=0
 if r.Method=="GET"&&r.URL.Path=="/v1/self"{
  // A visit attaches a newly randomized site-specific MAC only when the
  // existing device bearer authenticates to the shared registry.
 }else if r.Method=="POST"&&strings.HasPrefix(r.URL.Path,"/v1/self/"){
  action=strings.TrimPrefix(r.URL.Path,"/v1/self/")
  if action!="enroll"&&action!="pause"&&action!="resume"&&action!="remove"&&action!="visit"{problem(w,404,"not found");return}
  q,e:=decode(w,r);if e!=nil||q.MAC!=""||q.Action!=""{problem(w,400,"invalid self request");return};seconds=q.Seconds
 }else{problem(w,404,"not found");return}
 if !validToken(token){problem(w,401,"device token invalid");return}
 if action=="enroll"&&m.legacy(l){problem(w,409,"device is already manually managed");return}
 e:=m.cluster.transact(roamRequest{House:m.c.House,MAC:l.MAC,Hash:digest(token),Action:action,Seconds:seconds})
 if e!=nil&&action!="visit"{problem(w,409,e.Error());return}
 m.mu.Lock();defer m.mu.Unlock()
 lm,le:=m.leaseMap();if le==nil{m.projectLocked(lm)}else{m.failopen(nil)}
 m.markSeen(l.MAC)
 v:=m.selfView(l,token)
 if e!=nil&&action=="visit"&&!v.Registered&&!v.Legacy&&m.cluster.syncState()=="offline"&&m.c.House!=hubHouse{
  v.State="sync_pending";v.Authorized=false
 }
 jsonOut(w,200,v)
}
func (m *manager) markSeen(mac string){
 if _,ok:=m.devices[mac];!ok{return}
 if m.seen==nil{m.seen=map[string]time.Time{}}
 m.seen[mac]=time.Now()
}
func (m *manager) observeLocked(lm map[string]lease){
 out,e:=m.run("ip","-4","neigh","show","dev",iface);if e!=nil{return}
 for _,line:=range strings.Split(out,"\n"){
  f:=strings.Fields(line);if len(f)==0||f[len(f)-1]!="REACHABLE"{continue}
  ip,e:=netip.ParseAddr(f[0]);if e!=nil{continue}
  mac:=neighborMAC(line,ip);if l,ok:=lm[mac];ok&&l.IP==ip{m.markSeen(mac)}
 }
 for mac:=range m.seen{if _,ok:=m.devices[mac];!ok{delete(m.seen,mac)}}
}
func (m *manager) adminSnapshotLocked()adminView{
 v:=adminView{House:m.c.House,Healthy:m.fresh(),Devices:[]adminDevice{}}
 lm,_:=m.leaseMap()
 for mac,d:=range m.devices{
  s,n:=m.state(mac);last:=m.seen[mac];row:=adminDevice{MAC:mac,State:s,Remaining:n,ID:deviceID(d.TokenHash)}
  if l,ok:=lm[mac];ok{row.IP=l.IP.String();row.Hostname=l.Hostname}
  if !last.IsZero(){row.LastSeen=last.Unix();row.Present=time.Since(last)<45*time.Second}
  v.Devices=append(v.Devices,row)
 }
 return v
}
func (m *manager) deviceAction(mac,id,action string,seconds int)error{
 if action!="pause"&&action!="resume"&&action!="remove"{return errors.New("invalid device action")}
 if m.cluster!=nil{
  if id==""{m.mu.Lock();d,ok:=m.devices[mac];m.mu.Unlock();if !ok{return errors.New("unknown device")};id=deviceID(d.TokenHash)}
  if e:=m.cluster.transact(roamRequest{House:m.c.House,ID:id,Action:action,Seconds:seconds});e!=nil{return e}
  m.projectNow();return nil
 }
 m.mu.Lock();defer m.mu.Unlock()
 if id!=""{
  mac="";for k,d:=range m.devices{if deviceID(d.TokenHash)==id{mac=k;break}}
 }
 if _,ok:=m.devices[mac];!ok{return errors.New("unknown device")}
 return m.change(mac,action,seconds)
}
