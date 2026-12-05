package main
import("net/netip";"testing";"time";"strings";"net/http/httptest";"net/http")
func tc()config{return config{House:"2",Gateway:netip.MustParseAddr("192.168.254.1"),LAN:netip.MustParsePrefix("192.168.254.0/24"),V6:netip.MustParseAddr("fe80::1")}}
func TestLeases(t *testing.T){
 c:=tc();v:=parseLeases("200 02:00:00:00:00:01 192.168.254.38 x *\n90 02:00:00:00:00:02 192.168.254.39 x *\n0 02:00:00:00:00:03 192.168.8.4 x *\n200 02:00:00:00:00:04 192.168.254.1 x *",100,c)
 if len(v)!=1||v["02:00:00:00:00:01"].IP.String()!="192.168.254.38"{t.Fatal(v)}
}
func TestConflictingLease(t *testing.T){
 v:=parseLeases("0 02:00:00:00:00:01 192.168.254.38 x *\n0 02:00:00:00:00:02 192.168.254.38 x *",100,tc());if len(v)!=0{t.Fatal(v)}
}
func TestNeighbor(t *testing.T){
 ip:=netip.MustParseAddr("192.168.254.38")
 if neighborMAC("192.168.254.38 lladdr 02:00:00:00:00:01 REACHABLE",ip)!="02:00:00:00:00:01"{t.Fatal("neighbor")}
 if neighborMAC("192.168.254.38 lladdr 02:00:00:00:00:01 FAILED",ip)!=""{t.Fatal("failed neighbor")}
 if normalizeMAC("ff:ff:ff:ff:ff:ff")!=""{t.Fatal("multicast")}
}
func TestToken(t *testing.T){a:=strings.Repeat("ab",32);b:=strings.Repeat("cd",32);if !authorized(digest(a),a)||authorized(digest(a),b)||authorized(digest(a),"bad"){t.Fatal("token")}}
func TestStates(t *testing.T){
 mac:="02:00:00:00:00:01"
 m:=&manager{devices:map[string]device{mac:{}},paused:map[string]time.Time{},run:func(string,...string)(string,error){return "",nil}}
 if s,_:=m.state(mac);s!="fallback"{t.Fatal(s)}
 m.healthy=true;m.checked=time.Now()
 if s,_:=m.state(mac);s!="active"{t.Fatal(s)}
 m.paused[mac]=time.Now().Add(60*time.Second)
 if s,n:=m.state(mac);s!="paused"||n<59||n>60{t.Fatal(s,n)}
 if s,_:=m.state("unknown");s!="off"{t.Fatal(s)}
}
func TestRejectBrowserAndForeign(t *testing.T){
 m:=&manager{c:tc()}
 for _,origin:=range []string{"https://example.com",""}{
  r:=httptest.NewRequest(http.MethodGet,"/v1/self",nil);r.RemoteAddr="192.168.8.2:1234";r.Header.Set("X-Home-Protect","1");r.Header.Set("Origin",origin)
  w:=httptest.NewRecorder();m.handler(w,r);if w.Code!=403{t.Fatal(w.Code)}
 }
}
func TestStrictJSON(t *testing.T){
 r:=httptest.NewRequest(http.MethodPost,"/v1/self/enroll",strings.NewReader("{\"ip\":\"192.168.254.40\"}"));r.Header.Set("Content-Type","application/json")
 if _,e:=decode(httptest.NewRecorder(),r);e==nil{t.Fatal("arbitrary IP accepted")}
}

func TestNoRTCLeaseFormat(t *testing.T){
 c:=tc();c.LeaseFormat="duration"
 const now=1796500000
 // Synthetic addresses; reproduce the ZTE 86400-second duration format.
 v:=parseLeases("86400 02:00:00:00:00:01 192.168.254.100 x *\n3600 02:00:00:00:00:02 192.168.254.101 x *\n0 02:00:00:00:00:03 192.168.254.102 x *\n-1 02:00:00:00:00:04 192.168.254.103 x *\n1796500100 02:00:00:00:00:05 192.168.254.104 x *\n86400 02:00:00:00:00:06 192.168.8.100 x *",now,c)
 if len(v)!=3||v["02:00:00:00:00:01"].IP.String()!="192.168.254.100"{t.Fatal(v)}
}
func TestEpochLeaseFormatDoesNotAcceptDuration(t *testing.T){
 c:=tc();c.LeaseFormat="epoch"
 const now=1796500000
 v:=parseLeases("86400 02:00:00:00:00:01 192.168.254.100 x *\n1796500001 02:00:00:00:00:02 192.168.254.101 x *\n1796499999 02:00:00:00:00:03 192.168.254.102 x *",now,c)
 if len(v)!=1||v["02:00:00:00:00:02"].IP.String()!="192.168.254.101"{t.Fatal(v)}
}
func TestLeaseFormatDetection(t *testing.T){
 for _,x:=range []struct{override,output,want string}{
  {"auto","Dnsmasq version 2.90\nCompile time options: IPv6 no-RTC UBus DHCP","duration"},
  {"","Dnsmasq version 2.90\nCompile time options: IPv6 UBus DHCP","epoch"},
  {"duration","Dnsmasq vendor build","duration"},
  {"epoch","Dnsmasq no-RTC","epoch"},
 }{
  got,e:=leaseFormat(x.override,x.output);if e!=nil||got!=x.want{t.Fatal(got,e)}
 }
 if _,e:=leaseFormat("guess","");e==nil{t.Fatal("invalid mode accepted")}
}
func TestNoRTCConflictingLeases(t *testing.T){
 c:=tc();c.LeaseFormat="duration"
 v:=parseLeases("86400 02:00:00:00:00:01 192.168.254.100 x *\n86400 02:00:00:00:00:02 192.168.254.100 x *",1796500000,c)
 if len(v)!=0{t.Fatal(v)}
}
