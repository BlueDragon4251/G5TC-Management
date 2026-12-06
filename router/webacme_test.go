package main
import(
 "crypto/ecdsa"
 "crypto/elliptic"
 "crypto/rand"
 "crypto/x509"
 "crypto/x509/pkix"
 "encoding/pem"
 "math/big"
 "strings"
 "testing"
 "time"
)
func TestWebACMECadence(t *testing.T){
 now:=time.Now()
 leaf:=&x509.Certificate{NotBefore:now.Add(-time.Hour),NotAfter:now.Add(31*24*time.Hour)}
 if renewalDue(leaf,now){t.Fatal("renewing too early")}
 leaf.NotAfter=now.Add(30*24*time.Hour)
 if !renewalDue(leaf,now){t.Fatal("missing renewal window")}
 leaf.NotBefore=now.Add(time.Hour)
 if renewalDue(leaf,now){t.Fatal("bad clock")}
 if acmeCanAttempt(webACMEConfig{LastAttempt:now.Add(-time.Hour)},now){t.Fatal("retry too soon")}
 if !acmeCanAttempt(webACMEConfig{LastAttempt:now.Add(-13*time.Hour)},now){t.Fatal("retry blocked")}
 if acmeCanAttempt(webACMEConfig{LastAttempt:now.Add(time.Hour)},now){t.Fatal("clock reversal")}
}
func TestWebACMEArgsIsolation(t *testing.T){
 c:=webACMEConfig{Hostname:"protect.example.com",Email:"a@example.com"}
 a,b:=strings.Join(legoArgs(c,true)," "),strings.Join(legoArgs(c,false)," ")
 if !strings.Contains(a,acmeStaging)||strings.Contains(a,acmeProd)||!strings.Contains(a,acmeDir+"/staging"){t.Fatal(a)}
 if !strings.Contains(b,acmeProd)||strings.Contains(b,acmeStaging)||!strings.Contains(b,acmeDir+"/production"){t.Fatal(b)}
 for _,s:=range []string{a,b}{if !strings.Contains(s,"--dns dynu")||strings.Contains(s,"--http")||strings.Contains(s,"--tls "){t.Fatal(s)}}
}
func TestWebACMEVerifyCandidate(t *testing.T){
 now:=time.Now().Truncate(time.Second)
 k,_:=ecdsa.GenerateKey(elliptic.P256(),rand.Reader)
 ca:=&x509.Certificate{SerialNumber:big.NewInt(1),Subject:pkix.Name{CommonName:"test CA"},IsCA:true,BasicConstraintsValid:true,KeyUsage:x509.KeyUsageCertSign,NotBefore:now.Add(-time.Hour),NotAfter:now.Add(365*24*time.Hour)}
 der,e:=x509.CreateCertificate(rand.Reader,ca,ca,&k.PublicKey,k);if e!=nil{t.Fatal(e)}
 root,e:=x509.ParseCertificate(der);if e!=nil{t.Fatal(e)}
 roots:=x509.NewCertPool();roots.AddCert(root)
 leafKey,_:=ecdsa.GenerateKey(elliptic.P256(),rand.Reader)
 leaf:=&x509.Certificate{SerialNumber:big.NewInt(2),DNSNames:[]string{"protect.example.com"},NotBefore:now.Add(-time.Hour),NotAfter:now.Add(90*24*time.Hour),KeyUsage:x509.KeyUsageDigitalSignature,ExtKeyUsage:[]x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
 issue:=func()[]byte{d,e:=x509.CreateCertificate(rand.Reader,leaf,root,&leafKey.PublicKey,k);if e!=nil{t.Fatal(e)};return pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE",Bytes:d})}
 keyBytes,_:=x509.MarshalPKCS8PrivateKey(leafKey)
 key:=pem.EncodeToMemory(&pem.Block{Type:"PRIVATE KEY",Bytes:keyBytes})
 c:=webConfig{Hostname:"protect.example.com"}
 cert:=issue()
 if _,e:=parseCandidate(cert,key,c,now,roots);e!=nil{t.Fatal(e)}
 if _,e:=parseCandidate(cert,key,c,now,x509.NewCertPool());e==nil{t.Fatal("untrusted chain accepted")}
 if _,e:=parseCandidate(cert,key,webConfig{Hostname:"other.example.com"},now,roots);e==nil{t.Fatal("wrong name accepted")}
 leaf.DNSNames=append(leaf.DNSNames,"master.example.com")
 if _,e:=parseCandidate(issue(),key,c,now,roots);e==nil{t.Fatal("unexpected SAN accepted")}
 leaf.DNSNames=[]string{c.Hostname};leaf.NotAfter=now.Add(7*24*time.Hour)
 if _,e:=parseCandidate(issue(),key,c,now,roots);e==nil{t.Fatal("too short validity accepted")}
}
