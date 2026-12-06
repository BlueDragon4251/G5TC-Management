package main

// Optional browser companion. No admin endpoints, no proxy, no cloud.
// The existing native API, DHCP/ARP validation and registry are reused,
// but the native listener never accepts browser Origin headers.
import(
 "bytes"
 "context"
 "crypto/tls"
 "crypto/x509"
 "embed"
 "encoding/json"
 "errors"
 "fmt"
 "image"
 "image/color"
 "image/png"
 "io"
 "log"
 "net"
 "net/http"
 "net/netip"
 "os"
 "strings"
 "sync"
 "syscall"
 "time"
)
const webPort="9446"
const webConfigPath=base+"/web-protect.json"
const webCertPath=base+"/web-cert.pem"
const webKeyPath=base+"/web-key.pem"
const webCookie="__Host-G5TCProtect"
//go:embed web/*
var webAssets embed.FS

type webConfig struct{ Hostname string; StandardHTTPS bool `json:",omitempty"` }
func validWebHostname(host string)bool{
 if len(host)>253||host!=strings.ToLower(host)||!strings.Contains(host,".")||net.ParseIP(host)!=nil{return false}
 for _,label:=range strings.Split(host,"."){if !labelPattern.MatchString(label){return false}}
 return true
}
func readWebConfig()(webConfig,error){
 var c webConfig
 f,e:=os.Open(webConfigPath);if e!=nil{return c,e};defer f.Close()
 st,e:=f.Stat();if e!=nil||!st.Mode().IsRegular()||st.Mode().Perm()&0077!=0||st.Size()>1024{return c,errors.New("invalid web config permissions or size")}
 if strictReader(io.LimitReader(f,1025),&c)!=nil||!validWebHostname(c.Hostname){return c,errors.New("invalid web hostname configuration")}
 return c,nil
}
func validateWebCertificate(c webConfig,cert tls.Certificate,now time.Time)(*x509.Certificate,error){
 if !validWebHostname(c.Hostname)||len(cert.Certificate)==0{return nil,errors.New("invalid web TLS configuration")}
 leaf,e:=x509.ParseCertificate(cert.Certificate[0])
 if e!=nil||leaf.VerifyHostname(c.Hostname)!=nil||now.Before(leaf.NotBefore)||!now.Before(leaf.NotAfter){return nil,errors.New("web certificate hostname or validity does not match")}
 return leaf,nil
}
func loadWebCertificate(c webConfig)(tls.Certificate,*x509.Certificate,error){
 cert,e:=readWebKeyPair()
 if e!=nil{return cert,nil,e}
 leaf,e:=validateWebCertificate(c,cert,time.Now())
 return cert,leaf,e
}
func readWebKeyPair()(tls.Certificate,error){
 var empty tls.Certificate
 if _,e:=os.Lstat(webLivePath);e==nil{
  b,e:=privateFile(webLivePath,640*1024)
  if e!=nil{return empty,e}
  return tls.X509KeyPair(b,b)
 }else if !os.IsNotExist(e){return empty,e}
 key,e:=os.Lstat(webKeyPath);if e!=nil||!key.Mode().IsRegular()||key.Mode().Perm()&0077!=0||key.Size()>64*1024{return empty,errors.New("web-key.pem must be a root-protected regular file (0600)")}
 crt,e:=os.Lstat(webCertPath);if e!=nil||!crt.Mode().IsRegular()||crt.Size()>512*1024{return empty,errors.New("web-cert.pem missing or invalid")}
 cert,e:=tls.LoadX509KeyPair(webCertPath,webKeyPath)
 if e!=nil{return empty,errors.New("web TLS certificate and key cannot be loaded")}
 return cert,nil
}
// The listener still uses the dedicated LAN socket on 9446. StandardHTTPS
// opts into an external, explicitly provisioned LAN-only 443 redirect.
// Never take over the vendor's wildcard 443 listener.
func webURL(c webConfig)string{
 if c.StandardHTTPS{return "https://"+c.Hostname}
 return "https://"+c.Hostname+":"+webPort
}
func webHostAllowed(c webConfig,host string)bool{
 host=strings.ToLower(host)
 if c.StandardHTTPS{return host==c.Hostname||host==c.Hostname+":443"}
 return host==c.Hostname+":"+webPort
}
func webCommand(args []string)error{
 switch args[0]{
 case "web-config":
  if len(args)<2||len(args)>3||(len(args)==3&&args[2]!="standard-https"){return errors.New("usage: web-config FQDN [standard-https] (install web-cert.pem and web-key.pem first)")}
  c:=webConfig{Hostname:args[1],StandardHTTPS:len(args)==3}
  if _,_,e:=loadWebCertificate(c);e!=nil{return e}
  b,e:=json.Marshal(c);if e!=nil{return e}
  if e=atomic(webConfigPath,b);e!=nil{return e}
  fmt.Println("configured=true\nurl="+webURL(c)+"/")
  if c.StandardHTTPS{
   fmt.Println("Standard HTTPS requires a separately verified LAN-only virtual IP and TCP 443 redirect to the gateway TCP 9446. No network changes made.")
  }else{
   fmt.Println("Configure the local DNS hostname to this router's LAN IP.")
  }
  fmt.Println("Restart g5tc-home-manager. Browser must trust the TLS chain.")
  return nil
 case "web-status":
  if len(args)!=1{return errors.New("usage: web-status")}
  c,e:=readWebConfig()
  if os.IsNotExist(e){fmt.Println("configured=false");return nil}
  if e!=nil{return e}
  _,leaf,e:=loadWebCertificate(c);if e!=nil{return e}
  fmt.Printf("configured=true\nurl=%s/\nstandard_https=%t\nbackend_port=%s\ncertificate_expires=%s\n",webURL(c),c.StandardHTTPS,webPort,leaf.NotAfter.UTC().Format(time.RFC3339))
  fmt.Println("Verify listener and trusted browser access separately.")
  return nil
 case "web-disable":
  if len(args)!=1{return errors.New("usage: web-disable")}
  if e:=os.Remove(webConfigPath);e!=nil&&!os.IsNotExist(e){return e}
  fmt.Println("Web requests disabled. Restart g5tc-home-manager to close the optional listener. Device registrations unchanged.")
  return nil
 default:return errors.New("unknown web command")
 }
}
func(m *manager)serveWeb(){
 c,e:=readWebConfig()
 if os.IsNotExist(e){return}
 if e!=nil{log.Printf("Home Protect Web disabled: invalid configuration");return}
 // A fresh TLS handshake reads the currently committed certificate pair.
 // A failed renewal never replaces the existing pair. If it has expired,
 // reject handshakes until a valid pair has been installed.
 if _,_,e:=loadWebCertificate(c);e!=nil{log.Printf("Home Protect Web TLS not ready: %v",e)}
 lc:=net.ListenConfig{Control:func(network,address string,raw syscall.RawConn)error{
  var se error;e:=raw.Control(func(fd uintptr){se=syscall.SetsockoptString(int(fd),syscall.SOL_SOCKET,syscall.SO_BINDTODEVICE,iface)})
  if e!=nil{return e};return se
 }}
 ln,e:=lc.Listen(context.Background(),"tcp4",net.JoinHostPort(m.c.Gateway.String(),webPort))
 if e!=nil{log.Printf("Home Protect Web listener unavailable: %v",e);return}
 defer ln.Close()
 h:=newWebHandler(c,func(r *http.Request)bool{
  host,_,e:=net.SplitHostPort(r.RemoteAddr);if e!=nil{return false}
  ip,e:=netip.ParseAddr(host);return e==nil&&validIP(m.c,ip)
 },func(r *http.Request)bool{_,e:=m.peer(r);return e==nil},
 func()bool{current,e:=readWebConfig();return e==nil&&current==c},http.HandlerFunc(m.handler))
 srv:=&http.Server{
  Handler:h,ReadHeaderTimeout:4*time.Second,ReadTimeout:10*time.Second,WriteTimeout:120*time.Second,IdleTimeout:15*time.Second,MaxHeaderBytes:8192,
  TLSConfig:&tls.Config{MinVersion:tls.VersionTLS12,GetCertificate:func(*tls.ClientHelloInfo)(*tls.Certificate,error){
   cert,_,e:=loadWebCertificate(c);if e!=nil{return nil,e};return &cert,nil
  }},
 }
 log.Printf("Home Protect Web enabled on local LAN %s",ln.Addr())
 if e=srv.ServeTLS(ln,"","");e!=nil&&!errors.Is(e,http.ErrServerClosed){log.Printf("Home Protect Web stopped: %v",e)}
}
func webNativePath(method,path string)string{
 if method==http.MethodGet&&path=="/api/self"{return "/v1/self"}
 if method!=http.MethodPost{return ""}
 switch path{
 case "/api/self/enroll","/api/self/pause","/api/self/resume","/api/self/remove":
  return "/v1"+strings.TrimPrefix(path,"/api")
 }
 return ""
}
func webHeaders(w http.ResponseWriter){
 h:=w.Header()
 h.Set("Cache-Control","no-store")
 h.Set("Content-Security-Policy","default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; manifest-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
 h.Set("X-Content-Type-Options","nosniff")
 h.Set("X-Frame-Options","DENY")
 h.Set("Referrer-Policy","no-referrer")
 h.Set("Permissions-Policy","camera=(), microphone=(), geolocation=()")
}
func newWebHandler(c webConfig,local,verified func(*http.Request)bool,enabled func()bool,self http.Handler)http.Handler{
 origin:=webURL(c)
 return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  webHeaders(w)
  if r.TLS==nil||!webHostAllowed(c,r.Host)||r.URL.IsAbs()||r.URL.RawPath!=""||!local(r){problem(w,403,"local HTTPS client required");return}
  if !enabled(){problem(w,503,"web companion disabled");return}
  if strings.HasPrefix(r.URL.Path,"/api/"){
   native:=webNativePath(r.Method,r.URL.Path)
   if native==""||r.URL.RawQuery!=""{problem(w,404,"not found");return}
   // A custom non-simple header plus exact origin check prevents
   // cross-origin requests. No CORS or OPTIONS support.
   site:=r.Header.Get("Sec-Fetch-Site")
   o:=r.Header.Get("Origin")
   if r.Header.Get("X-Home-Protect-Web")!="1"||(site!=""&&site!="same-origin")||
    (o!=""&&o!=origin)||(r.Method==http.MethodPost&&o!=origin){
    problem(w,403,"same-origin web client required");return
   }
   if !verified(r){problem(w,403,"matching local DHCP lease required");return}
   cookie,e:=r.Cookie(webCookie)
   token:=""
   if e==nil&&validToken(cookie.Value){token=cookie.Value}
   if token==""{
    if r.Method!=http.MethodGet{problem(w,401,"open the web companion and refresh first");return}
    token,e=randomToken();if e!=nil{problem(w,503,"could not create device identity");return}
    http.SetCookie(w,&http.Cookie{Name:webCookie,Value:token,Path:"/",Secure:true,HttpOnly:true,SameSite:http.SameSiteStrictMode,MaxAge:365*24*60*60})
   }
   // Only the four exact self-service actions are admitted. Discard
   // browser-supplied Authorization, forwarding and native headers.
   q:=r.Clone(r.Context())
   q.URL.Path=native;q.URL.RawPath="";q.URL.RawQuery="";q.RequestURI=native
   q.Header=make(http.Header)
   q.Header.Set("X-Home-Protect","1")
   q.Header.Set("Authorization","Bearer "+token)
   if r.Method==http.MethodPost{q.Header.Set("Content-Type",r.Header.Get("Content-Type"))}
   self.ServeHTTP(w,q)
   return
  }
  if r.Method!=http.MethodGet&&r.Method!=http.MethodHead{problem(w,405,"method");return}
  var data []byte;var mime string
  switch r.URL.Path{
  case "/":
   data,_=webAssets.ReadFile("web/index.html");mime="text/html; charset=utf-8"
  case "/app.js":
   data,_=webAssets.ReadFile("web/app.js");mime="text/javascript; charset=utf-8"
  case "/style.css":
   data,_=webAssets.ReadFile("web/style.css");mime="text/css; charset=utf-8"
  case "/manifest.webmanifest":
   data,_=webAssets.ReadFile("web/manifest.webmanifest");mime="application/manifest+json"
  case "/icon-180.png":
   data=webIcon(180);mime="image/png"
  case "/icon-192.png","/favicon.ico":
   data=webIcon(192);mime="image/png"
  case "/icon-512.png":
   data=webIcon(512);mime="image/png"
  default:problem(w,404,"not found");return
  }
  if len(data)==0{problem(w,500,"web asset unavailable");return}
  w.Header().Set("Content-Type",mime)
  if r.Method==http.MethodGet{_,_=w.Write(data)}
 })
}
var iconsOnce sync.Once
var icons map[int][]byte
func webIcon(size int)[]byte{
 iconsOnce.Do(func(){
  icons=map[int][]byte{}
  for _,n:=range []int{180,192,512}{icons[n]=makeWebIcon(n)}
 })
 return icons[size]
}
func lineDist2(x,y,x1,y1,x2,y2 float64)float64{
 dx,dy:=x2-x1,y2-y1
 t:=((x-x1)*dx+(y-y1)*dy)/(dx*dx+dy*dy)
 if t<0{t=0};if t>1{t=1}
 px,py:=x1+t*dx,y1+t*dy
 return (x-px)*(x-px)+(y-py)*(y-py)
}
func makeWebIcon(n int)[]byte{
 img:=image.NewRGBA(image.Rect(0,0,n,n))
 for y:=0;y<n;y++{for x:=0;x<n;x++{
  fx,fy:=float64(x)/float64(n),float64(y)/float64(n)
  c:=color.RGBA{5,8,22,255}
  half:=0.31;if fy>0.48{half=0.31*(0.86-fy)/0.38}
  if fy>=0.15&&fy<=0.86&&fx>=0.5-half&&fx<=0.5+half{c=color.RGBA{14,165,233,255}}
  if lineDist2(fx,fy,.34,.44,.45,.56)<.0014||lineDist2(fx,fy,.45,.56,.67,.34)<.0014{c=color.RGBA{240,249,255,255}}
  img.SetRGBA(x,y,c)
 }}
 var b bytes.Buffer
 _=png.Encode(&b,img);return b.Bytes()
}
