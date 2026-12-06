package main

import (
 "net/netip"
 "net/http"
 "net/http/httptest"
 "encoding/json"
 "os"
 "path/filepath"
 "strings"
 "testing"
 "time"
)
func TestRoamMigrationAndRandomMAC(t *testing.T){
 hash:=digest(strings.Repeat("ab",32))
 old:=map[string]device{"02:00:00:00:00:11":{TokenHash:hash}}
 r,e:=migrateRegistry("2",old);if e!=nil{t.Fatal(e)}
 now:=time.Unix(1796500000,0)
 r,e=applyRoam(r,roamRequest{House:"1",Hash:hash,MAC:"02:00:00:00:00:12",Action:"visit"},now)
 if e!=nil||len(r)!=1||r[hash].Bindings["1"]!="02:00:00:00:00:12"{t.Fatal(r,e)}
 r,e=applyRoam(r,roamRequest{House:"1",Hash:hash,MAC:"02:00:00:00:00:12",Action:"pause",Seconds:60},now)
 if e!=nil||r[hash].PauseUntil!=now.Unix()+60{t.Fatal(r,e)}
 r,e=applyRoam(r,roamRequest{House:"2",ID:deviceID(hash),Action:"remove"},now)
 if e!=nil||len(r)!=0{t.Fatal(r,e)}
}
func TestRoamUnknownVisitNeverRegisters(t *testing.T){
 r,e:=applyRoam(registry{},roamRequest{House:"1",Hash:digest(strings.Repeat("ab",32)),MAC:"02:00:00:00:00:12",Action:"visit"},time.Now())
 if e!=nil||len(r)!=0{t.Fatal(r,e)}
}
func TestRoamNoTakeover(t *testing.T){
 h:=digest(strings.Repeat("ab",32));other:=digest(strings.Repeat("cd",32))
 r:=registry{h:{Bindings:map[string]string{"2":"02:00:00:00:00:11"}}}
 for _,action:=range []string{"enroll","visit","remove"}{
  if _,e:=applyRoam(r,roamRequest{House:"1",MAC:"02:00:00:00:00:11",Hash:other,Action:action},time.Now());e==nil{t.Fatal("takeover allowed",action)}
 }
}
func TestRoamExplicitBindingWins(t *testing.T){
 h:=digest("a");h2:=digest("b")
 r:=registry{h:{Bindings:map[string]string{"2":"02:00:00:00:00:11"}},h2:{Bindings:map[string]string{"1":"02:00:00:00:00:11"}}}
 owner,ambiguous:=bindingOwner(r,"1","02:00:00:00:00:11")
 if owner!=h2||ambiguous{t.Fatal(owner,ambiguous)}
}
func TestS2SPhysicalHouseMapping(t *testing.T){
 c:=tc()
 status:="version=1\nsite=1\nlocal=192.168.254.0/24\nremote=192.168.8.0/24\nactive=0\nblocked=192.168.254.100\nhooks=first\nremote_route=0\npersistent=1\n"
 v,e:=parseS2S(status,c);if e!=nil||!v.Installed||v.Active||len(v.Blocked)!=1||!v.Persistent{t.Fatal(v,e)}
 if _,e=parseS2S(strings.Replace(status,"site=1","site=2",1),c);e==nil{t.Fatal("accepted reversed mapping")}
 c.House="1";c.Gateway=netip.MustParseAddr("192.168.8.1");c.LAN=netip.MustParsePrefix("192.168.8.0/24")
 if _,e=parseS2S("version=1\nsite=2\nlocal=192.168.8.0/24\nremote=192.168.254.0/24\nactive=0\nremote_route=0\n",c);e!=nil{t.Fatal(e)}
}
func TestPeerConfigRejectsPublicAddress(t *testing.T){
 p:=peerConfig{LocalIP:"100.64.1.1",PeerIP:"100.64.1.2",PeerPin:strings.Repeat("ab",32),SharedKey:strings.Repeat("cd",32)}
 if !p.valid(){t.Fatal("valid rejected")}
 p.PeerIP="8.8.8.8";if p.valid(){t.Fatal("public endpoint allowed")}
}

func TestRoamProjectionKnownMACWithoutAppVisit(t *testing.T){
 hash:=digest("sample")
 mac:="02:00:00:00:00:11"
 now:=time.Now()
 r:=registry{hash:{Bindings:map[string]string{"2":mac},PauseUntil:now.Unix()+60}}
 lm:=map[string]lease{mac:{MAC:mac,IP:netip.MustParseAddr("192.168.8.100")}}
 d,p:=projectRegistry(r,"1",lm,now)
 if len(d)!=1||d[mac].TokenHash!=hash||!p[mac].After(now){t.Fatal(d,p)}
 d,_=projectRegistry(r,"1",nil,now)
 if len(d)!=0{t.Fatal("unobserved candidate projected")}
}
func TestRoamProjectionExplicitSiteMAC(t *testing.T){
 hash:=digest("sample")
 old:="02:00:00:00:00:11";newMAC:="02:00:00:00:00:12"
 r:=registry{hash:{Bindings:map[string]string{"2":old,"1":newMAC}}}
 lm:=map[string]lease{old:{MAC:old,IP:netip.MustParseAddr("192.168.8.100")}}
 d,_:=projectRegistry(r,"1",lm,time.Now())
 if len(d)!=1||d[newMAC].TokenHash!=hash{t.Fatal(d)}
 if _,ok:=d[old];ok{t.Fatal("replaced binding still present")}
}
func TestRegistryAuthorityPersistsRemoval(t *testing.T){
 h:=digest("sample")
 c:=&cluster{house:"2",records:registry{h:{Bindings:map[string]string{"2":"02:00:00:00:00:11"}}},path:filepath.Join(t.TempDir(),"registry.json")}
 r,e:=c.authority(roamRequest{House:"1",Hash:h,MAC:"02:00:00:00:00:12",Action:"visit"})
 if e!=nil||len(r[h].Bindings)!=2{t.Fatal(r,e)}
 if _,e=c.authority(roamRequest{House:"2",ID:deviceID(h),Action:"remove"});e!=nil{t.Fatal(e)}
 b,e:=os.ReadFile(c.path);if e!=nil{t.Fatal(e)}
 var disk registry
 if json.Unmarshal(b,&disk)!=nil||len(disk)!=0{t.Fatal("removed device resurrected")}
}
func TestPeerRejectsUntrustedSourceAndToken(t *testing.T){
 secret:=strings.Repeat("cd",32)
 m:=&manager{cluster:&cluster{house:"2",cfg:peerConfig{PeerIP:"100.64.1.1",SharedKey:secret},records:registry{}}}
 for _,x:=range []struct{ip,token string}{
  {"100.64.1.3:1234",secret},{"100.64.1.1:1234",strings.Repeat("ab",32)},
 }{
  r:=httptest.NewRequest(http.MethodPost,peerPath,strings.NewReader("{\"Op\":\"registry\"}"))
  r.RemoteAddr=x.ip;r.Header.Set("Authorization","Bearer "+x.token);r.Header.Set("Content-Type","application/json")
  w:=httptest.NewRecorder();m.peerHandler(w,r);if w.Code!=403{t.Fatal(w.Code)}
 }
}
func TestPeerRejectsWrongHouse(t *testing.T){
 secret:=strings.Repeat("cd",32)
 m:=&manager{cluster:&cluster{house:"2",cfg:peerConfig{PeerIP:"100.64.1.1",SharedKey:secret},records:registry{}}}
 r:=httptest.NewRequest(http.MethodPost,peerPath,strings.NewReader("{\"Op\":\"registry\",\"Change\":{\"House\":\"2\",\"Action\":\"snapshot\"}}"))
 r.RemoteAddr="100.64.1.1:1234";r.Header.Set("Authorization","Bearer "+secret);r.Header.Set("Content-Type","application/json")
 w:=httptest.NewRecorder();m.peerHandler(w,r);if w.Code!=403{t.Fatal(w.Code)}
}
