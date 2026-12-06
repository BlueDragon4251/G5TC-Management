package main

// G5TC project backup. The archive is encrypted by the official age executable
// before it reaches disk. No manager daemon changes, network listener, or live
// restore command. All archive paths are relative, allowlisted regular files.
import (
 "archive/tar"
 "compress/gzip"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "io/fs"
 "os"
 "os/exec"
 "path"
 "path/filepath"
 "regexp"
 "runtime"
 "sort"
 "strings"
 "time"
)
const format="g5tc-config-backup/v1"
const manifestName="G5TC-BACKUP.json"
const maxFile=128*1024*1024
const maxTotal=512*1024*1024
const maxFiles=8192
const maxManifest=4*1024*1024

type entry struct {
 Path string
 Bytes int64
 SHA256 string
 Mode uint32
}
type manifest struct {
 Format string
 House string
 CreatedUTC string
 Files []entry
 EnabledServices []string
 Missing []string
 SkippedLinks []string
 Scope string
}
type source struct{ Name string; Info fs.FileInfo }
var exact=[]string{
 "etc/rc.local","etc/openwrt_release","etc/os-release",
 "etc/g5tc-s2s-firewall.sh","etc/g5tc-web-firewall.sh","etc/g5tc-boot-recovery.sh",
 "etc/crontabs/root","data/g5tc-backup/backup-auto.sh","data/g5tc-backup/ensure-schedule.sh","data/g5tc-backup/recipient.txt",
 "data/g5tc-credentials/agent.password","data/g5tc-credentials/root-changed","data/g5tc-credentials/root-verified","data/g5tc-credentials/agent-changed",
 "data/g5tc-deploy/house","data/g5tc-deploy/web-host","data/g5tc-deploy/web-vip","data/g5tc-deploy/remote-enabled","data/g5tc-deploy/backup-enabled",
}
var trees=[]string{"etc/config","etc/dropbear","data/g5tc-adblock","data/g5tc-s2s","data/tailscale","data/adguardhome","data/g5tc-manager"}
var essential=[]string{
 "etc/config/network","etc/config/dhcp","etc/config/firewall",
 "data/g5tc-adblock/site","data/g5tc-adblock/adblock.sh","data/g5tc-adblock/dnsprobe",
 "data/g5tc-manager/g5tc-home-manager","data/g5tc-manager/cert.pem","data/g5tc-manager/key.pem","data/g5tc-manager/admin.token",
 "etc/init.d/g5tc-home-manager",
}
var serviceNames=[]string{"g5tc-tailscale","g5tc-adguard","g5tc-adblock","g5tc-s2s","g5tc-home-manager","g5tc-web-network","g5tc-recovery"}
var hex64=regexp.MustCompile("^[0-9a-f]{64}$")
var pubPattern=regexp.MustCompile("^age1pq1[0-9a-z]+$")
func under(p,root string)bool{return p==root||strings.HasPrefix(p,root+"/")}
func excluded(p string)bool{
 b:=path.Base(p)
 lower:=strings.ToLower(b)
 if strings.HasSuffix(lower,".log")||strings.Contains(lower,".log.")||strings.HasSuffix(lower,".lock")||strings.HasSuffix(lower,".sock")||strings.HasPrefix(b,".new-")||strings.HasSuffix(lower,".new")||strings.HasSuffix(lower,".rollback"){return true}
 if strings.HasPrefix(p,"data/g5tc-manager/"){
  rel:=strings.TrimPrefix(p,"data/g5tc-manager/")
  first:=strings.Split(rel,"/")[0]
  if strings.HasPrefix(first,"backup.")||strings.HasPrefix(first,"boot-backup.")||strings.HasPrefix(first,"web-network-backup.")||strings.HasPrefix(first,".binary.")||under(rel,"acme/staging")||under(rel,"acme/lock"){return true}
 }
 if under(p,"data/adguardhome"){
  rel:=strings.TrimPrefix(p,"data/adguardhome/")
  if rel==p{return false}
  // Preserve config, executable, filter files and other non-log config.
  // Exclude the browsing history, session database, stats and caches.
  for _,part:=range strings.Split(rel,"/"){
   x:=strings.ToLower(part)
   if strings.HasPrefix(x,"querylog")||strings.HasPrefix(x,"stats")||strings.HasPrefix(x,"sessions")||x=="logs"||x=="cache"||x=="tmp"{return true}
  }
 }
 return false
}
func allowed(p string)bool{
 if excluded(p){return false}
 for _,v:=range exact{if p==v{return true}}
 for _,v:=range trees{if under(p,v){return true}}
 if path.Dir(p)=="etc/init.d"{
  for _,s:=range serviceNames{if path.Base(p)==s{return true}}
 }
 return false
}
func safeName(p string)bool{
 if p==""||len(p)>1024||path.IsAbs(p)||path.Clean(p)!=p||strings.ContainsAny(p,"\\:\x00")||!allowed(p){return false}
 for _,part:=range strings.Split(p,"/"){
  if part==""||part=="."||part==".."||strings.HasSuffix(part,".")||strings.HasSuffix(part," "){return false}
  for _,r:=range part{if r<32||r==127||strings.ContainsRune("<>\"|?*",r){return false}}
  n:=strings.ToUpper(strings.Split(part,".")[0])
  if n=="CON"||n=="PRN"||n=="AUX"||n=="NUL"||regexp.MustCompile("^(COM|LPT)[1-9]$").MatchString(n){return false}
 }
 return true
}
func collect(root string)([]source,manifest,error){
 m:=manifest{Format:format,Scope:"G5TC project and UCI configuration; not a firmware or full-disk image",Files:[]entry{},EnabledServices:[]string{},Missing:[]string{},SkippedLinks:[]string{}}
 site,e:=os.ReadFile(filepath.Join(root,"data/g5tc-adblock/site"))
 if e!=nil{return nil,m,e}
 m.House=strings.TrimSpace(string(site))
 if m.House!="1"&&m.House!="2"{return nil,m,errors.New("invalid physical house")}
 names:=append(append([]string{},exact...),trees...)
 for _,s:=range serviceNames{names=append(names,"etc/init.d/"+s)}
 var files []source
 seen:=map[string]bool{}
 var total int64
 for _,n:=range names{
  abs:=filepath.Join(root,filepath.FromSlash(n))
  if _,e:=os.Lstat(abs);os.IsNotExist(e){m.Missing=append(m.Missing,n);continue}else if e!=nil{return nil,m,e}
  e:=filepath.WalkDir(abs,func(p string,d fs.DirEntry,err error)error{
   if err!=nil{return err}
   rel,e:=filepath.Rel(root,p);if e!=nil{return e}
   rel=filepath.ToSlash(rel)
   if excluded(rel){if d.IsDir(){return filepath.SkipDir};return nil}
   if d.Type()&os.ModeSymlink!=0{m.SkippedLinks=append(m.SkippedLinks,rel);return nil}
   if d.IsDir(){return nil}
   if !d.Type().IsRegular(){return nil}
   if !safeName(rel){return fmt.Errorf("unsafe backup path: %q",rel)}
   lower:=strings.ToLower(rel)
   if seen[lower]{return errors.New("duplicate or case-colliding backup path")}
   seen[lower]=true
   st,e:=d.Info();if e!=nil{return e}
   if st.Size()>maxFile||st.Size()<0||len(files)>=maxFiles||total+st.Size()>maxTotal{return errors.New("backup exceeds safety size limit")}
   total+=st.Size()
   files=append(files,source{rel,st})
   return nil
  })
  if e!=nil{return nil,m,e}
 }
 for _,p:=range essential{if !seen[strings.ToLower(p)]{return nil,m,fmt.Errorf("required project file missing: %s",p)}}
 for _,s:=range serviceNames{
  matches,_:=filepath.Glob(filepath.Join(root,"etc/rc.d/S[0-9][0-9]"+s))
  for _,p:=range matches{if st,e:=os.Lstat(p);e==nil&&st.Mode()&os.ModeSymlink!=0{m.EnabledServices=append(m.EnabledServices,s);break}}
 }
 sort.Slice(files,func(i,j int)bool{return files[i].Name<files[j].Name})
 sort.Strings(m.Missing);sort.Strings(m.SkippedLinks);sort.Strings(m.EnabledServices)
 return files,m,nil
}
func sameFile(a,b fs.FileInfo)bool{
 return a!=nil&&b!=nil&&os.SameFile(a,b)&&a.Size()==b.Size()&&a.ModTime().Equal(b.ModTime())&&a.Mode()==b.Mode()
}
func makeArchive(root string,out io.Writer)(manifest,error){
 files,m,e:=collect(root);if e!=nil{return m,e}
 m.CreatedUTC=time.Now().UTC().Format(time.RFC3339)
 gz:=gzip.NewWriter(out);tw:=tar.NewWriter(gz)
 for _,s:=range files{
  abs:=filepath.Join(root,filepath.FromSlash(s.Name))
  f,e:=os.Open(abs);if e!=nil{return m,e}
  st,e:=f.Stat()
  if e!=nil||!sameFile(s.Info,st){f.Close();return m,errors.New("source changed before snapshot: "+s.Name)}
  h:=&tar.Header{Name:s.Name,Mode:int64(st.Mode().Perm()),Size:st.Size(),ModTime:st.ModTime(),Typeflag:tar.TypeReg,Format:tar.FormatPAX}
  if e=tw.WriteHeader(h);e!=nil{f.Close();return m,e}
  hash:=sha256.New()
  n,e:=io.CopyN(io.MultiWriter(tw,hash),f,st.Size())
  after,se:=f.Stat();ce:=f.Close()
  if e!=nil||se!=nil||ce!=nil||n!=st.Size()||!sameFile(st,after){return m,errors.New("source changed during snapshot: "+s.Name)}
  m.Files=append(m.Files,entry{s.Name,n,hex.EncodeToString(hash.Sum(nil)),uint32(st.Mode().Perm())})
 }
 // Catch changes/replacements/additions/deletions that occurred after reading.
 final,metadata,e:=collect(root)
 if e!=nil{return m,e}
 if len(final)!=len(files)||metadata.House!=m.House||strings.Join(metadata.EnabledServices,"\n")!=strings.Join(m.EnabledServices,"\n"){return m,errors.New("configuration changed during snapshot; retry")}
 for i,s:=range files{if final[i].Name!=s.Name||!sameFile(s.Info,final[i].Info){return m,errors.New("source changed during snapshot: "+s.Name)}}
 b,e:=json.MarshalIndent(m,"","  ");if e!=nil{return m,e}
 if len(b)>maxManifest{return m,errors.New("manifest too large")}
 if e=tw.WriteHeader(&tar.Header{Name:manifestName,Mode:0600,Size:int64(len(b)),Typeflag:tar.TypeReg});e!=nil{return m,e}
 if _,e=tw.Write(b);e!=nil{return m,e}
 if e=tw.Close();e!=nil{return m,e}
 return m,gz.Close()
}
func readArchive(in io.Reader,stage string)(manifest,error){
 var m manifest
 gz,e:=gzip.NewReader(in);if e!=nil{return m,e};defer gz.Close()
 tr:=tar.NewReader(gz);actual:=map[string]entry{};seen:=map[string]bool{};found:=false
 var total int64
 for{
  h,e:=tr.Next();if e==io.EOF{break};if e!=nil{return m,e}
  if found||h.Typeflag!=tar.TypeReg||h.Size<0{return m,errors.New("unexpected archive entry")}
  if h.Name==manifestName{
   if h.Size>maxManifest{return m,errors.New("manifest too large")}
   b,e:=io.ReadAll(io.LimitReader(tr,maxManifest+1));if e!=nil{return m,e}
   if e=json.Unmarshal(b,&m);e!=nil{return m,e}
   found=true;continue
  }
  if !safeName(h.Name)||h.Mode<0||h.Mode>0777||h.Size>maxFile||total+h.Size>maxTotal||len(actual)>=maxFiles{return m,errors.New("unsafe archive entry")}
  lower:=strings.ToLower(h.Name);if seen[lower]{return m,errors.New("duplicate archive entry")};seen[lower]=true
  total+=h.Size
  hash:=sha256.New()
  var dst io.Writer=hash
  var f *os.File
  if stage!=""{
   name:=filepath.Join(stage,filepath.FromSlash(h.Name))
   if e=os.MkdirAll(filepath.Dir(name),0700);e!=nil{return m,e}
   f,e=os.OpenFile(name,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600);if e!=nil{return m,e}
   dst=io.MultiWriter(hash,f)
  }
  n,e:=io.CopyN(dst,tr,h.Size)
  if f!=nil{ce:=f.Close();if e==nil{e=ce}}
  if e!=nil||n!=h.Size{return m,errors.New("incomplete archive entry")}
  actual[h.Name]=entry{h.Name,n,hex.EncodeToString(hash.Sum(nil)),uint32(h.Mode)}
 }
 // Force gzip CRC and the age authentication of the complete payload, not
 // just the tar prefix. Reject additional decompressed data after tar EOF.
 n,e:=io.Copy(io.Discard,gz);if e!=nil||n!=0{return m,errors.New("invalid archive end")}
 if !found||m.Format!=format||(m.House!="1"&&m.House!="2")||len(m.Files)!=len(actual){return m,errors.New("missing or invalid manifest")}
 if _,e=time.Parse(time.RFC3339,m.CreatedUTC);e!=nil{return m,errors.New("invalid manifest timestamp")}
 for _,v:=range m.Files{
  a,ok:=actual[v.Path];if !ok||a!=v||!hex64.MatchString(v.SHA256){return m,errors.New("archive file digest or metadata mismatch")}
  delete(actual,v.Path)
 }
 for _,p:=range essential{if !seen[strings.ToLower(p)]{return m,errors.New("archive lacks required project files")}}
 return m,nil
}
func agePath()(string,error){
 exe,e:=os.Executable();if e!=nil{return "",e}
 name:="age";if runtime.GOOS=="windows"{name+=".exe"}
 return filepath.Join(filepath.Dir(exe),name),nil
}
func publicRecipient(file string)(string,error){
 st,e:=os.Stat(file);if e!=nil{return "",e}
 if st.Size()>8192{return "",errors.New("recipient file too large")}
 b,e:=os.ReadFile(file);if e!=nil{return "",e}
 s:=strings.TrimSpace(string(b))
 if !pubPattern.MatchString(s)||len(s)>8192{return "",errors.New("only a single public age hybrid recipient is accepted; never upload the private identity")}
 return s,nil
}
func encryptArchive(root,age,recipient,output string)(manifest,error){
 var m manifest
 if _,e:=os.Lstat(output);!os.IsNotExist(e){return m,errors.New("backup output already exists or cannot be checked")}
 dir:=filepath.Dir(output)
 f,e:=os.CreateTemp(dir,".backup-encrypted-");if e!=nil{return m,e}
 name:=f.Name();defer os.Remove(name)
 if e=f.Chmod(0600);e!=nil{f.Close();return m,e}
 cmd:=exec.Command(age,"-r",recipient)
 pipe,e:=cmd.StdinPipe();if e!=nil{f.Close();return m,e}
 cmd.Stdout=f;cmd.Stderr=os.Stderr
 if e=cmd.Start();e!=nil{pipe.Close();f.Close();return m,e}
 m,e=makeArchive(root,pipe);ce:=pipe.Close();we:=cmd.Wait()
 if e==nil{e=ce};if e==nil{e=we}
 if e==nil{e=f.Sync()};ce=f.Close();if e==nil{e=ce}
 if e!=nil{return m,e}
 // Link commits without replacing an existing backup; Linux creation only.
 if e=os.Link(name,output);e!=nil{return m,e}
 return m,nil
}
func decryptArchive(age,identity,input,stage string)(manifest,error){
 var m manifest
 cmd:=exec.Command(age,"-d","-i",identity,input)
 stdout,e:=cmd.StdoutPipe();if e!=nil{return m,e}
 cmd.Stderr=os.Stderr
 if e=cmd.Start();e!=nil{return m,e}
 m,e=readArchive(stdout,stage)
 if e!=nil{_=stdout.Close();_=cmd.Process.Kill();_=cmd.Wait();return m,e}
 _,e=io.Copy(io.Discard,stdout);we:=cmd.Wait()
 if e!=nil{return m,e};if we!=nil{return m,we}
 return m,nil
}
func report(m manifest){
 var n int64;for _,f:=range m.Files{n+=f.Bytes}
 fmt.Printf("format=%s\nhouse=%s\ncreated=%s\nfiles=%d\nplaintext_bytes=%d\nenabled_services=%s\nmissing_optional=%d\nskipped_symlinks=%d\n",m.Format,m.House,m.CreatedUTC,len(m.Files),n,strings.Join(m.EnabledServices,","),len(m.Missing),len(m.SkippedLinks))
 for _,p:=range m.Missing{fmt.Println("missing_optional:",p)}
 for _,p:=range m.SkippedLinks{fmt.Println("skipped_symlink:",p)}
}
// Windows does not enforce Unix 0700 on Mkdir. Remove inherited ACLs before
// any decrypted bytes are written. Failure aborts staging.
func restrictStage(dst string)error{
 if runtime.GOOS!="windows"{return nil}
 sys:=filepath.Join(os.Getenv("SystemRoot"),"System32")
 b,e:=exec.Command(filepath.Join(sys,"whoami.exe"),"/user","/fo","csv","/nh").Output()
 if e!=nil{return errors.New("cannot identify Windows account SID")}
 sid:=regexp.MustCompile("S-1-[0-9]+(?:-[0-9]+)+").FindString(string(b))
 if sid==""{return errors.New("cannot parse Windows account SID")}
 if e=exec.Command(filepath.Join(sys,"icacls.exe"),dst,"/inheritance:r","/grant:r","*"+sid+":(OI)(CI)F").Run();e!=nil{return errors.New("cannot secure Windows stage ACL")}
 return nil
}
func run()error{
 if len(os.Args)<2{return errors.New("usage: g5tc-backup create PUBLIC_RECIPIENT_FILE OUTPUT.age | verify IDENTITY_FILE INPUT.age | stage IDENTITY_FILE INPUT.age NEW_PRIVATE_DIR")}
 age,e:=agePath();if e!=nil{return e}
 switch os.Args[1]{
 case "create":
  if len(os.Args)!=4||runtime.GOOS!="linux"||os.Geteuid()!=0{return errors.New("create requires root on Linux, a public recipient file and new output path")}
  r,e:=publicRecipient(os.Args[2]);if e!=nil{return e}
  m,e:=encryptArchive("/",age,r,os.Args[3]);if e!=nil{return e}
  report(m);fmt.Println("encrypted_backup_created=true");return nil
 case "verify":
  if len(os.Args)!=4{return errors.New("verify requires identity file and encrypted input")}
  m,e:=decryptArchive(age,os.Args[2],os.Args[3],"");if e!=nil{return e}
  report(m);fmt.Println("verified=true");return nil
 case "stage":
  if len(os.Args)!=5{return errors.New("stage requires identity file, encrypted input and a NEW private destination")}
  // Never apply files to live /etc or /data. The staging root must not exist.
  dst,e:=filepath.Abs(os.Args[4]);if e!=nil{return e}
  if e=os.Mkdir(dst,0700);e!=nil{return e}
  ok:=false;defer func(){if !ok{_=os.RemoveAll(dst)}}()
  if e=restrictStage(dst);e!=nil{return e}
  m,e:=decryptArchive(age,os.Args[2],os.Args[3],dst);if e!=nil{return e}
  b,e:=json.MarshalIndent(m,"","  ");if e!=nil{return e}
  if e=os.WriteFile(filepath.Join(dst,manifestName),b,0600);e!=nil{return e}
  ok=true;report(m);fmt.Println("staged_verified=true (NOT restored to router)");return nil
 default:return errors.New("unknown command")
 }
}
func main(){if e:=run();e!=nil{fmt.Fprintln(os.Stderr,"Backup error:",e);os.Exit(1)}}
