package main
import (
 "archive/tar"
 "bytes"
 "compress/gzip"
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "testing"
)
func fixture(t *testing.T)string{
 t.Helper();r:=t.TempDir()
 files:=append(append([]string{},essential...),"etc/rc.local","etc/g5tc-boot-recovery.sh","data/g5tc-manager/companion.json","data/g5tc-manager/acme/dynu.key","data/g5tc-manager/acme/production/account.json","data/g5tc-manager/acme/staging/not-live","data/g5tc-manager/backup.old/old","data/adguardhome/data/querylog.json","data/adguardhome/data/filters/1.txt","data/tailscale/state/tailscaled.state")
 for _,name:=range files{
  p:=filepath.Join(r,filepath.FromSlash(name));if e:=os.MkdirAll(filepath.Dir(p),0700);e!=nil{t.Fatal(e)}
  data:="fixture data "+name
  if name=="data/g5tc-adblock/site"{data="2\n"}
  if e:=os.WriteFile(p,[]byte(data),0600);e!=nil{t.Fatal(e)}
 }
 return r
}
func TestArchiveRoundTrip(t *testing.T){
 r:=fixture(t);var b bytes.Buffer
 m,e:=makeArchive(r,&b);if e!=nil{t.Fatal(e)}
 got,e:=readArchive(bytes.NewReader(b.Bytes()),"");if e!=nil{t.Fatal(e)}
 if got.House!="2"||len(got.Files)!=len(m.Files){t.Fatal(got)}
 names:=map[string]bool{};for _,v:=range got.Files{names[v.Path]=true}
 for _,p:=range []string{"data/g5tc-manager/acme/dynu.key","data/g5tc-manager/acme/production/account.json","data/adguardhome/data/filters/1.txt","data/tailscale/state/tailscaled.state"}{if !names[p]{t.Fatal("missing",p)}}
 for _,p:=range []string{"data/adguardhome/data/querylog.json","data/g5tc-manager/acme/staging/not-live","data/g5tc-manager/backup.old/old"}{if names[p]{t.Fatal("included",p)}}
 dir:=t.TempDir();if _,e=readArchive(bytes.NewReader(b.Bytes()),dir);e!=nil{t.Fatal(e)}
 if v,e:=os.ReadFile(filepath.Join(dir,"data/g5tc-manager/companion.json"));e!=nil||!strings.Contains(string(v),"fixture data"){t.Fatal(e)}
 damaged:=append([]byte{},b.Bytes()...);damaged[len(damaged)-5]^=1
 if _,e=readArchive(bytes.NewReader(damaged),"");e==nil{t.Fatal("bad gzip accepted")}
}
func TestRejectUnsafePaths(t *testing.T){
 for _,name:=range []string{"../etc/passwd","/etc/config/network","etc/config/../../root","etc/config/CON","etc/config/a:b","etc/config/a\\b","etc/config/a.","etc/shadow","data/adguardhome/data/querylog.json"}{
  if safeName(name){t.Fatal("allowed",name)}
  var b bytes.Buffer;g:=gzip.NewWriter(&b);w:=tar.NewWriter(g)
  _=w.WriteHeader(&tar.Header{Name:name,Mode:0600,Typeflag:tar.TypeReg,Size:1});_,_=w.Write([]byte("x"));_=w.Close();_=g.Close()
  if _,e:=readArchive(bytes.NewReader(b.Bytes()),"");e==nil{t.Fatal("accepted",name)}
 }
}
func TestAgeRoundTrip(t *testing.T){
 age:=os.Getenv("G5TC_TEST_AGE");keygen:=os.Getenv("G5TC_TEST_AGE_KEYGEN")
 if age==""||keygen==""{t.Skip("official age binaries not supplied")}
 dir:=t.TempDir();identity:=filepath.Join(dir,"identity.txt")
 if b,e:=exec.Command(keygen,"-o",identity).CombinedOutput();e!=nil{t.Fatal("keygen failed",e,len(b))}
 pub,e:=exec.Command(keygen,"-y",identity).Output();if e!=nil{t.Fatal(e)}
 pubFile:=filepath.Join(dir,"recipient.txt");if e=os.WriteFile(pubFile,pub,0600);e!=nil{t.Fatal(e)}
 r,e:=publicRecipient(pubFile);if e!=nil{t.Fatal(e)}
 out:=filepath.Join(dir,"test.age")
 made,e:=encryptArchive(fixture(t),age,r,out);if e!=nil{t.Fatal(e)}
 got,e:=decryptArchive(age,identity,out,"");if e!=nil||len(got.Files)!=len(made.Files){t.Fatal(e)}
 if _,e=encryptArchive(fixture(t),age,r,out);e==nil{t.Fatal("overwrote backup")}
 b,e:=os.ReadFile(out);if e!=nil{t.Fatal(e)}
 b[len(b)-1]^=1;bad:=filepath.Join(dir,"bad.age");if e=os.WriteFile(bad,b,0600);e!=nil{t.Fatal(e)}
 if _,e=decryptArchive(age,identity,bad,"");e==nil{t.Fatal("tampered ciphertext accepted")}
}

func TestAutomationScope(t *testing.T){
 for _,p:=range []string{"etc/crontabs/root","data/g5tc-backup/backup-auto.sh","data/g5tc-backup/ensure-schedule.sh","data/g5tc-backup/recipient.txt"}{if !safeName(p){t.Fatal("not included",p)}}
 for _,p:=range []string{"data/g5tc-backups/house2-baseline-20261206.tar.gz.age","data/g5tc-backup/identity.txt","data/g5tc-backup/time-recovery/zwrt_zte_sntp.before"}{if safeName(p){t.Fatal("unexpected inclusion",p)}}
}

func TestCredentialBackupScope(t *testing.T){
 if !safeName("data/g5tc-credentials/agent.password"){t.Fatal("agent startup credential missing")}
 for _,p:=range []string{"etc/shadow","data/g5tc-credentials/.rotate.abc/old.password","data/g5tc-credentials/agent.password.new"}{if safeName(p){t.Fatal("unexpected inclusion",p)}}
}
