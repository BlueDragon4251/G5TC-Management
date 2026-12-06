package main
import("net/http/httptest";"strings";"testing";"errors")
func TestRemoteAllowlist(t *testing.T){
 p:=remoteConfig{LocalIP:"100.64.1.1",Allowed:[]string{"100.64.1.2"}}
 if !p.valid()||!p.allows("100.64.1.2")||p.allows("100.64.1.3"){t.Fatal(p)}
 if strings.Join(remoteRules(p),"\n")!="-A G5RM_IN -s 100.64.1.2/32 -d 100.64.1.1/32 -j ACCEPT\n-A G5RM_IN -j DROP"{t.Fatal(remoteRules(p))}
 for _,a:=range [][]string{{},{"8.8.8.8"},{"100.64.1.1"},{"100.64.1.2","100.64.1.2"},{"100.64.0.0/10"}}{p.Allowed=a;if p.valid(){t.Fatal(a)}}
}
func TestRemoteRequiresEarlyHook(t *testing.T){
 for _,valid:=range []bool{true,false}{
  run:=func(n string,a ...string)(string,error){
   if a[len(a)-1]=="INPUT"{if valid{return "-A INPUT -j G5S2S_IN\n",nil};return "-A INPUT -j other\n",nil}
   if a[len(a)-1]=="G5S2S_IN"{return "-A G5S2S_IN ! -i tailscale0 -j RETURN\n-A G5S2S_IN -m conntrack --ctstate INVALID -j DROP\n-A G5S2S_IN -j DROP\n",nil}
   return "",errors.New("unexpected")
  };if (checkRemoteHook(run)==nil)!=valid{t.Fatal(valid)}
 }
}
func TestRemoteAuthorization(t *testing.T){
 p:=remoteConfig{LocalIP:"100.64.1.1",Allowed:[]string{"100.64.1.2"}}
 token:=strings.Repeat("ab",32);m:=&manager{adminHash:digest(token)}
 for _,x:=range []struct{addr,method,path,auth,header,origin string;code int}{
  {"100.64.1.3:1234","GET","/v1/admin/fleet",token,"1","",403},
  {"192.168.254.2:1234","GET","/v1/admin/fleet",token,"1","",403},
  {"100.64.1.2:1234","GET","/v1/admin/fleet",token,"","",403},
  {"100.64.1.2:1234","GET","/v1/admin/fleet",token,"1","https://example.com",403},
  {"100.64.1.2:1234","GET","/v1/admin/fleet",strings.Repeat("cd",32),"1","",401},
  {"100.64.1.2:1234","GET","/v1/self",token,"1","",404},
  {"100.64.1.2:1234","POST","/peer/v1",token,"1","",404},
  {"100.64.1.2:1234","POST","/v1/admin/manage",token,"1","",400},
 }{
  r:=httptest.NewRequest(x.method,x.path,strings.NewReader("{\"Shell\":\"anything\"}"));r.RemoteAddr=x.addr
  r.Header.Set("Authorization","Bearer "+x.auth);r.Header.Set("X-Home-Protect",x.header);r.Header.Set("Origin",x.origin);r.Header.Set("Content-Type","application/json")
  w:=httptest.NewRecorder();m.handleRemote(p,w,r);if w.Code!=x.code{t.Fatal(x,w.Code,w.Body.String())}
 }
}
