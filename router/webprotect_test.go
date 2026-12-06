package main
import(
 "bytes"
 "crypto/tls"
 "io"
 "image/png"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
)
// Simulate the origin-form request actually received by a TLS HTTP server.
// httptest's absolute target leaves URL.IsAbs set, unlike browser traffic.
func webTestRequest(c webConfig,method,path string,body io.Reader)*http.Request{
 r:=httptest.NewRequest(method,path,body)
 r.Host=strings.TrimPrefix(webURL(c),"https://")
 r.TLS=&tls.ConnectionState{}
 return r
}
func TestWebHostname(t *testing.T){
 for _,h:=range []string{"protect.example.com","homeprotect.home.arpa"}{if !validWebHostname(h){t.Fatal(h)}}
 for _,h:=range []string{"localhost","127.0.0.1","https://protect.example.com","protect.example.com:9446","protect.example.com.","-x.example.com","protect..example.com","PROTECT.example.com"}{if validWebHostname(h){t.Fatal("accepted",h)}}
}
func TestWebSelfOnlyAndCookie(t *testing.T){
 c:=webConfig{Hostname:"protect.example.com"};calls:=0;token:=""
 h:=newWebHandler(c,func(*http.Request)bool{return true},func(*http.Request)bool{return true},func()bool{return true},http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  calls++
  if r.Header.Get("Origin")!=""||r.Header.Get("X-Home-Protect")!="1"{t.Error("wrong internal headers")}
  if !validToken(bearer(r)){t.Error("invalid token")}
  if calls==1{token=bearer(r);if r.URL.Path!="/v1/self"{t.Error(r.URL.Path)}}else if bearer(r)!=token||r.URL.Path!="/v1/self/pause"{t.Error("identity/path changed")}
  jsonOut(w,200,map[string]any{"House":"2","Registered":true,"Authorized":true})
 }))
 req:=func(method,path string)*http.Request{
  r:=webTestRequest(c,method,path,strings.NewReader("{}"))
  r.Header.Set("X-Home-Protect-Web","1")
  r.Header.Set("Sec-Fetch-Site","same-origin")
  if method=="POST"{r.Header.Set("Origin",webURL(c));r.Header.Set("Content-Type","application/json")}
  return r
 }
 w:=httptest.NewRecorder();h.ServeHTTP(w,req("GET","/api/self"))
 cookies:=w.Result().Cookies()
 if w.Code!=200||len(cookies)!=1||cookies[0].Name!=webCookie||cookies[0].Value!=token||!cookies[0].Secure||!cookies[0].HttpOnly||cookies[0].SameSite!=http.SameSiteStrictMode||cookies[0].Domain!=""||cookies[0].Path!="/"{t.Fatal(w.Code,cookies)}
 r:=req("POST","/api/self/pause");r.AddCookie(cookies[0]);r.Header.Set("Authorization","Bearer injected");r.Header.Set("X-Home-Protect","wrong")
 w=httptest.NewRecorder();h.ServeHTTP(w,r);if w.Code!=200||calls!=2{t.Fatal(w.Code,calls)}
 for _,x:=range []struct{path,origin,site,header string;code int}{
  {"/api/self/pause","https://evil.example","same-origin","1",403},
  {"/api/self/pause",webURL(c),"same-site","1",403},
  {"/api/self/pause","","same-origin","1",403},
  {"/api/self/pause",webURL(c),"same-origin","",403},
  {"/api/admin",webURL(c),"same-origin","1",404},
  {"/api/self/visit",webURL(c),"same-origin","1",404},
  {"/api/self/pause?mac=x",webURL(c),"same-origin","1",404},
 }{
  r=req("POST",x.path);r.AddCookie(cookies[0]);r.Header.Set("Origin",x.origin);r.Header.Set("Sec-Fetch-Site",x.site);r.Header.Set("X-Home-Protect-Web",x.header)
  w=httptest.NewRecorder();h.ServeHTTP(w,r);if w.Code!=x.code{t.Fatal(x,w.Code)}
 }
 w=httptest.NewRecorder();h.ServeHTTP(w,req("POST","/api/self/pause"));if w.Code!=401||calls!=2{t.Fatal(w.Code,calls)}
}
func TestWebLANAndDHCPRequired(t *testing.T){
 c:=webConfig{Hostname:"protect.example.com"}
 for _,x:=range []struct{local,verified,enabled bool;code int}{
  {false,true,true,403},{true,false,true,403},{true,true,false,503},
 }{
  h:=newWebHandler(c,func(*http.Request)bool{return x.local},func(*http.Request)bool{return x.verified},func()bool{return x.enabled},http.HandlerFunc(func(http.ResponseWriter,*http.Request){t.Fatal("unauthorized request reached native handler")}))
  r:=webTestRequest(c,"GET","/api/self",nil);r.Header.Set("X-Home-Protect-Web","1")
  w:=httptest.NewRecorder();h.ServeHTTP(w,r)
  if w.Code!=x.code||len(w.Result().Cookies())!=0{t.Fatal(x,w.Code)}
 }
}
func TestWebAssetsAndHostIsolation(t *testing.T){
 c:=webConfig{Hostname:"protect.example.com"}
 h:=newWebHandler(c,func(*http.Request)bool{return true},func(*http.Request)bool{return true},func()bool{return true},http.HandlerFunc(func(http.ResponseWriter,*http.Request){t.Fatal("static asset reached native handler")}))
 for _,p:=range []string{"/","/app.js","/style.css","/manifest.webmanifest","/icon-180.png","/icon-192.png","/icon-512.png"}{
  w:=httptest.NewRecorder();h.ServeHTTP(w,webTestRequest(c,"GET",p,nil))
  if w.Code!=200||w.Body.Len()==0||w.Header().Get("Content-Security-Policy")==""||w.Header().Get("Access-Control-Allow-Origin")!=""{t.Fatal(p,w.Code)}
 }
 for _,n:=range []int{180,192,512}{img,e:=png.Decode(bytes.NewReader(webIcon(n)));if e!=nil||img.Bounds().Dx()!=n||img.Bounds().Dy()!=n{t.Fatal(n,e)}}
 for _,bad:=range []string{"host","no-tls","absolute"}{
  r:=webTestRequest(c,"GET","/",nil)
  switch bad{case "host":r.Host="evil.example:9446";case "no-tls":r.TLS=nil;case "absolute":r=httptest.NewRequest("GET",webURL(c)+"/",nil)}
  w:=httptest.NewRecorder();h.ServeHTTP(w,r);if w.Code!=403{t.Fatal(bad,w.Code)}
 }
}


func TestWebStandardHTTPSOrigin(t *testing.T){
 c:=webConfig{Hostname:"protect.example.com",StandardHTTPS:true}
 if webURL(c)!="https://protect.example.com"{t.Fatal(webURL(c))}
 for _,host:=range []string{"protect.example.com","protect.example.com:443","PROTECT.EXAMPLE.COM"}{
  if !webHostAllowed(c,host){t.Fatal(host)}
 }
 for _,host:=range []string{"protect.example.com:9446","protect.example.com.evil.example","192.168.254.254","master.example.com","protect.example.com:80"}{
  if webHostAllowed(c,host){t.Fatal(host)}
 }
 calls:=0
 h:=newWebHandler(c,func(*http.Request)bool{return true},func(*http.Request)bool{return true},func()bool{return true},http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  calls++;jsonOut(w,200,map[string]bool{"OK":true})
 }))
 r:=webTestRequest(c,"GET","/api/self",nil);r.Header.Set("X-Home-Protect-Web","1")
 w:=httptest.NewRecorder();h.ServeHTTP(w,r)
 cookies:=w.Result().Cookies()
 if w.Code!=200||len(cookies)!=1{t.Fatal(w.Code)}
 for _,x:=range []struct{origin,host string;code int}{
  {webURL(c),c.Hostname,200},
  {webURL(c),c.Hostname+":443",200},
  {webURL(c)+":9446",c.Hostname,403},
  {"https://master.example.com",c.Hostname,403},
  {webURL(c),c.Hostname+":9446",403},
 }{
  r:=webTestRequest(c,"POST","/api/self/pause",strings.NewReader("{\"Seconds\":60}"));r.Host=x.host
  r.AddCookie(cookies[0]);r.Header.Set("X-Home-Protect-Web","1");r.Header.Set("Origin",x.origin);r.Header.Set("Content-Type","application/json")
  w:=httptest.NewRecorder();h.ServeHTTP(w,r);if w.Code!=x.code{t.Fatal(x,w.Code)}
 }
 if calls!=3{t.Fatal(calls)}
}
