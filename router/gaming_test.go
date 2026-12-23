package main
import(
 "context"
 "io"
 "net/http"
 "strings"
 "testing"
 "time"
)
func TestGameProfileAndEdge(t *testing.T){
 g:=gameProfile{MAC:"02:11:22:33:44:55",Down:100,Up:20}
 for _,mins:=range []int{0,15,60,180}{g.Minutes=mins;if !g.valid(){t.Fatal(mins)}}
 for _,mins:=range []int{-1,1,16,600}{g.Minutes=mins;if g.valid(){t.Fatal(mins)}}
 g.Minutes=60;g.Up=2001;if g.valid(){t.Fatal("cap")}
 var e gameEdge
 if e.observe(g.MAC,true)||!e.observe(g.MAC,true)||e.observe(g.MAC,true){t.Fatal("initial")}
 for i:=0;i<3;i++{e.observe(g.MAC,false)}
 if e.observe(g.MAC,true)||e.observe(g.MAC,true){t.Fatal("brief gap rearmed")}
 for i:=0;i<4;i++{e.observe(g.MAC,false)}
 if e.observe(g.MAC,true)||!e.observe(g.MAC,true){t.Fatal("reconnect")}
}
func TestAdaptiveGame(t *testing.T){
 g:=gameProfile{Down:100,Up:20,Adaptive:true}
 c:=newTuner(g)
 c.update(89,0,85000,900);c.update(95,0,88000,900)
 if c.Down!=100||c.Idle!=-1{t.Fatal("missing idle reference")}
 c.update(23,0,0,0);c.update(24,0,0,0)
 c.update(80,0,70000,500);if c.Down!=100||c.Extra!=57{t.Fatal("single spike")}
 c.update(79,0,75000,500)
 if c.Down!=90||c.Up!=20{t.Fatal(c)}
 for i:=0;i<50;i++{c.update(120,0,75000,12000)}
 if c.Down!=50||c.Up!=10{t.Fatal("floor",c)}
 for i:=0;i<4;i++{c.update(-1,100,80000,18000)}
 if c.Down!=50||c.Up!=10{t.Fatal("loss",c)}
 for i:=0;i<60;i++{c.update(27,0,80000,18000)}
 if c.Down!=100||c.Up!=20{t.Fatal("ceiling",c)}
 c.Adaptive=false
 for i:=0;i<8;i++{c.update(100,0,85000,15000)}
 if c.Down!=100||c.Up!=20{t.Fatal("fixed")}
}
type mockSpeed func(r *http.Request)(*http.Response,error)
func (f mockSpeed)RoundTrip(r *http.Request)(*http.Response,error){return f(r)}
func TestLineProbe(t *testing.T){
 v:=probeSummary(200,180,40,47)
 if v.LimitDown!=153||v.LimitUp!=34||probeSummary(200,2,60,50).Error==""||sampleRate(10000000,time.Second)!=80{t.Fatal(v)}
 for _,up:=range []bool{false,true}{
  client:=&http.Client{Transport:mockSpeed(func(r *http.Request)(*http.Response,error){
   if r.URL.Host!="speed.cloudflare.com"||r.URL.Scheme!="https"||r.Header.Get("Authorization")!=""{t.Fatal("endpoint")}
   body:="1234"
   if up{b,_:=io.ReadAll(r.Body);if string(b)!="\x00\x00\x00\x00"||r.Method!="POST"{t.Fatal("upload")};body=""}
   return &http.Response{StatusCode:200,Body:io.NopCloser(strings.NewReader(body)),Header:make(http.Header)},nil
  })}
  if _,e:=probePart(context.Background(),client,up,4);e!=nil{t.Fatal(e)}
 }
}
func TestGameClassGuard(t *testing.T){
 m:=manager{run:func(name string,args ...string)(string,error){return "qdisc noqueue 0: root",nil}}
 if m.changeLimit("rmnet_data0",100)==nil||m.changeLimit("lo",100)==nil{t.Fatal("foreign queue")}
}


func TestPerDirectionCounters(t *testing.T){
 a:=map[string]volume{"w":{900,300},"ip":{100,100}}
 b:=map[string]volume{"w":{900,10300},"ip":{5100,10100}}
 d,u,source:=deviceRates(a,b,"w","ip",1)
 if d!=40||u!=80||source!="↓ IPv4 · ↑ WLAN"{t.Fatal(d,u,source)}
 d,u,_=deviceRates(a,b,"w","",1)
 if d!=0||u!=80{t.Fatal("unconfirmed lease counted")}
 d,u,_=deviceRates(nil,b,"w","ip",1)
 if d!=-1||u!=-1{t.Fatal("missing comparison")}
 if hasReachable("UNREACHABLE")||!hasReachable("dev br-lan REACHABLE\n"){t.Fatal("freshness")}
}
