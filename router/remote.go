package main
import (
 "context"
 "crypto/tls"
 "encoding/json"
 "errors"
 "fmt"
 "log"
 "net"
 "net/http"
 "os"
 "reflect"
 "sort"
 "strings"
 syncatomic "sync/atomic"
 "syscall"
 "time"
)
const remotePort="9445"
const remoteFile=base+"/remote-admin.json"
const remoteChain="G5RM_IN"
type remoteConfig struct { LocalIP string; Allowed []string }
type remoteRuntime struct { cfg remoteConfig; ready syncatomic.Bool }
func(p remoteConfig)valid()bool{
 if !tsAddr(p.LocalIP)||len(p.Allowed)<1||len(p.Allowed)>16{return false}
 seen:=map[string]bool{}
 for _,ip:=range p.Allowed{if !tsAddr(ip)||ip==p.LocalIP||seen[ip]{return false};seen[ip]=true}
 return true
}
func(p remoteConfig)allows(ip string)bool{for _,a:=range p.Allowed{if a==ip&&tsAddr(ip){return true}};return false}
func readRemoteConfig()(remoteConfig,error){
 var p remoteConfig
 b,e:=os.ReadFile(remoteFile);if e!=nil{return p,e}
 if len(b)>4096||strictReader(strings.NewReader(string(b)),&p)!=nil||!p.valid(){return p,errors.New("invalid remote admin configuration")}
 return p,nil
}
func rulesOf(out,chain string)[]string{
 var result []string
 for _,line:=range strings.Split(out,"\n"){if strings.HasPrefix(line,"-A "+chain+" "){result=append(result,line)}}
 return result
}
func checkRemoteHook(run runner)error{
 out,e:=run("iptables","-w","2","-S","INPUT");if e!=nil{return e}
 lines:=rulesOf(out,"INPUT")
 if len(lines)==0||lines[0]!="-A INPUT -j G5S2S_IN"{return errors.New("S2S INPUT hook must remain first")}
 out,e=run("iptables","-w","2","-S","G5S2S_IN");if e!=nil{return e}
 lines=rulesOf(out,"G5S2S_IN")
 if len(lines)<3||lines[0]!="-A G5S2S_IN ! -i tailscale0 -j RETURN"||lines[1]!="-A G5S2S_IN -m conntrack --ctstate INVALID -j DROP"||lines[len(lines)-1]!="-A G5S2S_IN -j DROP"{return errors.New("unexpected S2S INPUT policy")}
 return nil
}
func remoteJump()[]string{return []string{"-i","tailscale0","-p","tcp","--dport",remotePort,"-j",remoteChain}}
func remoteRules(p remoteConfig)[]string{
 result:=[]string{}
 for _,ip:=range p.Allowed{result=append(result,"-A "+remoteChain+" -s "+ip+"/32 -d "+p.LocalIP+"/32 -j ACCEPT")}
 return append(result,"-A "+remoteChain+" -j DROP")
}
// Only a dedicated input chain and its port-specific jump are managed.
// Source and admin authorization are also verified in the HTTP handler.
func(m *manager)remoteFirewall(p remoteConfig)error{
 m.management.Lock();defer m.management.Unlock()
 return m.remoteFirewallLocked(p)
}
// Caller must hold management. S2S commands and the periodic reconciler
// serialize on the same lock, so the hook can be restored before replying.
func(m *manager)remoteFirewallLocked(p remoteConfig)error{
 if !p.valid(){return errors.New("invalid allowlist")}
 if e:=checkRemoteHook(m.run);e!=nil{return e}
 out,e:=m.run("iptables","-w","2","-S",remoteChain)
 if e!=nil{if e=m.cmd("iptables","-w","2","-N",remoteChain);e!=nil{return e};out=""}
 if !reflect.DeepEqual(rulesOf(out,remoteChain),remoteRules(p)){
  if e=m.cmd("iptables","-w","2","-F",remoteChain);e!=nil{return e}
  if e=m.cmd("iptables","-w","2","-A",remoteChain,"-j","DROP");e!=nil{return e}
  for i,ip:=range p.Allowed{
   if e=m.cmd("iptables","-w","2","-I",remoteChain,fmt.Sprint(i+1),"-s",ip+"/32","-d",p.LocalIP+"/32","-j","ACCEPT");e!=nil{return e}
  }
 }
 out,e=m.run("iptables","-w","2","-S",remoteChain)
 if e!=nil||!reflect.DeepEqual(rulesOf(out,remoteChain),remoteRules(p)){return errors.New("allowlist verification failed")}
 jump:=remoteJump()
 out,e=m.run("iptables","-w","2","-S","G5S2S_IN");if e!=nil{return e}
 lines:=rulesOf(out,"G5S2S_IN")
 count:=0;good:=false;safe:=true
 for i,line:=range lines{
  if strings.HasSuffix(line," -j "+remoteChain){
   count++;if i>=2&&safe&&m.cmd("iptables",append([]string{"-w","2","-C","G5S2S_IN"},jump...)...)==nil{good=true}
  }else if i>=2&&!(strings.Contains(line,"--dport 9444")&&strings.Contains(line," -j ACCEPT")){safe=false}
 }
 if good&&count==1{return nil}
 if count>8{return errors.New("unexpected remote hooks")}
 for i:=0;i<count;i++{if e=m.cmd("iptables",append([]string{"-w","2","-D","G5S2S_IN"},jump...)...);e!=nil{return e}}
 if e=m.cmd("iptables",append([]string{"-w","2","-I","G5S2S_IN","3"},jump...)...);e!=nil{return e}
 out,e=m.run("iptables","-w","2","-S","G5S2S_IN");lines=rulesOf(out,"G5S2S_IN")
 if e!=nil||len(lines)<4||!strings.HasSuffix(lines[2]," -j "+remoteChain){return errors.New("remote hook verification failed")}
 return nil
}
// Restore the current, explicitly authorized Master port immediately after
// a management script may have rebuilt its INPUT chain, even on script error.
// Never activate a disabled configuration or mark an absent listener ready.
func(m *manager)restoreRemoteLocked(){
 rt:=m.remote
 if rt==nil{return}
 p,e:=readRemoteConfig()
 if e!=nil||!reflect.DeepEqual(p,rt.cfg){rt.ready.Store(false);return}
 if e=m.remoteFirewallLocked(p);e!=nil{
  rt.ready.Store(false)
  log.Printf("Remote Master rule restore after management failed: %v",e)
 }
}
func remoteCommand(args []string)error{
 switch args[0]{
 case "remote-admin-config":
  if len(args)<2||len(args)>17{return errors.New("usage: remote-admin-config PHONE_TAILSCALE_IPV4 [OTHER_ALLOWED_IPV4...]")}
  p:=remoteConfig{LocalIP:localTS(),Allowed:append([]string(nil),args[1:]...)};sort.Strings(p.Allowed)
  if !p.valid(){return errors.New("expected distinct Tailscale client IPv4 addresses and local Tailscale IP")}
  if e:=checkRemoteHook(runCommand);e!=nil{return e}
  b,e:=json.Marshal(p);if e!=nil{return e}
  if e=atomic(remoteFile,b);e!=nil{return e}
  fmt.Printf("configured=true\nendpoint=%s:%s\nallowed=%s\nRestart manager to apply. No WAN or S2S changes.\n",p.LocalIP,remotePort,strings.Join(p.Allowed,","))
  return nil
 case "remote-admin-status":
  if len(args)!=1{return errors.New("usage: remote-admin-status")}
  p,e:=readRemoteConfig();if os.IsNotExist(e){fmt.Println("configured=false");return nil};if e!=nil{return e}
  fmt.Printf("configured=true\nendpoint=%s:%s\nallowed=%s\n",p.LocalIP,remotePort,strings.Join(p.Allowed,","))
  out,e:=runCommand("iptables","-w","2","-S",remoteChain)
  if e==nil&&reflect.DeepEqual(rulesOf(out,remoteChain),remoteRules(p))&&checkRemoteHook(runCommand)==nil{fmt.Println("allowlist_rules=verified")}else{fmt.Println("allowlist_rules=not_ready")}
  return nil
 case "remote-admin-disable":
  if len(args)!=1{return errors.New("usage: remote-admin-disable")}
  if e:=os.Remove(remoteFile);e!=nil&&!os.IsNotExist(e){return e}
  jump:=remoteJump()
  for i:=0;i<8;i++{
   if _,e:=runCommand("iptables",append([]string{"-w","2","-C","G5S2S_IN"},jump...)...);e!=nil{break}
   if _,e:=runCommand("iptables",append([]string{"-w","2","-D","G5S2S_IN"},jump...)...);e!=nil{break}
  }
  _,_=runCommand("iptables","-w","2","-F",remoteChain);_,_=runCommand("iptables","-w","2","-X",remoteChain)
  fmt.Println("Disabled. Restart manager and confirm port 9445 is absent.");return nil
 default:return errors.New("unknown remote admin command")
 }
}
func(m *manager)remoteStatus()string{
 p,e:=readRemoteConfig();if os.IsNotExist(e){return "disabled"};if e!=nil{return "error"}
 if m.remote!=nil&&reflect.DeepEqual(p,m.remote.cfg)&&m.remote.ready.Load(){return "ready"}
 return "configured"
}
func(m *manager)handleRemote(p remoteConfig,w http.ResponseWriter,r *http.Request){
 w.Header().Set("X-Content-Type-Options","nosniff")
 host,_,e:=net.SplitHostPort(r.RemoteAddr)
 if e!=nil||!p.allows(host)||r.Header.Get("Origin")!=""||r.Header.Get("X-Home-Protect")!="1"{problem(w,403,"authorized Tailscale client required");return}
 if !((r.URL.Path=="/v1/admin/fleet"&&r.Method=="GET")||((r.URL.Path=="/v1/admin/manage"||r.URL.Path=="/v1/admin/dns/read"||r.URL.Path=="/v1/admin/dns/write")&&r.Method=="POST")){problem(w,404,"remote Master endpoint not found");return}
 m.adminHandler(w,r,bearer(r))
}
func(m *manager)serveRemote(){
 rt:=m.remote;p:=rt.cfg
 for {
  current,e:=readRemoteConfig();if e!=nil||!reflect.DeepEqual(current,p){return}
  if localTS()!=p.LocalIP{time.Sleep(10*time.Second);continue}
  lc:=net.ListenConfig{Control:func(network,address string,raw syscall.RawConn)error{var se error;e:=raw.Control(func(fd uintptr){se=syscall.SetsockoptString(int(fd),syscall.SOL_SOCKET,syscall.SO_BINDTODEVICE,"tailscale0")});if e!=nil{return e};return se}}
  ln,e:=lc.Listen(context.Background(),"tcp4",net.JoinHostPort(p.LocalIP,remotePort));if e!=nil{time.Sleep(10*time.Second);continue}
  if e=m.remoteFirewall(p);e!=nil{ln.Close();log.Printf("Remote admin firewall not ready: %v",e);time.Sleep(10*time.Second);continue}
  srv:=&http.Server{Handler:http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
   current,e:=readRemoteConfig()
   if e!=nil||!reflect.DeepEqual(current,p)||!rt.ready.Load(){problem(w,503,"remote Master not ready");return}
   m.handleRemote(p,w,r)
  }),ReadHeaderTimeout:4*time.Second,ReadTimeout:10*time.Second,WriteTimeout:150*time.Second,IdleTimeout:15*time.Second,MaxHeaderBytes:8192,TLSConfig:&tls.Config{MinVersion:tls.VersionTLS12}}
  rt.ready.Store(true)
  done:=make(chan error,1);go func(){done<-srv.ServeTLS(ln,base+"/cert.pem",base+"/key.pem")}()
  log.Printf("Master HTTPS ready on Tailscale TCP %s, restricted allowlist",remotePort)
  ticker:=time.NewTicker(10*time.Second);stopped:=false
  for !stopped{select{
   case <-done:stopped=true
   case <-ticker.C:
    current,e=readRemoteConfig()
    if e!=nil||!reflect.DeepEqual(current,p)||localTS()!=p.LocalIP{stopped=true;break}
    rt.ready.Store(m.remoteFirewall(p)==nil)
  }}
  rt.ready.Store(false);ticker.Stop();_=srv.Close();_=ln.Close();time.Sleep(2*time.Second)
 }
}
