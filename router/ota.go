package main

import (
 "context"
 "crypto"
 "crypto/rsa"
 "crypto/sha256"
 "crypto/x509"
 _ "embed"
 "encoding/hex"
 "encoding/json"
 "encoding/pem"
 "errors"
 "fmt"
 "io"
 "net/http"
 "os"
 "os/exec"
 "regexp"
 "strconv"
 "strings"
 "syscall"
 "time"
)

//go:embed ota-key.pem
var otaKey []byte

const (
 otaURL = "https://github.com/BlueDragon4251/G5TC-Management/releases/download/ota-"
 otaBin = base+"/g5tc-home-manager"
 otaService = "/etc/init.d/g5tc-home-manager"
 otaRescue = base+"/ota-rescue"
 otaState = base+"/ota-state.json"
 otaReady = base+"/.ota-ready"
)

type offer struct {
 Product, Channel, Version, Notes, SHA256 string
 Schema, Size int
}
type updateState struct { Phase, Target, Detail string }
var releasePattern=regexp.MustCompile(`^(0|[1-9][0-9]{0,4})\.(0|[1-9][0-9]{0,4})\.(0|[1-9][0-9]{0,4})$`)

func channelOK(s string)bool{return s=="stable"||s=="beta"||s=="development"}
func newer(a,b string)bool{
 if !releasePattern.MatchString(a)||!releasePattern.MatchString(b){return false}
 for i,s:=range strings.Split(a,"."){
  x,_:=strconv.Atoi(s);y,_:=strconv.Atoi(strings.Split(b,".")[i])
  if x!=y{return x>y}
 }
 return false
}
func signedOffer(b,key []byte,ch string)(*offer,error){
 bad:=errors.New("Signatur oder Updateformat ungültig")
 var envelope struct {Payload,Signature []byte}
 if !channelOK(ch)||len(b)>8192||json.Unmarshal(b,&envelope)!=nil||len(envelope.Payload)>4096{return nil,bad}
 block,_:=pem.Decode(key);if block==nil{return nil,bad}
 k,e:=x509.ParsePKIXPublicKey(block.Bytes);pub,ok:=k.(*rsa.PublicKey)
 if e!=nil||!ok||pub.N.BitLen()<2048{return nil,bad}
 sum:=sha256.Sum256(append([]byte("G5TC-HOME-OTA-V1\n"),envelope.Payload...))
 if rsa.VerifyPKCS1v15(pub,crypto.SHA256,sum[:],envelope.Signature)!=nil{return nil,bad}
 var f offer
 if json.Unmarshal(envelope.Payload,&f)!=nil||f.Product!="g5tc-linux-arm64"||f.Schema!=2||f.Channel!=ch||
 !releasePattern.MatchString(f.Version)||!validToken(f.SHA256)||f.Size<1||f.Size>16<<20||len(f.Notes)>2000{return nil,bad}
 return &f,nil
}
func releaseFile(ch,name string,timeout time.Duration)(io.ReadCloser,error){
 if !channelOK(ch){return nil,errors.New("Unbekannter Kanal")}
 client:=http.Client{Timeout:timeout,CheckRedirect:func(r *http.Request,via []*http.Request)error{
  u:=r.URL
  if len(via)<5&&u.Scheme=="https"&&u.User==nil&&(u.Host=="github.com"||u.Host=="release-assets.githubusercontent.com"||u.Host=="objects.githubusercontent.com"){return nil}
  return errors.New("untrusted redirect")
 }}
 resp,e:=client.Get(otaURL+ch+"/"+name)
 if e!=nil{return nil,errors.New("Download fehlgeschlagen. Internet, Uhr und CA-Zertifikate prüfen")}
 if resp.StatusCode!=200{resp.Body.Close();return nil,fmt.Errorf("Kein Download im Kanal %s (HTTP %d)",ch,resp.StatusCode)}
 return resp.Body,nil
}
func catalog(ch string)(*offer,error){
 r,e:=releaseFile(ch,"catalog.json",18*time.Second);if e!=nil{return nil,e};defer r.Close()
 b,e:=io.ReadAll(io.LimitReader(r,8193));if e!=nil{return nil,errors.New("Katalog unvollständig")}
 return signedOffer(b,otaKey,ch)
}
func loadUpdate()(s updateState){
 if b,e:=os.ReadFile(otaState);e==nil{_=json.Unmarshal(b,&s)}
 return
}
func reportUpdate(phase,target,detail string)error{
 b,_:=json.Marshal(updateState{phase,target,detail})
 return atomic(otaState,b)
}
func takeUpdateLock()(*os.File,error){
 f,e:=os.OpenFile(base+"/ota.lock",os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW,0600)
 if e!=nil{return nil,e}
 if e=syscall.Flock(int(f.Fd()),syscall.LOCK_EX|syscall.LOCK_NB);e!=nil{f.Close();return nil,e}
 return f,nil
}
func availableSpace()bool{
 var st syscall.Statfs_t
 return syscall.Statfs(base,&st)==nil&&st.Bavail*uint64(st.Bsize)>=64<<20
}
func startUpdate(q opsRequest)error{
 if !channelOK(q.Channel)||!newer(q.Version,version)||!validToken(q.SHA256){return errors.New("Nur bestätigte neuere Versionen möglich")}
 f,e:=takeUpdateLock();if e!=nil{return errors.New("Update gesperrt")};defer f.Close()
 if _,e=os.Lstat(otaRescue);!os.IsNotExist(e){return errors.New("Wiederherstellung ausstehend")}
 script,_:=readTrim(otaService)
 if !strings.Contains(script,"/ota-rescue ota-recover")||!availableSpace(){return errors.New("Startschutz fehlt oder weniger als 64 MiB frei")}
 if e=reportUpdate("download",q.Version,"Signatur und Download prüfen");e!=nil{return e}
 cmd:=exec.Command("/proc/self/exe","ota-worker",q.Channel,q.Version,q.SHA256)
 cmd.ExtraFiles=[]*os.File{f}
 cmd.SysProcAttr=&syscall.SysProcAttr{Setsid:true}
 if e=cmd.Start();e!=nil{_=reportUpdate("failed",q.Version,"Start fehlgeschlagen");return e}
 go func(){_=cmd.Wait()}()
 return nil
}
func stageUpdate(r io.Reader,w io.Writer,o *offer)error{
 h:=sha256.New()
 n,e:=io.Copy(io.MultiWriter(w,h),io.LimitReader(r,int64(o.Size+1)))
 if e!=nil||n!=int64(o.Size)||hex.EncodeToString(h.Sum(nil))!=o.SHA256{return errors.New("Größe oder SHA256 fehlerhaft")}
 return nil
}
func syncBase()error{
 d,e:=os.Open(base);if e!=nil{return e};defer d.Close();return d.Sync()
}
func restartManager()error{
 ctx,cancel:=context.WithTimeout(context.Background(),25*time.Second);defer cancel()
 return exec.CommandContext(ctx,otaService,"restart").Run()
}
// The rescue link is the write-ahead record. A cold boot cannot inherit fd 3.
func restorePrevious()error{
 if e:=os.Rename(otaRescue,otaBin);e!=nil{return e}
 // rename is a no-op if power failed before the binary swap.
 if e:=os.Remove(otaRescue);e!=nil&&!os.IsNotExist(e){return e}
 return syncBase()
}
func recoverUpdate()error{
 f,e:=takeUpdateLock()
 if errors.Is(e,syscall.EWOULDBLOCK){return nil}
 if e!=nil{return e};defer f.Close()
 if e=restorePrevious();e!=nil{return e}
 _=reportUpdate("rollback",loadUpdate().Target,"Unterbrochenes Update beim Start zurückgenommen")
 return nil
}
func swapUpdate(candidate,target string)error{
 if e:=os.Link(otaBin,otaRescue);e!=nil{return e}
 if e:=syncBase();e!=nil{_=os.Remove(otaRescue);return e}
 if e:=os.Rename(candidate,otaBin);e!=nil{_=os.Remove(otaRescue);return e}
 if e:=syncBase();e!=nil{return e}
 return reportUpdate("testing",target,"Neustart und Funktionstest")
}
func applyUpdate(ch,v,hash string)error{
 if !newer(v,version)||!availableSpace(){return errors.New("Vorprüfung fehlgeschlagen")}
 o,e:=catalog(ch);if e!=nil{return e}
 if o.Version!=v||o.SHA256!=hash{return errors.New("Angebot geändert. Erneut prüfen")}
 r,e:=releaseFile(ch,"g5tc-home-manager-"+v,3*time.Minute);if e!=nil{return e};defer r.Close()
 path:=base+"/.ota-new"
 _=os.Remove(path)
 f,e:=os.OpenFile(path,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0700);if e!=nil{return e}
 defer os.Remove(path)
 if e=stageUpdate(r,f,o);e==nil{e=f.Sync()};ce:=f.Close()
 if e!=nil{return e};if ce!=nil{return ce}
 if s,e:=runCommand(path,"version");e!=nil||strings.TrimSpace(s)!=v{return errors.New("Programmtest fehlgeschlagen")}
 if !availableSpace(){return errors.New("Speicherreserve unterschritten")}
 // Keep one last known-good binary and a read-only point-in-time registry copy.
 b,e:=os.ReadFile(base+"/roaming-v2.json");if e!=nil{return e}
 if e=atomic(base+"/ota-registry.bak",b);e!=nil{return e}
 _=os.Remove(base+"/.ota-old")
 if e=os.Link(otaBin,base+"/.ota-old");e!=nil{return e}
 if e=os.Rename(base+"/.ota-old",base+"/ota-previous");e!=nil{return e}
 _=os.Remove(otaReady)
 if e=swapUpdate(path,v);e!=nil{return e}
 if restartManager()!=nil{return errors.New("Dienststart fehlgeschlagen")}
 for i:=0;i<30;i++{
  time.Sleep(3*time.Second)
  if s,_:=readTrim(otaReady);s==v{
   if e=os.Remove(otaRescue);e!=nil{return e}
   _=syncBase()
   return reportUpdate("success",v,"Lokale Prüfungen bestanden")
  }
 }
 return errors.New("Start, DNS oder Listener nach 90 Sekunden nicht bereit")
}
func updateWorker(ch,v,hash string){
 // Keep inherited flock across daemon restarts. Never pass it on to procd.
 syscall.CloseOnExec(3)
 lock:=os.NewFile(3,"ota.lock")
 if lock==nil{return};defer lock.Close()
 a,e:=lock.Stat();b,err:=os.Stat(base+"/ota.lock")
 if e!=nil||err!=nil||!os.SameFile(a,b)||syscall.Flock(3,syscall.LOCK_EX|syscall.LOCK_NB)!=nil{return}
 time.Sleep(2*time.Second)
 if e=applyUpdate(ch,v,hash);e!=nil{
  phase:="failed"
  if _,err=os.Stat(otaRescue);err==nil{
   if restorePrevious()==nil&&restartManager()==nil{phase="rollback"}else{phase="recovery-required"}
  }
  _=reportUpdate(phase,v,e.Error())
 }
}
func (m *manager) readyForUpdate()bool{
 m.mu.Lock();ok:=m.fresh();m.mu.Unlock()
 if !ok||m.cluster==nil||!m.cluster.writable()||(m.remote!=nil&&!m.remote.ready.Load()){return false}
 out,e:=m.run("netstat","-lntp")
 if e!=nil{return false}
 for _,addr:=range []string{m.c.Gateway.String()+":9443",m.cluster.cfg.LocalIP+":9444",m.cluster.cfg.LocalIP+":9445"}{
  if strings.HasSuffix(addr,":9445")&&m.remote==nil{continue}
  found:=false
  for _,line:=range strings.Split(out,"\n"){
   if strings.Contains(line,addr+" ")&&strings.Contains(line,"LISTEN")&&strings.Contains(line,fmt.Sprintf("%d/g5tc-home",os.Getpid())){found=true;break}
  }
  if !found{return false}
 }
 return true
}
func (m *manager) confirmUpdate(){
 if _,e:=os.Stat(otaRescue);e!=nil{return}
 good:=0
 for i:=0;i<25;i++{
  time.Sleep(3*time.Second)
  if m.readyForUpdate(){good++}else{good=0}
  if good>=3{_=atomic(otaReady,[]byte(version));return}
 }
}
