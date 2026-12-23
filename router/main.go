// Linux-only router service. No shell command is constructed from HTTP input.
package main

import (
 "context"
 "crypto/ecdsa"
 "crypto/elliptic"
 "crypto/rand"
 "crypto/sha256"
 "crypto/subtle"
 "crypto/tls"
 "crypto/x509"
 "crypto/x509/pkix"
 "encoding/hex"
 "encoding/json"
 "encoding/pem"
 "errors"
 "fmt"
 "io"
 "log"
 "math/big"
 "net"
 "net/http"
 "net/netip"
 "os"
 "os/exec"
 "path/filepath"
 "strconv"
 "strings"
 "sync"
 "syscall"
 "time"
)

const (
 base = "/data/g5tc-manager"
 ad = "/data/g5tc-adblock"
 leases = "/tmp/dhcp.leases"
 active = "g5hp_active"
 next = "g5hp_next"
 ttl = "30"
 iface = "br-lan"
 port = "9443"
 version = "0.9.2"
)
type device struct { TokenHash string }
type config struct { House string; Gateway netip.Addr; LAN netip.Prefix; V6 netip.Addr; LeaseFormat string }
type view struct { House string; State string; Healthy bool; Registered bool; Paired bool; Authorized bool; Remaining int; Legacy bool; PeerHouse string; PeerPin string; Sync string }
type adminView struct { House string; Healthy bool; Devices []adminDevice }
type adminDevice struct { MAC string; State string; Remaining int; ID string; IP string; LastSeen int64; Present bool; Hostname string `json:",omitempty"` }
type request struct { Seconds int; MAC string; Action string }
type lease struct { MAC string; IP netip.Addr; Hostname string }
type runner func(string,...string)(string,error)
type manager struct {
 center networkCenter
 mu sync.Mutex
 c config
 devices map[string]device
 paused map[string]time.Time
 healthy bool
 checked time.Time
 last map[string]bool
 run runner
 path string
 adminHash string
 cluster *cluster
 remote *remoteRuntime
 seen map[string]time.Time
 clockMu sync.Mutex
 clockState clockView
 management sync.Mutex
 dnsMu sync.Mutex
 wolMu sync.Mutex
 lastWOL time.Time
 tailDNSState string // protected by management
}
func runCommand(name string,args ...string)(string,error){
 ctx,cancel:=context.WithTimeout(context.Background(),4*time.Second);defer cancel()
 b,err:=exec.CommandContext(ctx,name,args...).CombinedOutput()
 return string(b),err
}
func readTrim(path string)(string,error){b,e:=os.ReadFile(path);return strings.TrimSpace(string(b)),e}
func loadConfig()(config,error){
 var c config
 h,e:=readTrim(ad+"/site");if e!=nil{return c,e}
 switch h {case "1":c.LAN=netip.MustParsePrefix("192.168.8.0/24");c.Gateway=netip.MustParseAddr("192.168.8.1")
 case "2":c.LAN=netip.MustParsePrefix("192.168.254.0/24");c.Gateway=netip.MustParseAddr("192.168.254.1")
 default:return c,errors.New("invalid physical house in adblock/site")}
 c.House=h
 v,e:=readTrim(ad+"/ipv6");if e!=nil{return c,e}
 c.V6,e=netip.ParseAddr(v);if e!=nil||!c.V6.Is6()||!c.V6.IsLinkLocalUnicast()||c.V6.Zone()!=""{return c,errors.New("expected configured LAN link-local IPv6")}
 return c,nil
}
func validIP(c config,a netip.Addr)bool{
 if !a.Is4()||!c.LAN.Contains(a)||a==c.Gateway{return false}
 n:=a.As4()[3];return n>=2&&n<=254
}
func normalizeMAC(s string)string{
 m,e:=net.ParseMAC(s);if e!=nil||len(m)!=6||m[0]&1!=0{return ""}
 if m.String()=="00:00:00:00:00:00"{return ""}
 return m.String()
}
// dnsmasq built with HAVE_BROKEN_RTC writes the lease LENGTH, not
// an epoch expiry. The live daemon maintains and prunes the lease file;
// its modification time is NOT the individual lease renewal time.
func detectLeaseFormat(versionOutput string)string{
 for _,field:=range strings.Fields(versionOutput){
  if field=="no-RTC"{return "duration"}
 }
 return "epoch"
}
func leaseFormat(override string, versionOutput string)(string,error){
 switch override{
 case "", "auto":return detectLeaseFormat(versionOutput),nil
 case "epoch","duration":return override,nil
 default:return "",errors.New("invalid lease-format: expected auto, epoch or duration")
 }
}
func configureLeases(c *config)error{
 mode,e:=readTrim(base+"/lease-format")
 if e!=nil&&!os.IsNotExist(e){return e}
 if mode==""&&e==nil{return errors.New("empty lease-format")}
 var output string
 if mode==""||mode=="auto"{
  output,e=runCommand("/usr/sbin/dnsmasq","--version")
  if e!=nil{return fmt.Errorf("cannot detect dnsmasq lease format: %w",e)}
  if !strings.Contains(strings.ToLower(output),"dnsmasq"){return errors.New("unexpected dnsmasq version output")}
 }
 c.LeaseFormat,e=leaseFormat(mode,output)
 return e
}
func validLeaseTime(value,now int64,format string)bool{
 if value<0{return false}
 switch format{
 case "","epoch":return value==0||value>now
 case "duration":
  // Zero is dnsmasq's infinite lease marker. Reject timestamp-like values
  // and implausibly long durations instead of guessing per record.
  return value<=365*24*60*60
 default:return false
 }
}
func parseLeases(s string, now int64, c config)map[string]lease{
 byMAC:=map[string]lease{}; byIP:=map[netip.Addr]string{};bad:=map[string]bool{}
 for _,line:=range strings.Split(s,"\n"){
  f:=strings.Fields(line);if len(f)<3{continue}
  exp,e:=strconv.ParseInt(f[0],10,64);if e!=nil||!validLeaseTime(exp,now,c.LeaseFormat){continue}
  mac:=normalizeMAC(f[1]);ip,e:=netip.ParseAddr(f[2]);if mac==""||e!=nil||!validIP(c,ip){continue}
  if old,ok:=byMAC[mac];ok&&old.IP!=ip{bad[mac]=true}
  if old,ok:=byIP[ip];ok&&old!=mac{bad[old]=true;bad[mac]=true}
  hostname:="";if len(f)>3{hostname=cleanHostname(f[3])}
  byIP[ip]=mac;byMAC[mac]=lease{MAC:mac,IP:ip,Hostname:hostname}
 }
 for mac:=range bad{delete(byMAC,mac)}
 return byMAC
}
func (m *manager) leaseMap()(map[string]lease,error){
 b,e:=os.ReadFile(leases);if e!=nil{return nil,e}
 return parseLeases(string(b),time.Now().Unix(),m.c),nil
}
func neighborMAC(s string,ip netip.Addr)string{
 for _,line:=range strings.Split(s,"\n"){
  f:=strings.Fields(line);if len(f)<3||f[0]!=ip.String(){continue}
  // Reject unresolved / failed entries. A verified DHCP lease is also required.
  for _,x:=range f{if x=="FAILED"||x=="INCOMPLETE"{return ""}}
  for i:=1;i+1<len(f);i++{if f[i]=="lladdr"{return normalizeMAC(f[i+1])}}
 }
 return ""
}
func (m *manager) peer(r *http.Request)(lease,error){
 host,_,e:=net.SplitHostPort(r.RemoteAddr);if e!=nil{return lease{},e}
 ip,e:=netip.ParseAddr(host);if e!=nil{return lease{},errors.New("invalid peer IP")}
 return m.identifyIP(ip)
}
func (m *manager) identifyIP(ip netip.Addr)(lease,error){
 if !validIP(m.c,ip){return lease{},errors.New("only direct local LAN clients")}
 out,e:=m.run("ip","-4","neigh","show","to",ip.String(),"dev",iface);if e!=nil{return lease{},e}
 mac:=neighborMAC(out,ip);if mac==""{return lease{},errors.New("client MAC not resolved")}
 lm,e:=m.leaseMap();if e!=nil{return lease{},e}
 l,ok:=lm[mac];if !ok{return lease{},errors.New("ARP MAC has no valid unambiguous DHCP lease")}
 if l.IP!=ip{return lease{},errors.New("DHCP lease IP does not match ARP peer")}
 return l,nil
}
func digest(token string)string{h:=sha256.Sum256([]byte(token));return hex.EncodeToString(h[:])}
func validToken(t string)bool{b,e:=hex.DecodeString(t);return e==nil&&len(b)==32&&len(t)==64}
func authorized(hash,token string)bool{return validToken(token)&&len(hash)==64&&subtle.ConstantTimeCompare([]byte(hash),[]byte(digest(token)))==1}
func bearer(r *http.Request)string{v:=r.Header.Get("Authorization");if !strings.HasPrefix(v,"Bearer "){return ""};return strings.TrimPrefix(v,"Bearer ")}
func atomic(path string,b []byte)error{
 f,e:=os.CreateTemp(filepath.Dir(path),".new-");if e!=nil{return e}
 name:=f.Name();defer os.Remove(name)
 if e=f.Chmod(0600);e==nil{_,e=f.Write(b)}
 if e==nil{e=f.Sync()};ce:=f.Close();if e==nil{e=ce}
 if e!=nil{return e};return os.Rename(name,path)
}
func (m *manager) save()error{b,e:=json.Marshal(m.devices);if e!=nil{return e};return atomic(m.path,b)}
func (m *manager) legacy(l lease)bool{
 // Do not silently take over pre-existing v0.2 registrations.
 // Fail closed on missing/corrupt legacy registry.
 b,e:=os.ReadFile(ad+"/devices");if e!=nil{return true}
 for _,line:=range strings.Fields(string(b)){if line==l.IP.String(){return true}}
 b,e=os.ReadFile(ad+"/devices.mac");if e!=nil&&!os.IsNotExist(e){return true}
 for _,line:=range strings.Split(string(b),"\n"){f:=strings.Fields(line);if len(f)>=2&&normalizeMAC(f[1])==l.MAC{return true}}
 return false
}
func (m *manager) cmd(n string,a ...string)error{_,e:=m.run(n,a...);if e!=nil{return fmt.Errorf("%s failed: %w",n,e)};return nil}
func (m *manager) setExists(s string)bool{return m.cmd("ipset","list",s)==nil}
func (m *manager) member(s,mac string)bool{return m.cmd("ipset","test",s,mac)==nil}
func (m *manager) sets()error{
 for _,s:=range []string{active,next}{if e:=m.cmd("ipset","create",s,"hash:mac","timeout",ttl,"-exist");e!=nil{return e}}
 return nil
}
func (m *manager) ipt(n string,args ...string)error{return m.cmd(n,append([]string{"-w","2","-t","nat"},args...)...)}
func (m *manager) rules()error{
 for _,v:=range []struct{ bin,chain,dst,target,src string }{
  {"iptables","G5HP4",m.c.Gateway.String(),m.c.Gateway.String()+":5354",m.c.LAN.String()},
  {"ip6tables","G5HP6",m.c.V6.String()+"/128","["+m.c.V6.String()+"]:5354",""},
 }{
  if m.ipt(v.bin,"-S",v.chain)!=nil{if e:=m.ipt(v.bin,"-N",v.chain);e!=nil{return e}}
  for _,p:=range []string{"udp","tcp"}{
   a:=[]string{v.chain,"-p",p,"--dport","53","-m","set","--match-set",active,"src","-j","DNAT","--to-destination",v.target}
   if m.ipt(v.bin,append([]string{"-C"},a...)...)!=nil{if e:=m.ipt(v.bin,append([]string{"-A"},a...)...);e!=nil{return e}}
  }
  a:=[]string{"-i",iface,"-d",v.dst}
  if v.src!=""{a=append(a,"-s",v.src)}
  a=append(a,"-j",v.chain)
  if m.ipt(v.bin,append([]string{"-C","PREROUTING"},a...)...)!=nil{
   if e:=m.ipt(v.bin,append([]string{"-I","PREROUTING","1"},a...)...);e!=nil{return e}
  }
 }
 return nil
}
func (m *manager) forget(mac string,lm map[string]lease){
 // Conntrack cleanup is narrowly scoped to the target client's DNS flows.
 if l,ok:=lm[mac];ok{
  for _,p:=range []string{"udp","tcp"}{_ = m.cmd("conntrack","-D","-f","ipv4","-p",p,"-s",l.IP.String(),"-d",m.c.Gateway.String(),"--dport","53")}
 }
 out,e:=m.run("ip","-6","neigh","show","dev",iface);if e!=nil{return}
 for _,line:=range strings.Split(out,"\n"){
  f:=strings.Fields(line);if len(f)==0{continue}
  ip,e:=netip.ParseAddr(f[0]);if e!=nil||!ip.Is6()||neighborMAC(line,ip)!=mac{continue}
  for _,p:=range []string{"udp","tcp"}{_ = m.cmd("conntrack","-D","-f","ipv6","-p",p,"-s",ip.String(),"-d",m.c.V6.String(),"--dport","53")}
 }
}
func (m *manager) failopen(lm map[string]lease){
 _=m.cmd("ipset","flush",active);m.healthy=false
 for mac:=range m.last{m.forget(mac,lm)}
 m.last=map[string]bool{}
}
func (m *manager) tick() {
 m.mu.Lock();defer m.mu.Unlock()
 lm,e:=m.leaseMap()
 if e!=nil{m.failopen(nil);return}
 m.projectLocked(lm)
 m.observeLocked(lm)
 // The existing tested v0.2 probe checks UDP AND TCP. No DNS forwarding loop.
 if m.cmd(ad+"/dnsprobe",m.c.Gateway.String()+":5354")!=nil||
    m.cmd(ad+"/dnsprobe","["+m.c.V6.String()+"%"+iface+"]:5354")!=nil||
    m.sets()!=nil||m.rules()!=nil||m.cmd("ipset","flush",next)!=nil{
  m.failopen(lm);return
 }
 desired:=map[string]bool{}
 now:=time.Now()
 for mac:=range m.devices{
  if until:=m.paused[mac];until.After(now){continue};delete(m.paused,mac)
  l,ok:=lm[mac];if !ok||m.legacy(l){continue}
  if m.cmd("ipset","add",next,mac,"timeout",ttl,"-exist")!=nil{m.failopen(lm);return}
  desired[mac]=true
 }
 if m.cmd("ipset","swap",next,active)!=nil{m.failopen(lm);return}
 _=m.cmd("ipset","flush",next)
 for mac:=range m.last{if !desired[mac]{m.forget(mac,lm)}}
 for mac:=range desired{if !m.last[mac]{m.forget(mac,lm)}}
 m.last=desired;m.healthy=true;m.checked=now
}
func (m *manager) fresh()bool{return m.healthy&&time.Since(m.checked)<30*time.Second}
func (m *manager) state(mac string)(string,int){
 if _,ok:=m.devices[mac];!ok{return "off",0}
 if n:=int(time.Until(m.paused[mac]).Seconds()+0.999);n>0{return "paused",n}
 if !m.fresh(){return "fallback",0}
 if m.member(active,mac){return "active",0}
 return "pending",0
}
func (m *manager) selfView(l lease,token string)view{
 d,ok:=m.devices[l.MAC];s,n:=m.state(l.MAC)
 v:=view{House:m.c.House,State:s,Healthy:m.fresh(),Registered:ok,Paired:ok,Authorized:!ok||authorized(d.TokenHash,token),Remaining:n,Legacy:m.legacy(l)}
 if m.cluster!=nil{
  v.PeerHouse=otherHouse(m.c.House);v.PeerPin=m.cluster.cfg.PeerPin;v.Sync=m.cluster.syncState()
  if !ok&&validToken(token)&&m.cluster.has(digest(token)){
   v.Registered=true;v.Paired=true;v.State="sync_pending"
  }
 }
 return v
}
func jsonOut(w http.ResponseWriter,status int,v any){w.Header().Set("Content-Type","application/json");w.Header().Set("Cache-Control","no-store");w.WriteHeader(status);_ = json.NewEncoder(w).Encode(v)}
func problem(w http.ResponseWriter,status int,msg string){jsonOut(w,status,map[string]string{"Error":msg})}
func decode(w http.ResponseWriter,r *http.Request)(request,error){
 var q request
 if !strings.HasPrefix(r.Header.Get("Content-Type"),"application/json"){return q,errors.New("JSON required")}
 d:=json.NewDecoder(http.MaxBytesReader(w,r.Body,1024));d.DisallowUnknownFields()
 if e:=d.Decode(&q);e!=nil{return q,e}
 var extra any;if d.Decode(&extra)!=io.EOF{return q,errors.New("trailing data")};return q,nil
}
func (m *manager) deactivate(mac string,lm map[string]lease)error{
 if m.setExists(active){
  if e:=m.cmd("ipset","del",active,mac,"-exist");e!=nil{return e}
 }
 delete(m.last,mac);m.forget(mac,lm);return nil
}
func (m *manager) change(mac,action string,seconds int)error{
 lm,e:=m.leaseMap();if e!=nil{return e}
 switch action{
 case "pause":
  if seconds<1||seconds>3600{return errors.New("duration must be 1..3600 seconds")}
  if e:=m.deactivate(mac,lm);e!=nil{return e}
  m.paused[mac]=time.Now().Add(time.Duration(seconds)*time.Second)
 case "resume":
  delete(m.paused,mac);m.forget(mac,lm)
 case "remove":
  if e:=m.deactivate(mac,lm);e!=nil{return e}
  old:=m.devices[mac];delete(m.devices,mac)
  if e:=m.save();e!=nil{m.devices[mac]=old;return e}
  delete(m.paused,mac)
 default:return errors.New("unknown action")
 }
 return nil
}
func (m *manager) handler(w http.ResponseWriter,r *http.Request){
 w.Header().Set("X-Content-Type-Options","nosniff")
 // No browser API / CORS; explicit header is required even for reads.
 if r.Header.Get("Origin")!=""||r.Header.Get("X-Home-Protect")!="1"{problem(w,403,"native client required");return}
 if r.Method!="GET"&&r.Method!="POST"{problem(w,405,"method");return}
 l,e:=m.peer(r);if e!=nil{problem(w,403,"local Wi-Fi and a matching DHCP lease required");return}
 token:=bearer(r)
 if r.URL.Path=="/v1/pc/roam"&&r.Method=="POST"{m.pollLaptop(w,r,l.MAC,"");return}
 if r.URL.Path=="/v1/pc"&&r.Method=="POST"{m.pollComputer(w,r,l,token);return}
 if strings.HasPrefix(r.URL.Path,"/v1/admin"){m.adminHandler(w,r,token);return}
 if m.cluster!=nil{m.roamingSelf(w,r,l,token);return}
 m.mu.Lock();defer m.mu.Unlock()
 m.markSeen(l.MAC)
 if r.URL.Path=="/v1/self"&&r.Method=="GET"{jsonOut(w,200,m.selfView(l,token));return}
 if r.Method!="POST"{problem(w,404,"not found");return}
 q,e:=decode(w,r);if e!=nil||q.MAC!=""||q.Action!=""{problem(w,400,"invalid self request");return}
 d,exists:=m.devices[l.MAC]
 if !validToken(token)||(exists&&!authorized(d.TokenHash,token)){problem(w,401,"device token invalid");return}
 action:=strings.TrimPrefix(r.URL.Path,"/v1/self/")
 if r.URL.Path!="/v1/self/"+action{problem(w,404,"not found");return}
 if action=="enroll"{
  if m.legacy(l){problem(w,409,"device is already managed by legacy Adblock; remove legacy entry first");return}
  if !exists{
   if len(m.devices)>=254{problem(w,409,"device limit");return}
   m.devices[l.MAC]=device{digest(token)}
   if e=m.save();e!=nil{delete(m.devices,l.MAC);problem(w,503,"could not save registration");return}
  }
  m.markSeen(l.MAC)
 }else{
  if !exists{problem(w,409,"not enrolled");return}
  if e=m.change(l.MAC,action,q.Seconds);e!=nil{problem(w,400,"action failed");return}
 }
 jsonOut(w,200,m.selfView(l,token))
}
func (m *manager) adminHandler(w http.ResponseWriter,r *http.Request,token string){
  if !authorized(m.adminHash,token){problem(w,401,"admin token required");return}
  switch{
  case r.URL.Path=="/v1/admin/ops"&&r.Method=="POST":m.handleOps(w,r);return
  case r.URL.Path=="/v1/admin"&&r.Method=="GET":
   m.mu.Lock();v:=m.adminSnapshotLocked();m.mu.Unlock();jsonOut(w,200,v);return
  case r.URL.Path=="/v1/admin/fleet"&&r.Method=="GET":
   jsonOut(w,200,m.fleet());return
  case (r.URL.Path=="/v1/admin/dns/read"||r.URL.Path=="/v1/admin/dns/write")&&r.Method=="POST":
   var q dnsRequest
   if e:=readJSON(w,r,&q,dnsRequestLimit);e!=nil{problem(w,400,"invalid DNS request");return}
   result,e:=m.dnsOperation(q,r.URL.Path=="/v1/admin/dns/write",true)
   if e!=nil{problem(w,409,e.Error());return}
   jsonOut(w,200,result);return
  case r.URL.Path=="/v1/admin/manage"&&r.Method=="POST":
   var q manageRequest
   if e:=readJSON(w,r,&q,2048);e!=nil{problem(w,400,"invalid management request");return}
   if e:=m.manage(q,true);e!=nil{problem(w,409,e.Error());return}
   jsonOut(w,200,map[string]bool{"OK":true});return
  case r.URL.Path=="/v1/admin/action"&&r.Method=="POST":
   q,e:=decode(w,r);mac:=normalizeMAC(q.MAC)
   if e!=nil||mac==""{problem(w,400,"invalid request");return}
   if e=m.deviceAction(mac,"",q.Action,q.Seconds);e!=nil{problem(w,409,e.Error());return}
   jsonOut(w,200,map[string]bool{"OK":true});return
  default:problem(w,404,"not found");return
  }

}
func randomToken()(string,error){b:=make([]byte,32);_,e:=rand.Read(b);return hex.EncodeToString(b),e}
func initialize(c config)error{
 if e:=os.MkdirAll(base,0700);e!=nil{return e}
 if e:=os.Chmod(base,0700);e!=nil{return e}
 cert,key:=base+"/cert.pem",base+"/key.pem"
 _,ce:=os.Stat(cert);_,ke:=os.Stat(key)
 if os.IsNotExist(ce)&&os.IsNotExist(ke){
  k,e:=ecdsa.GenerateKey(elliptic.P256(),rand.Reader);if e!=nil{return e}
  serial,e:=rand.Int(rand.Reader,new(big.Int).Lsh(big.NewInt(1),128));if e!=nil{return e}
  now:=time.Now()
  t:=x509.Certificate{SerialNumber:serial,Subject:pkix.Name{CommonName:"G5TC Home Protect "+c.House},NotBefore:now.Add(-time.Hour),NotAfter:now.AddDate(5,0,0),IPAddresses:[]net.IP{net.IP(c.Gateway.AsSlice())},KeyUsage:x509.KeyUsageDigitalSignature,ExtKeyUsage:[]x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},BasicConstraintsValid:true}
  der,e:=x509.CreateCertificate(rand.Reader,&t,&t,&k.PublicKey,k);if e!=nil{return e}
  kb,e:=x509.MarshalPKCS8PrivateKey(k);if e!=nil{return e}
  if e=atomic(key,pem.EncodeToMemory(&pem.Block{Type:"PRIVATE KEY",Bytes:kb}));e!=nil{return e}
  if e=atomic(cert,pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE",Bytes:der}));e!=nil{return e}
 }
 if _,e:=tls.LoadX509KeyPair(cert,key);e!=nil{return e}
 if _,e:=os.Stat(base+"/admin.token");os.IsNotExist(e){t,e:=randomToken();if e!=nil{return e};if e=atomic(base+"/admin.token",[]byte(t+"\n"));e!=nil{return e}}
 return nil
}
func fingerprint()(string,error){
 b,e:=os.ReadFile(base+"/cert.pem");if e!=nil{return "",e};p,_:=pem.Decode(b);if p==nil{return "",errors.New("invalid certificate")}
 h:=sha256.Sum256(p.Bytes);return hex.EncodeToString(h[:]),nil
}
func serve(c config)error{
 if e:=configureLeases(&c);e!=nil{return e}
 token,e:=readTrim(base+"/admin.token");if e!=nil||!validToken(token){return errors.New("admin token missing or invalid")}
 m:=&manager{c:c,devices:map[string]device{},paused:map[string]time.Time{},last:map[string]bool{},run:runCommand,path:base+"/companion.json",adminHash:digest(token)}
 if b,e:=os.ReadFile(m.path);e==nil{if e=json.Unmarshal(b,&m.devices);e!=nil{return e};if m.devices==nil{return errors.New("invalid registry")}}else if !os.IsNotExist(e){return e}
 for mac,d:=range m.devices{if normalizeMAC(mac)!=mac||len(d.TokenHash)!=64{return errors.New("invalid registry entry")}}
 m.seen=map[string]time.Time{}
 var e2 error
 m.cluster,e2=openCluster(c,m.devices);if e2!=nil{return e2}
 // Publish all immutable runtime fields before starting any listeners.
 if p,e:=readRemoteConfig();e==nil{m.remote=&remoteRuntime{cfg:p}}else if !os.IsNotExist(e){log.Printf("Remote admin disabled: invalid configuration")}
 if m.cluster!=nil{
  go m.servePeer()
  go func(){for{_=m.peerFirewall();time.Sleep(10*time.Second)}}()
  if c.House=="1"{go m.replicaLoop();go superviseForwarder()}
 }
 // Self-service is still LAN-only. Peer service is separate and opt-in.
 lc:=net.ListenConfig{Control:func(network,address string,raw syscall.RawConn)error{var se error;e:=raw.Control(func(fd uintptr){se=syscall.SetsockoptString(int(fd),syscall.SOL_SOCKET,syscall.SO_BINDTODEVICE,iface)});if e!=nil{return e};return se}}
 ln,e:=lc.Listen(context.Background(),"tcp4",net.JoinHostPort(c.Gateway.String(),port));if e!=nil{return e}
 defer ln.Close()
 if m.remote!=nil{go m.serveRemote()}
 // Optional browser portal: failure never interrupts the original native
 // service, DNS worker, peer listener or remote Master.
 go m.serveWeb()
 go webACMELoop()
 go m.tailDNSLoop()
 go m.confirmUpdate()
 go m.networkLoop()
 go m.automationLoop()
 go m.clockLoop()
 go m.bootDiagnostics()
 go func(){for{m.tick();time.Sleep(10*time.Second)}}()
 srv:=&http.Server{Handler:http.HandlerFunc(m.handler),ReadHeaderTimeout:4*time.Second,ReadTimeout:8*time.Second,WriteTimeout:150*time.Second,IdleTimeout:15*time.Second,MaxHeaderBytes:8192,TLSConfig:&tls.Config{MinVersion:tls.VersionTLS12}}
 log.Printf("Home Protect %s house %s listening locally on %s; DHCP lease format: %s",version,c.House,ln.Addr(),c.LeaseFormat)
 return srv.ServeTLS(ln,base+"/cert.pem",base+"/key.pem")
}
func main(){
 if len(os.Args)==5&&os.Args[1]=="ota-worker"{updateWorker(os.Args[2],os.Args[3],os.Args[4]);return}
 if len(os.Args)==2&&os.Args[1]=="ota-recover"{if e:=recoverUpdate();e!=nil{log.Fatal(e)};return}
 if len(os.Args)==2&&(os.Args[1]=="diag-enable"||os.Args[1]=="diag-disable"||os.Args[1]=="diag-status"){if e:=diagControl(os.Args[1]);e!=nil{log.Fatal(e)};return}
 if len(os.Args)==2&&os.Args[1]=="diag-forward"{if e:=forwardDiagnostics();e!=nil{log.Fatal(e)};return}
 if len(os.Args)==2&&os.Args[1]=="sync-status"{if e:=replicaStatus();e!=nil{log.Fatal(e)};return}
 if len(os.Args)==2&&os.Args[1]=="version"{fmt.Println(version);return}
 if len(os.Args)>=2&&strings.HasPrefix(os.Args[1],"web-acme-"){
  if e:=webACMECommand(os.Args[1:]);e!=nil{log.Fatal(e)};return
 }
 if len(os.Args)>=2&&strings.HasPrefix(os.Args[1],"web-"){
  if e:=webCommand(os.Args[1:]);e!=nil{log.Fatal(e)};return
 }
 if len(os.Args)>=2&&strings.HasPrefix(os.Args[1],"adguard-"){
  if e:=adguardCommand(os.Args[1:]);e!=nil{log.Fatal(e)};return
 }
 if len(os.Args)>=2&&strings.HasPrefix(os.Args[1],"remote-admin-"){
  if e:=remoteCommand(os.Args[1:]);e!=nil{log.Fatal(e)};return
 }
 if len(os.Args)==2&&os.Args[1]=="peer-config"{
  c,e:=loadConfig();if e!=nil{log.Fatal(e)}
  if e=configurePeer(c);e!=nil{log.Fatal(e)}
  fmt.Println("Peer configuration saved. Restart the manager; no subnet routing was enabled.")
  return
 }
 if len(os.Args)==2&&os.Args[1]=="peer-keygen"{t,e:=randomToken();if e!=nil{log.Fatal(e)};fmt.Println(t);return}
 if len(os.Args)==3&&os.Args[1]=="check-client"{
  c,e:=loadConfig();if e!=nil{log.Fatal(e)}
  if e=configureLeases(&c);e!=nil{log.Fatal(e)}
  fmt.Printf("lease_format=%s\n",c.LeaseFormat)
  ip,e:=netip.ParseAddr(os.Args[2]);if e!=nil{log.Fatal("invalid IPv4")}
  m:=&manager{c:c,run:runCommand}
  l,e:=m.identifyIP(ip);if e!=nil{log.Fatal(e)}
  fmt.Printf("client_verified=true ip=%s mac=%s legacy=%t\n",l.IP,l.MAC,m.legacy(l));return
 }
 if len(os.Args)!=2{log.Fatal("usage: g5tc-home-manager init|fingerprint|admin-token|serve|version|check-client IP|peer-config|peer-keygen")}
 c,e:=loadConfig();if e!=nil{log.Fatal(e)}
 switch os.Args[1]{
 case "init":e=initialize(c)
 case "fingerprint":var f string;f,e=fingerprint();if e==nil{fmt.Println(f)}
 case "admin-token":var t string;t,e=readTrim(base+"/admin.token");if e==nil{fmt.Println(t)}
 case "serve":e=serve(c)
 default:e=errors.New("unknown command")
 };if e!=nil{log.Fatal(e)}
}
