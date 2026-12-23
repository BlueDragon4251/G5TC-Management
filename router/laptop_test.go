package main
import (
 "testing"
 "time"
 "net/http/httptest"
 "strings"
)
func TestAgentAuthority(t *testing.T){
 id:=digest("laptop");key:=digest("secret");mac:="02:03:04:05:06:07"
 pair:=laptopPair{digest(key),"100.64.10.1"}
 if !pair.permits(mac,"",key)||!pair.permits("",pair.Tail,key)||pair.permits("",pair.Tail,digest("wrong"))||
  pair.permits("","100.64.10.2",key)||pair.permits("","",key)||pair.permits(mac,pair.Tail,key){t.Fatal("wrong client scope")}
 p:=remoteConfig{LocalIP:"100.64.10.3",Allowed:[]string{"100.64.10.2"}}
 f:=addLaptopSources(p,map[string]laptopPair{id:pair})
 if p.allows(pair.Tail)||!f.allows(pair.Tail)||!f.allows(p.Allowed[0]){t.Fatal("admin allowlist modified")}
 m:=manager{adminHash:digest(key)}
 r:=httptest.NewRequest("GET","/v1/admin/fleet",nil)
 r.RemoteAddr=pair.Tail+":4421";r.Header.Set("Authorization","Bearer "+key);r.Header.Set("X-Home-Protect","1")
 w:=httptest.NewRecorder();m.handleRemote(p,w,r)
 if w.Code!=403{t.Fatal("PC allowed to administer")}
}
func TestLaptopHandover(t *testing.T){
 var s laptopState
 now:=time.Now()
 q:=laptopSample{ID:digest("pc"),Name:"Laptop",OS:"Windows-10",Link:"WLAN",Lock:true}
 if !q.valid(){t.Fatal("sample")}
 s.accept(q,"02:11:22:33:44:55","",now)
 if s.queue("laptop-shutdown",now)==nil||s.queue("laptop-shell",now)==nil||s.queue("laptop-lock",now)!=nil{t.Fatal("capability gate")}
 q.Link="LAN"
 if r:=s.accept(q,"02:11:22:33:44:66","",now);r.Action!=""{t.Fatal("delivered after adapter change")}
 if s.queue("laptop-lock",now)!=nil{t.Fatal("new lock")}
 r:=s.accept(q,"02:11:22:33:44:66","",now.Add(time.Second))
 if r.Action!="pc-lock"||!validToken(r.ID){t.Fatal(r)}
 q.Ack=r.ID;q.OK=true
 if s.accept(q,"02:11:22:33:44:66","",now.Add(2*time.Second)).Action!=""||!strings.Contains(s.view.Result,"angenommen"){t.Fatal("duplicate or ack")}
 if s.queue("laptop-lock",now.Add(time.Minute))==nil{t.Fatal("offline")}
 q.Battery=101;if q.valid(){t.Fatal("invalid battery")}
}
