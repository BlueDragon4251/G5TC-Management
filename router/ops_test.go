package main

import(
 "crypto"
 "crypto/rand"
 "crypto/rsa"
 "crypto/sha256"
 "crypto/x509"
 "encoding/json"
 "encoding/pem"
 "io"
 "net/http/httptest"
 "strings"
 "testing"
)
func TestSignedOffers(t *testing.T){
 key,e:=rsa.GenerateKey(rand.Reader,2048);if e!=nil{t.Fatal(e)}
 pub,_:=x509.MarshalPKIXPublicKey(&key.PublicKey)
 pin:=pem.EncodeToMemory(&pem.Block{Type:"PUBLIC KEY",Bytes:pub})
 o:=offer{Product:"g5tc-linux-arm64",Schema:2,Channel:"stable",Version:"0.8.0",SHA256:digest("bin"),Size:3}
 sign:=func(o offer)[]byte{
  b,_:=json.Marshal(o)
  h:=sha256.Sum256(append([]byte("G5TC-HOME-OTA-V1\n"),b...))
  sig,e:=rsa.SignPKCS1v15(rand.Reader,key,crypto.SHA256,h[:]);if e!=nil{t.Fatal(e)}
  data,_:=json.Marshal(map[string][]byte{"Payload":b,"Signature":sig})
  return data
 }
 b:=sign(o)
 if _,e:=signedOffer(b,pin,"stable");e!=nil{t.Fatal(e)}
 if _,e:=signedOffer(b,otaKey,"stable");e==nil{t.Fatal("untrusted key")}
 if _,e:=signedOffer(b,pin,"beta");e==nil{t.Fatal("channel")}
 var v map[string][]byte;_=json.Unmarshal(b,&v);v["Payload"][3]^=1
 corrupt,_:=json.Marshal(v)
 if _,e:=signedOffer(corrupt,pin,"stable");e==nil{t.Fatal("altered")}
 for _,bad:=range []string{"bi","binX","bim"}{
  if stageUpdate(strings.NewReader(bad),io.Discard,&o)==nil{t.Fatal("bad binary")}
 }
 if stageUpdate(strings.NewReader("bin"),io.Discard,&o)!=nil{t.Fatal("valid binary")}
 o.Schema=3
 if _,e:=signedOffer(sign(o),pin,"stable");e==nil{t.Fatal("incompatible schema")}
}
func TestOpsBoundaries(t *testing.T){
 if !newer("0.10.0","0.9.9"){t.Fatal("not numeric")}
 for _,v:=range []string{"0.7.0","0.6.1","01.1.1","1.2.3/../../","1.2.3-beta","1.2"}{if newer(v,"0.7.0"){t.Fatal(v)}}
 m:=manager{c:config{House:"1"}}
 if _,e:=m.localOps(opsRequest{Action:"install",House:"2"});e==nil{t.Fatal("wrong house")}
 if _,e:=m.localOps(opsRequest{Action:"shell",House:"1"});e==nil{t.Fatal("unsupported")}
 w:=httptest.NewRecorder()
 m.adminHandler(w,httptest.NewRequest("POST","/v1/admin/ops",nil),"")
 if w.Code!=401{t.Fatal(w.Code)}
 if !dropping([]int{500,480,460,440,420,400})||dropping([]int{500,400,480,450,400,380}){t.Fatal("memory")}
 a:=autoRules{MaxC:85,MinMB:128}
 if !a.valid(){t.Fatal("good limits")};a.RetryBackup=true;if a.valid(){t.Fatal("unsafe retry")}
 d:=edge{};if !d.rising("event",true)||d.rising("event",true)||d.rising("event",false)||!d.rising("event",true){t.Fatal("event spam")}
}
