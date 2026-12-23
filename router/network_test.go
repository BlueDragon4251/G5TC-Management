package main
import (
 "encoding/json"
 "os"
 "path/filepath"
 "strings"
 "testing"
 "time"
)
func TestNetworkStats(t *testing.T){
 a,b,c:=pingStats("time=22.3 ms\ntime=24.9 ms",3)
 if a!=24||b!=3||c!=34{t.Fatal(a,b,c)}
 if p,_,l:=pingStats("",3);p!=-1||l!=100{t.Fatal(p,l)}
 r:=radioValues("x.y.nr5g_rsrp='-94'\nx.z.nr5g_snr='11'")
 if r["nr5g_rsrp"]!="-94"||r["nr5g_snr"]!="11"{t.Fatal(r)}
 points:=[]netPoint{{At:60,Cell:"a",Down:-1,Ping:-1,Loss:100},{At:61,Cell:"b",Down:1000,Ping:20,Loss:0},{At:100000,Cell:"b",Ping:30}}
 periods:=periods(points,100000)
 if periods[0].Samples!=1||periods[1].Samples!=3||periods[2].Changes!=1||periods[2].Ping!=25||periods[2].Down!=500{t.Fatal(periods)}
 flows:=flowCounters(strings.NewReader("src=192.168.254.8 dst=8.8.8.8 bytes=123 src=8.8.8.8 bytes=404\nsrc=8.8.8.8 bytes=90 bytes=40"),tc())
 if len(flows)!=1||flows["192.168.254.8"]!=(volume{404,123})||rate(8,7,1)!=-1||rate(5,1005,2)!=4{t.Fatal(flows)}
}
func TestNetworkSession(t *testing.T){
 s:=netSession{Kind:"route",IP:"192.168.254.8",MAC:"02:11:22:33:44:55",WAN:"rmnet_data0",ID:digest("id")}
 if !s.valid(tc()){t.Fatal(s)}
 for _,ip:=range []string{"192.168.254.1","192.168.254.254","192.168.8.8","8.8.8.8","192.168.254.7/24"}{
  v:=s;v.IP=ip;if v.valid(tc()){t.Fatal(ip)}
 }
 plan:=s.plan(peerConfig{PeerIP:"100.64.0.1",LocalIP:"100.64.0.2"})
 if !strings.HasPrefix(plan[len(plan)-1].add,"ip rule add pref 4945 iif br-lan from 192.168.254.8/32"){t.Fatal("route applied before verification")}
 for _,p:=range plan{
  if strings.Contains(p.add," flush")||strings.Contains(p.add," -F ")||strings.Contains(p.add,"default dev g5exit0")&&!strings.Contains(p.add,"table 19445"){t.Fatal(p)}
 }
 s.Kind="game";if s.valid(tc()){t.Fatal("zero rates")}
 s.Down=200;s.Up=50
 if !s.valid(tc()){t.Fatal("rates")}
 for _,p:=range s.plan(peerConfig{}){if strings.Contains(p.add,"replace")||strings.Contains(p.add," del "){t.Fatal(p)}}
 s.WAN="rmnet0 more";if s.valid(tc()){t.Fatal("invalid interface")}
}
func TestNetworkCopy(t *testing.T){
 dst:=filepath.Join(t.TempDir(),"copy.age")
 data:="age-encryption.org/v1\n"+strings.Repeat("x",1300)
 size:=int64(len(data))
 if fitsCopy(startKiB,startKiB,size)||!fitsCopy(startKiB+9000,startKiB,size){t.Fatal("reserve")}
 if storeCopy(strings.NewReader(data),dst,digest(data),size,time.Now())!=nil{t.Fatal("receive")}
 for _,x:=range []string{data[:500],data+"x","x"+data[1:],data[:900]+"z"+data[901:]}{
  if storeCopy(strings.NewReader(x),dst,digest(data),size,time.Now())==nil{t.Fatal("bad copy")}
  b,_:=os.ReadFile(dst);if string(b)!=data{t.Fatal("lost prior copy")}
 }
}
func TestNetworkBoundaries(t *testing.T){
 now:=time.Now()
 pc:=pcState{issued:now,action:"pc-lock",id:"a"}
 if pc.deliver(now).Action!="pc-lock"||pc.deliver(now).Action!=""{t.Fatal("repeated")}
 pc.action="pc-shutdown";if pc.deliver(now.Add(time.Minute)).Action!=""{t.Fatal("stale")}
 m:=manager{c:tc()}
 if _,e:=m.localOps(opsRequest{House:"2",Action:"network-change",Net:&netCommand{Kind:"monitor"}});e==nil{t.Fatal("no confirmation")}
 for _,x:=range []any{peerRequest{},opsRequest{},opsResult{}}{
  b,_:=json.Marshal(x);if strings.Contains(string(b),"Net")||strings.Contains(string(b),"Exit"){t.Fatal("legacy schema")}
 }
}
func TestNetworkCongestion(t *testing.T){
 points:=make([]netPoint,8)
 for i:=range points{points[i]=netPoint{At:int64(i),Cell:"17",Ping:23}}
 p:=netPoint{At:100,Cell:"17",Ping:150}
 if congestion(points,p)==""{t.Fatal("latency spike")}
 p.Cell="18"
 if congestion(points,p)!=""{t.Fatal("mixed cells")}
}
