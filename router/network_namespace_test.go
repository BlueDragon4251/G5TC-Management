package main
import (
 "os"
 "strings"
 "testing"
)

// Launched only in the CI network namespace with no external interfaces.
// Use dummy LAN, WAN and Tailscale links. No production config or endpoint.
func TestNamespacePolicies(t *testing.T){
 if os.Getenv("G5TC_NAMESPACE_TEST")!="1"{t.Skip("requires private network namespace")}
 m:=manager{c:tc(),run:runCommand}
 links,e:=m.run("ip","-o","link","show")
 if e!=nil||strings.Count(links,"\n")!=1||!strings.Contains(links," lo:"){t.Fatal("not an empty namespace")}
 must:=func(cmd string){
  f:=strings.Fields(cmd);if out,e:=m.run(f[0],f[1:]...);e!=nil{t.Fatalf("%s: %v %s",cmd,e,out)}
 }
 for _,dev:=range []string{"br-lan","rmnet_data0","tailscale0"}{
  must("ip link add dev "+dev+" type dummy")
  must("ip link set dev "+dev+" up")
 }
 must("iptables -N G5S2S_IN")
 must("iptables -A INPUT -j G5S2S_IN")
 must("iptables -A G5S2S_IN ! -i tailscale0 -j RETURN")
 must("iptables -A G5S2S_IN -m conntrack --ctstate INVALID -j DROP")
 must("iptables -A G5S2S_IN -j DROP")
 must("iptables -A FORWARD -j RETURN")
 p:=peerConfig{LocalIP:"100.64.1.1",PeerIP:"100.64.1.2"}
 for _,kind:=range []string{"game","route","server"}{
  s:=netSession{Kind:kind,WAN:"rmnet_data0",ID:digest("test"),Up:20,Down:80}
  if kind!="server"{s.MAC="02:11:22:33:44:55";s.IP="192.168.254.8"}
  steps:=s.plan(p)
  for _,step:=range steps{must(step.add)}
  if kind=="game"{for _,dev:=range []string{"rmnet_data0","br-lan"}{for _,v:=range []int{15,20}{if e:=m.changeLimit(dev,v);e!=nil{t.Fatal(e)}}}}
  for i:=len(steps)-1;i>=0;i--{if steps[i].undo!=""{must(steps[i].undo)}}
  out,_:=m.run("iptables-save")
  if strings.Contains(out,"g5exit")||strings.Contains(out,"51945")||strings.Contains(out,"CLASSIFY"){t.Fatal("rules leaked")}
  out,_=m.run("ip","rule","show")
  if strings.Contains(out,"19445"){t.Fatal("routing state leaked")}
 }
}
