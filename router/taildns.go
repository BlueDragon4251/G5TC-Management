package main

import (
 "context"
 "encoding/json"
 "errors"
 "fmt"
 "os"
 "os/exec"
 "sort"
 "strings"
 "time"
)
const tailDNSFile=base+"/taildns.json"
const tailDNSInput="G5TD_IN"
const tailDNSNAT="G5TD_NAT"
type tailDNSConfig struct { LocalIP string; Allowed []string }
type tailDNSView struct { Address string; Allowed []string; State string }

func (p tailDNSConfig) valid()bool{
 if !tsAddr(p.LocalIP)||p.Allowed==nil||len(p.Allowed)>16{return false}
 seen:=map[string]bool{}
 for _,ip:=range p.Allowed{if !tsAddr(ip)||ip==p.LocalIP||seen[ip]{return false};seen[ip]=true}
 return true
}
func readTailDNS(path string)(tailDNSConfig,error){
 var p tailDNSConfig
 b,e:=os.ReadFile(path);if e!=nil{return p,e}
 if len(b)>4096||strictReader(strings.NewReader(string(b)),&p)!=nil||!p.valid(){return p,errors.New("invalid Tailscale DNS configuration")}
 return p,nil
}
func tailDNSRules(p tailDNSConfig,gateway string,nat bool)[][]string{
 rules:=[][]string{}
 for _,ip:=range p.Allowed{
  for _,proto:=range []string{"udp","tcp"}{
   if nat{
    rules=append(rules,[]string{"-s",ip+"/32","-d",p.LocalIP+"/32","-p",proto,"--dport","53","-j","DNAT","--to-destination",gateway+":5354"})
   }else{
    rules=append(rules,[]string{"-s",ip+"/32","-d",gateway+"/32","-p",proto,"--dport","5354","-m","conntrack","--ctorigdst",p.LocalIP,"--ctorigdstport","53","-j","ACCEPT"})
   }
  }
 }
 if !nat{rules=append(rules,[]string{"-j","DROP"})}
 return rules
}
func tailDNSJumps(nat bool)[][]string{
 port,chain:="5354",tailDNSInput
 if nat{port,chain="53",tailDNSNAT}
 return [][]string{
  {"-i","tailscale0","-p","udp","--dport",port,"-j",chain},
  {"-i","tailscale0","-p","tcp","--dport",port,"-j",chain},
 }
}
func tailDNSPlan(table,parent,chain string,exists bool,oldJumps []string,rules,jumps [][]string,pos int)string{
 var b strings.Builder
 fmt.Fprintf(&b,"*%s\n",table)
 if !exists{fmt.Fprintf(&b,":%s - [0:0]\n",chain)}
 fmt.Fprintf(&b,"-F %s\n",chain)
 for _,line:=range oldJumps{fmt.Fprintf(&b,"-D %s\n",strings.TrimPrefix(line,"-A "))}
 for _,r:=range rules{fmt.Fprintf(&b,"-A %s %s\n",chain,strings.Join(r," "))}
 for i,j:=range jumps{fmt.Fprintf(&b,"-I %s %d %s\n",parent,pos+i,strings.Join(j," "))}
 b.WriteString("COMMIT\n")
 return b.String()
}
func applyTailDNSPlan(plan string)error{
 for _,test:=range []bool{true,false}{
  args:=[]string{"-w","5","--noflush"}
  if test{args=append(args,"--test")}
  ctx,cancel:=context.WithTimeout(context.Background(),8*time.Second)
  cmd:=exec.CommandContext(ctx,"iptables-restore",args...)
  cmd.Stdin=strings.NewReader(plan)
  e:=cmd.Run();cancel()
  if e!=nil{return errors.New("Tailscale DNS firewall transaction failed")}
 }
 return nil
}
func (m *manager) tailDNSTable(p tailDNSConfig,nat bool)error{
 table,parent,chain,pos:="filter","G5S2S_IN",tailDNSInput,3
 if nat{table,parent,chain,pos="nat","PREROUTING",tailDNSNAT,1}
 query:=func(args ...string)(string,error){return m.run("iptables",append([]string{"-w","2","-t",table},args...)...)}
 parentOut,e:=query("-S",parent);if e!=nil{return e}
 out,e:=query("-S",chain);exists:=e==nil
 lines:=rulesOf(out,chain);parents:=rulesOf(parentOut,parent)
 rules,jumps:=tailDNSRules(p,m.c.Gateway.String(),nat),tailDNSJumps(nat)
 oldJumps:=[]string{};ordered:=true
 // Match only the dedicated target, rejecting unexpected rule syntax.
 for i,l:=range parents{
  if strings.HasSuffix(l," -j "+chain){
   canonical:=false
   for _,proto:=range []string{"udp","tcp"}{
    port:="5354";if nat{port="53"}
    if l=="-A "+parent+" -i tailscale0 -p "+proto+" -m "+proto+" --dport "+port+" -j "+chain{canonical=true}
   }
   if !canonical{return errors.New("unexpected Tailscale DNS jump")}
   oldJumps=append(oldJumps,l)
   if nat&&i>=2{ordered=false}
   if !nat{
    for _,before:=range parents[:i]{if strings.Contains(before,"RELATED,ESTABLISHED")||strings.Contains(before,"ESTABLISHED,RELATED"){ordered=false}}
   }
  }
 }
 same:=exists&&ordered&&len(oldJumps)==2&&len(lines)==len(rules)
 if !nat&&(len(lines)==0||lines[len(lines)-1]!="-A "+chain+" -j DROP"){same=false}
 if same{
  for _,j:=range jumps{if _,e=query(append([]string{"-C",parent},j...)...);e!=nil{same=false;break}}
 }
 if same{
  for _,r:=range rules{if _,e=query(append([]string{"-C",chain},r...)...);e!=nil{same=false;break}}
 }
 if same{return nil}
 return applyTailDNSPlan(tailDNSPlan(table,parent,chain,exists,oldJumps,rules,jumps,pos))
}
func (m *manager) applyTailDNS(p tailDNSConfig)error{
 if !p.valid()||p.LocalIP!=localTS(){return errors.New("local Tailscale IPv4 changed")}
 if e:=checkRemoteHook(m.run);e!=nil{return e}
 // Install/replace the restrictive filter FIRST. Revoked clients are
 // blocked even when a previous DNS connection remains in conntrack.
 if e:=m.tailDNSTable(p,false);e!=nil{return e}
 return m.tailDNSTable(p,true)
}
func (m *manager) reconcileTailDNSLocked(){
 p,e:=readTailDNS(tailDNSFile)
 if os.IsNotExist(e){
  // If a former configuration was removed externally, clear any rules.
  if _,ce:=m.run("iptables","-S",tailDNSInput);ce!=nil{m.tailDNSState="disabled";return}
  p=tailDNSConfig{LocalIP:localTS(),Allowed:[]string{}}
 }else if e!=nil||p.LocalIP!=localTS(){
  p=tailDNSConfig{LocalIP:localTS(),Allowed:[]string{}}
  _=m.applyTailDNS(p);m.tailDNSState="error";return
 }
 if e=m.applyTailDNS(p);e!=nil{m.tailDNSState="error";return}
 if len(p.Allowed)==0{m.tailDNSState="disabled";return}
 if m.cmd(ad+"/dnsprobe",m.c.Gateway.String()+":5354")!=nil{m.tailDNSState="dns_unhealthy";return}
 m.tailDNSState="ready"
}
func (m *manager) tailDNSLoop(){
 for{m.management.Lock();m.reconcileTailDNSLocked();m.management.Unlock();time.Sleep(15*time.Second)}
}
func (m *manager) tailDNSStatus()*tailDNSView{
 m.management.Lock();defer m.management.Unlock()
 v:=&tailDNSView{Address:localTS(),Allowed:[]string{},State:m.tailDNSState}
 if v.State==""{v.State="pending"}
 if p,e:=readTailDNS(tailDNSFile);e==nil{v.Allowed=p.Allowed}
 return v
}
func (m *manager) manageTailDNSLocked(q manageRequest)error{
 if !tsAddr(q.IP)||q.MAC!=""||q.ID!=""||q.Name!=""||q.Seconds!=0||!q.Confirm{return errors.New("explicit confirmation and a Tailscale IPv4 required")}
 local:=localTS();if !tsAddr(local)||q.IP==local{return errors.New("invalid local or client Tailscale IPv4")}
 p,e:=readTailDNS(tailDNSFile)
 if os.IsNotExist(e){p=tailDNSConfig{LocalIP:local,Allowed:[]string{}}}else if e!=nil||p.LocalIP!=local{return errors.New("Tailscale DNS configuration needs repair")}
 old:=tailDNSConfig{LocalIP:p.LocalIP,Allowed:append([]string{},p.Allowed...)}
 switch q.Action{
 case "taildns-add":
  for _,ip:=range p.Allowed{if ip==q.IP{return nil}}
  if len(p.Allowed)>=16{return errors.New("Tailscale DNS allowlist full")}
  p.Allowed=append(p.Allowed,q.IP)
 case "taildns-remove":
  p.Allowed=[]string{}
  for _,ip:=range old.Allowed{if ip!=q.IP{p.Allowed=append(p.Allowed,ip)}}
 default:return errors.New("unknown Tailscale DNS action")
 }
 sort.Strings(p.Allowed)
 b,e:=json.Marshal(p);if e!=nil{return e}
 if e=atomic(tailDNSFile,b);e!=nil{return e}
 if e=m.applyTailDNS(p);e!=nil{
  // Fail closed rather than retain an uncertain partial allowlist.
  empty:=tailDNSConfig{LocalIP:local,Allowed:[]string{}}
  safe,_:=json.Marshal(empty);_=atomic(tailDNSFile,safe);_=m.applyTailDNS(empty)
  m.tailDNSState="error";return errors.New("firewall update failed; remote DNS disabled if cleanup succeeded; verify router")
 }
 m.reconcileTailDNSLocked()
 return nil
}
