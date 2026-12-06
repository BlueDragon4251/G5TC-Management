package main

// Optional local ACME automation. No external listeners or admin API changes.
// The only network operations are the official lego client's DNS-01 flow.
// Its credentials, account state and logs are stored root-only on /data.
import (
 "bufio"
 "context"
 "crypto/tls"
 "crypto/x509"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "log"
 "net/mail"
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "syscall"
 "time"
)
const webLivePath=base+"/web-live.pem"
const acmeDir=base+"/acme"
const acmeCfgPath=acmeDir+"/config.json"
const acmeKeyPath=acmeDir+"/dynu.key"
const acmeLegoPath=acmeDir+"/lego"
const acmeStaging="https://acme-staging-v02.api.letsencrypt.org/directory"
const acmeProd="https://acme-v02.api.letsencrypt.org/directory"
const renewalWindow=30*24*time.Hour
const retryInterval=12*time.Hour
type webACMEConfig struct {
 Hostname string
 Email string
 Enabled bool
 StagedAt time.Time
 LastAttempt time.Time
 LastResult string
}
func privateFile(path string,limit int64)([]byte,error){
 info,e:=os.Lstat(path)
 if e!=nil{return nil,e}
 if !info.Mode().IsRegular()||info.Mode().Perm()&0077!=0||info.Size()<1||info.Size()>limit{return nil,errors.New("invalid private file: "+filepath.Base(path))}
 f,e:=os.Open(path);if e!=nil{return nil,e};defer f.Close()
 b,e:=io.ReadAll(io.LimitReader(f,limit+1))
 if e!=nil||len(b)==0||int64(len(b))>limit{return nil,errors.New("invalid private file contents")}
 return b,nil
}
func validACMEEmail(s string)bool{
 a,e:=mail.ParseAddress(s);return e==nil&&len(s)<=254&&a.Address==s&&!strings.ContainsAny(s,"\r\n\x00 ")
}
func validACMEKey(s string)bool{
 if len(s)<16||len(s)>512{return false}
 for _,r:=range s{if r<33||r>126{return false}}
 return true
}
func readACME()(webACMEConfig,error){
 var c webACMEConfig
 b,e:=privateFile(acmeCfgPath,8192);if e!=nil{return c,e}
 if e=json.Unmarshal(b,&c);e!=nil||!validWebHostname(c.Hostname)||!validACMEEmail(c.Email){return c,errors.New("invalid ACME configuration")}
 return c,nil
}
func saveACME(c webACMEConfig)error{b,e:=json.Marshal(c);if e!=nil{return e};return atomic(acmeCfgPath,b)}
func acmeLock()(func(),error){
 if e:=os.MkdirAll(acmeDir,0700);e!=nil{return nil,e}
 if e:=os.Chmod(acmeDir,0700);e!=nil{return nil,e}
 f,e:=os.OpenFile(acmeDir+"/lock",os.O_CREATE|os.O_RDWR,0600);if e!=nil{return nil,e}
 if e=syscall.Flock(int(f.Fd()),syscall.LOCK_EX|syscall.LOCK_NB);e!=nil{f.Close();return nil,errors.New("another ACME operation is running")}
 return func(){_=syscall.Flock(int(f.Fd()),syscall.LOCK_UN);_=f.Close()},nil
}
func matchingACME(c webACMEConfig)error{
 w,e:=readWebConfig()
 if e!=nil||w.Hostname!=c.Hostname{return errors.New("ACME hostname no longer matches Home Protect Web")}
 return nil
}
func currentWebLeaf(c webConfig)(*x509.Certificate,error){
 pair,e:=readWebKeyPair();if e!=nil{return nil,e}
 if len(pair.Certificate)==0{return nil,errors.New("missing current certificate")}
 leaf,e:=x509.ParseCertificate(pair.Certificate[0])
 if e!=nil||leaf.VerifyHostname(c.Hostname)!=nil{return nil,errors.New("current certificate hostname mismatch")}
 return leaf,nil
}
func renewalDue(leaf *x509.Certificate,now time.Time)bool{
 return leaf!=nil&&!now.Before(leaf.NotBefore)&&leaf.NotAfter.Sub(now)<=renewalWindow
}
func acmeCanAttempt(c webACMEConfig,now time.Time)bool{
 return c.LastAttempt.IsZero()||(!now.Before(c.LastAttempt)&&now.Sub(c.LastAttempt)>=retryInterval)
}
func legoArgs(c webACMEConfig,stage bool)[]string{
 directory:=acmeProd;store:=acmeDir+"/production"
 if stage{directory=acmeStaging;store=acmeDir+"/staging"}
 return []string{"run","--path",store,"--server",directory,"--email",c.Email,"--accept-tos","--domains",c.Hostname,"--dns","dynu","--key-type","RSA2048","--renew-days","30","--dns.resolvers","1.1.1.1:53","--dns.resolvers","8.8.8.8:53"}
}
func runLego(c webACMEConfig,stage bool)error{
 if e:=matchingACME(c);e!=nil{return e}
 key,e:=privateFile(acmeKeyPath,512);if e!=nil||!validACMEKey(strings.TrimSpace(string(key))){return errors.New("invalid or missing root-only Dynu API key")}
 info,e:=os.Lstat(acmeLegoPath)
 if e!=nil||!info.Mode().IsRegular()||info.Mode().Perm()&0077!=0||info.Mode().Perm()&0100==0{return errors.New("install the verified lego ARM64 binary first")}
 // Avoid inheriting provider credentials, proxies, or arbitrary lego config.
 ctx,cancel:=context.WithTimeout(context.Background(),12*time.Minute);defer cancel()
 cmd:=exec.CommandContext(ctx,acmeLegoPath,legoArgs(c,stage)...)
 cmd.Dir=acmeDir
 cmd.Env=[]string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin","HOME="+acmeDir,"DYNU_API_KEY_FILE="+acmeKeyPath,"DYNU_PROPAGATION_TIMEOUT=300","LEGO_LOG_LEVEL=info","LEGO_LOG_FORMAT=text"}
 // Keep the diagnostic bounded and root-only. Never echo lego output into
 // the public API or boot log. Error responses may include provider details.
 f,e:=os.OpenFile(acmeDir+"/last-lego.log",os.O_CREATE|os.O_TRUNC|os.O_WRONLY,0600)
 if e!=nil{return e};defer f.Close()
 cmd.Stdout=f;cmd.Stderr=f
 if e=cmd.Run();e!=nil{return errors.New("ACME client failed; inspect the local private last-lego.log (do not share credentials)")}
 return nil
}
func parseCandidate(certPEM,keyPEM []byte,c webConfig,now time.Time,roots *x509.CertPool)(*x509.Certificate,error){
 pair,e:=tls.X509KeyPair(certPEM,keyPEM)
 if e!=nil{return nil,errors.New("renewed certificate/key do not match")}
 leaf,e:=validateWebCertificate(c,pair,now)
 if e!=nil{return nil,e}
 if len(leaf.DNSNames)!=1||leaf.DNSNames[0]!=c.Hostname||len(leaf.IPAddresses)!=0||leaf.NotAfter.Sub(now)<14*24*time.Hour{return nil,errors.New("unexpected renewed certificate names or validity")}
 intermediates:=x509.NewCertPool()
 for _,der:=range pair.Certificate[1:]{
  cert,e:=x509.ParseCertificate(der);if e!=nil{return nil,e};intermediates.AddCert(cert)
 }
 if _,e=leaf.Verify(x509.VerifyOptions{DNSName:c.Hostname,Roots:roots,Intermediates:intermediates,CurrentTime:now,KeyUsages:[]x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}});e!=nil{
  return nil,errors.New("renewed certificate chain not publicly trusted by router; existing certificate retained")
 }
 return leaf,nil
}
func deployACME(c webACMEConfig,now time.Time)error{
 w,e:=readWebConfig();if e!=nil||w.Hostname!=c.Hostname{return errors.New("web configuration changed")}
 certPath:=filepath.Join(acmeDir,"production","certificates",c.Hostname+".crt")
 keyPath:=filepath.Join(acmeDir,"production","certificates",c.Hostname+".key")
 // Only production output can be deployed. Staging uses a separate store.
 cert,e:=os.ReadFile(certPath);if e!=nil||len(cert)>512*1024{return errors.New("production certificate missing or too large")}
 key,e:=privateFile(keyPath,64*1024);if e!=nil{return e}
 roots,e:=x509.SystemCertPool();if e!=nil||roots==nil{return errors.New("router has no usable trusted CA store")}
 leaf,e:=parseCandidate(cert,key,w,now,roots);if e!=nil{return e}
 old,e:=currentWebLeaf(w)
 if e!=nil{return e}
 if !leaf.NotAfter.After(old.NotAfter){return errors.New("production certificate is not newer; existing certificate retained")}
 // Commit the certificate and key together in one atomic rename. Original
 // web-cert.pem/web-key.pem remain as the initial rollback pair.
 if prior,e:=privateFile(webLivePath,640*1024);e==nil{
  if e=atomic(base+"/web-live.previous.pem",prior);e!=nil{return e}
 }else if !os.IsNotExist(e){return e}
 combined:=append(append(append([]byte{},cert...),'\n'),key...)
 if e=atomic(webLivePath,combined);e!=nil{return e}
 return nil
}
func checkACME()error{
 unlock,e:=acmeLock();if e!=nil{return e};defer unlock()
 c,e:=readACME();if os.IsNotExist(e){return nil};if e!=nil{return e}
 if !c.Enabled{return nil}
 if c.StagedAt.IsZero(){return errors.New("ACME staging test missing")}
 if e=matchingACME(c);e!=nil{return e}
 w,e:=readWebConfig();if e!=nil{return e}
 leaf,e:=currentWebLeaf(w);if e!=nil{return e}
 now:=time.Now()
 if now.Before(leaf.NotBefore){return errors.New("router clock is earlier than the current certificate")}
 if !renewalDue(leaf,now){return nil}
 if !acmeCanAttempt(c,now){return nil}
 c.LastAttempt=now;c.LastResult="attempt_started"
 if e=saveACME(c);e!=nil{return e}
 // A reboot or process crash cannot immediately repeat a production order.
 e=runLego(c,false)
 if e==nil{e=deployACME(c,time.Now())}
 if e!=nil{
  c.LastResult="renewal_failed_existing_cert_retained"
  _=saveACME(c);return e
 }
 c.LastResult="renewed"
 return saveACME(c)
}
func webACMELoop(){
 // This is a lightweight scheduler inside the existing managed process.
 // The boot recovery already restores the manager after a router reboot.
 time.Sleep(2*time.Minute)
 for{
  if _,e:=os.Stat(acmeCfgPath);e==nil{
   if e=checkACME();e!=nil{log.Printf("Home Protect Web ACME: %v",e)}
  }
  time.Sleep(time.Hour)
 }
}
func webACMECommand(args []string)error{
 if len(args)!=1{return errors.New("usage: web-acme-config | web-acme-test | web-acme-enable | web-acme-status | web-acme-run | web-acme-disable")}
 if args[0]=="web-acme-run"{if e:=checkACME();e!=nil{return e};fmt.Println("ACME check completed. No order unless renewal is due and enabled.");return nil}
 if args[0]=="web-acme-status"{
  c,e:=readACME();if os.IsNotExist(e){fmt.Println("configured=false");return nil};if e!=nil{return e}
  if e=matchingACME(c);e!=nil{return e}
  w,e:=readWebConfig();if e!=nil{return e}
  leaf,e:=currentWebLeaf(w);if e!=nil{return e}
  fmt.Printf("configured=true\nenabled=%t\nhostname=%s\nstaging_verified=%t\ncertificate_expires=%s\nrenew_due=%t\nlast_result=%s\n",c.Enabled,c.Hostname,!c.StagedAt.IsZero(),leaf.NotAfter.UTC().Format(time.RFC3339),renewalDue(leaf,time.Now()),c.LastResult)
  if !c.LastAttempt.IsZero(){fmt.Printf("last_attempt=%s\nnext_attempt_not_before=%s\n",c.LastAttempt.UTC().Format(time.RFC3339),c.LastAttempt.Add(retryInterval).UTC().Format(time.RFC3339))}
  return nil
 }
 unlock,e:=acmeLock();if e!=nil{return e};defer unlock()
 switch args[0]{
 case "web-acme-config":
  // Only from a local trusted terminal. Setup script handles password echo.
  w,e:=readWebConfig();if e!=nil{return e}
  s:=bufio.NewScanner(io.LimitReader(os.Stdin,2049))
  if !s.Scan(){return errors.New("missing ACME email")}
  email:=strings.TrimSpace(s.Text())
  if !s.Scan(){return errors.New("missing Dynu API key")}
  key:=strings.TrimSpace(s.Text())
  if s.Scan()||s.Err()!=nil||!validACMEEmail(email)||!validACMEKey(key){return errors.New("invalid ACME setup input")}
  c:=webACMEConfig{Hostname:w.Hostname,Email:email,LastResult:"staging_required"}
  if old,e:=readACME();e==nil{
   // Preserve the production rate-limit guard across reconfiguration.
   c.LastAttempt=old.LastAttempt
  }else if !os.IsNotExist(e){return e}
  if e=saveACME(c);e!=nil{return e}
  if e=atomic(acmeKeyPath,[]byte(key));e!=nil{return e}
  fmt.Println("Dynu credential stored locally. Automatic renewal remains disabled until staging succeeds.")
  return nil
 case "web-acme-test":
  c,e:=readACME();if e!=nil{return e}
  if c.Enabled{return errors.New("disable renewal before repeating setup tests")}
  // Test in a fresh staging certificate store so a cached certificate
  // cannot masquerade as a successful DNS-01 challenge.
  stage:=acmeDir+"/staging"
  if e=os.RemoveAll(stage);e!=nil{return e}
  c.StagedAt=time.Time{};c.LastResult="staging_started"
  if e=saveACME(c);e!=nil{return e}
  if e=runLego(c,true);e!=nil{c.LastResult="staging_failed";_=saveACME(c);return e}
  cert,e:=tls.LoadX509KeyPair(filepath.Join(stage,"certificates",c.Hostname+".crt"),filepath.Join(stage,"certificates",c.Hostname+".key"))
  if e!=nil{return errors.New("staging certificate pair missing")}
  if _,e=validateWebCertificate(webConfig{Hostname:c.Hostname},cert,time.Now());e!=nil{return e}
  c.StagedAt=time.Now();c.LastResult="staging_verified"
  if e=saveACME(c);e!=nil{return e}
  fmt.Println("Staging DNS-01 verified. Existing live HTTPS certificate unchanged.")
  return nil
 case "web-acme-enable":
  c,e:=readACME();if e!=nil{return e}
  if c.StagedAt.IsZero(){return errors.New("successful staging test required")}
  if e=matchingACME(c);e!=nil{return e}
  w,e:=readWebConfig();if e!=nil{return e}
  if _,e=currentWebLeaf(w);e!=nil{return e}
  c.Enabled=true;if e=saveACME(c);e!=nil{return e}
  fmt.Println("Automatic renewal enabled. Existing live certificate is retained until renewal is due.")
  return nil
 case "web-acme-disable":
  c,e:=readACME();if e!=nil{return e}
  c.Enabled=false;if e=saveACME(c);e!=nil{return e}
  fmt.Println("Automatic renewal disabled. Live certificate unchanged.")
  return nil
 default:return errors.New("unknown ACME command")
 }
}
