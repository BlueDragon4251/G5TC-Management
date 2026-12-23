package main

import (
 "bytes"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "sync"
 syncatomic "sync/atomic"
 "syscall"
 "time"
)

const (
 backupDir="/data/g5tc-backups"
 backupScript="/data/g5tc-backup/backup-auto.sh"
 backupLock="/tmp/g5tc-backup-auto.lock"
 backupLog="/tmp/g5tc-backup-auto.log"
 policyFile=base+"/backup-policy.json"
 startKiB=786432
 reserveKiB=524288
)
type backupPolicy struct {
 Enabled bool
 Flexible bool
 Daily,Weekly int
}
type backupView struct {
 Policy backupPolicy
 State,Detail,Last string
 Days,Weeks,FreeMB,NeededMB,Expired int
}
type archive struct{path,day string;info os.FileInfo}
type inventory struct{days,weeks []archive}
var backupMu sync.Mutex
var runningBackup syncatomic.Bool
func defaultPolicy(h string)backupPolicy{
 if h=="2"{return backupPolicy{Daily:4,Weekly:2}}
 return backupPolicy{Daily:7,Weekly:4}
}
func (p backupPolicy) valid()bool{return p.Daily>=3&&p.Daily<=7&&p.Weekly>=1&&p.Weekly<=4}
func policy(h string)backupPolicy{
 var p backupPolicy
 raw,e:=os.ReadFile(policyFile)
 if e==nil&&json.Unmarshal(raw,&p)==nil&&p.valid(){return p}
 return defaultPolicy(h)
}
func storageKiB(dir string)int64{
 var s syscall.Statfs_t
 if syscall.Statfs(dir,&s)!=nil{return -1}
 return int64(s.Bavail)*s.Bsize/1024
}
// Never follow links, accept unrelated filenames, or count empty archives
// towards the retention floor. A valid header is not a restore test.
func inventoryAt(dir,h string)(inventory,error){
 var inv inventory
 info,e:=os.Lstat(dir)
 if !validHouse(h)||e!=nil||!info.IsDir()||info.Mode().Perm()&0022!=0{return inv,errors.New("Backup-Ordner prüfen")}
 list,e:=os.ReadDir(dir);if e!=nil{return inv,e}
 for _,entry:=range list{
  name:=entry.Name()
  kind:="daily";dest:=&inv.days
  if strings.HasPrefix(name,"house"+h+"-weekly-"){kind="weekly";dest=&inv.weeks}
  prefix:="house"+h+"-"+kind+"-"
  if !strings.HasPrefix(name,prefix)||!strings.HasSuffix(name,".tar.gz.age"){continue}
  day:=strings.TrimSuffix(strings.TrimPrefix(name,prefix),".tar.gz.age")
  if _,e=time.Parse("20060102",day);e!=nil{continue}
  path:=filepath.Join(dir,name)
  fi,e:=os.Lstat(path)
  if e!=nil||!fi.Mode().IsRegular()||fi.Size()<1024{return inv,errors.New("Ungültiges Tages- oder Wochenarchiv")}
  f,e:=os.OpenFile(path,os.O_RDONLY|syscall.O_NOFOLLOW,0);if e!=nil{return inv,e}
  buf:=make([]byte,len("age-encryption.org/v1\n"))
  _,e=io.ReadFull(f,buf);f.Close()
  if e!=nil||string(buf)!="age-encryption.org/v1\n"{return inv,errors.New("Archivformat prüfen")}
  *dest=append(*dest,archive{path,day,fi})
 }
 return inv,nil
}
func (inv inventory) expired(p backupPolicy)[]archive{
 if !p.Enabled||!p.valid(){return nil}
 var result []archive
 if n:=len(inv.days)-p.Daily;n>0{result=append(result,inv.days[:n]...)}
 if n:=len(inv.weeks)-p.Weekly;n>0{result=append(result,inv.weeks[:n]...)}
 return result
}
// A daily and a weekly name can refer to the same encrypted file.
// Keep whole groups if any link is protected or lives outside the inventory.
type archiveInode struct { dev,ino uint64 }
type reclaimGroup struct {
 names []archive
 links uint64
 kib int64
}
func (inv inventory) spacePlan(p backupPolicy,free int64)[]archive{
 target:=inv.needed()
 if !p.Enabled||!p.Flexible||!p.valid()||free<0||free>=target{return nil}
 floor:=backupPolicy{Enabled:true,Daily:3,Weekly:1}
 var groups []*reclaimGroup
 index:=map[archiveInode]*reclaimGroup{}
 for _,a:=range inv.expired(floor){
  st,ok:=a.info.Sys().(*syscall.Stat_t);if !ok{return nil}
  key:=archiveInode{uint64(st.Dev),uint64(st.Ino)}
  g:=index[key]
  if g==nil{
   g=&reclaimGroup{links:uint64(st.Nlink),kib:st.Blocks/2}
   index[key]=g
   groups=append(groups,g)
  }
  g.names=append(g.names,a)
 }
 // Prefer the oldest unshared daily files, then use older weekly copies.
 // An unattainable target must never trigger emergency deletion.
 var plan []archive
 for _,weekly:=range []bool{false,true}{
  for _,g:=range groups{
   if g.kib<=0||uint64(len(g.names))!=g.links{continue}
   hasWeek:=false
   for _,a:=range g.names{if strings.Contains(filepath.Base(a.path),"-weekly-"){hasWeek=true}}
   if hasWeek!=weekly{continue}
   plan=append(plan,g.names...)
   free+=g.kib
   if free>=target{return plan}
  }
 }
 return nil
}
func (inv inventory) needed()int64{
 n:=int64(startKiB)
 for _,a:=range inv.days{
  // Preserve at least 512 MiB after a backup even if archive sizes grow.
  if want:=reserveKiB+(a.info.Size()+1023)/1024+32768;want>n{n=want}
 }
 return n
}
func (inv inventory) rotate(p backupPolicy,today string)(int,error){
 return inv.unlink(inv.expired(p),today)
}
func (inv inventory) unlink(plan []archive,today string)(int,error){
 if len(inv.days)==0||inv.days[len(inv.days)-1].day>today||len(inv.weeks)>0&&inv.weeks[len(inv.weeks)-1].day>today{return 0,errors.New("Archivdatum prüfen")}
 // Validate every protected and selected file before the first removal.
 if len(plan)==0{return 0,nil}
 for _,list:=range [][]archive{inv.days,inv.weeks}{
  for _,a:=range list{
   cur,e:=os.Lstat(a.path)
   if e!=nil||!cur.Mode().IsRegular()||!os.SameFile(a.info,cur)||a.info.Size()!=cur.Size()||!a.info.ModTime().Equal(cur.ModTime()){
    return 0,errors.New("Archivbestand geändert")
   }
   old,ok:=a.info.Sys().(*syscall.Stat_t)
   st,valid:=cur.Sys().(*syscall.Stat_t)
   if !ok||!valid||old.Nlink!=st.Nlink||old.Blocks!=st.Blocks{return 0,errors.New("Archivverknüpfung geändert")}
  }
 }
 n:=0
 for _,a:=range plan{
  fi,e:=os.Lstat(a.path)
  if e!=nil||!fi.Mode().IsRegular()||!os.SameFile(a.info,fi)||a.info.Size()!=fi.Size()||!a.info.ModTime().Equal(fi.ModTime()){return n,errors.New("Archiv geändert")}
  // Unlink only this name. A retained weekly hardlink remains intact.
  if e=os.Remove(a.path);e!=nil{return n,e};n++
 }
 return n,nil
}
func backupBusy()bool{
 if runningBackup.Load(){return true}
 _,e:=os.Lstat(backupLock);return !os.IsNotExist(e)
}
func readBackupLog()(string,time.Time){
 var out string
 var latest time.Time
 for _,path:=range []string{backupLog,"/tmp/g5tc-backup.log"}{
  st,e:=os.Lstat(path)
  if e!=nil||!st.Mode().IsRegular()||st.Size()>65536||!st.ModTime().After(latest){continue}
  f,e:=os.OpenFile(path,os.O_RDONLY|syscall.O_NOFOLLOW,0);if e!=nil{continue}
  data,e:=io.ReadAll(io.LimitReader(f,65536));f.Close()
  if e==nil{out=string(data);latest=st.ModTime()}
 }
 return out,latest
}
func classifyBackup(log string,stamp,now time.Time,inv inventory,busy bool)(string,string){
 if busy{return "running","Backup läuft"}
 if strings.TrimSpace(log)==""||stamp.IsZero(){return "unknown","Kein Abschlussprotokoll vorhanden"}
 if i:=strings.LastIndex(log,"Backup started:");i>=0{log=log[i:]}
 if strings.Contains(log,"G5TC_SCRIPT_FAILED"){
  if state,detail:=backupFailure(log);state!=""{return state,detail}
  return "failed","Fehler im Backup-Skript"
 }
 if strings.LastIndex(log,"Backup completed:")>strings.LastIndex(log,"Backup error:")&&!strings.Contains(log,"ERROR:"){
  if now.Sub(stamp)>26*time.Hour||stamp.Sub(now)>3*time.Hour{return "unknown","Abschlussprotokoll veraltet oder Uhrzeit prüfen"}
  if len(inv.days)>0{
   last:=inv.days[len(inv.days)-1]
   if last.day==stamp.Format("20060102")||last.day==stamp.Add(-time.Hour).Format("20060102")&&last.info.ModTime().After(stamp.Add(-time.Hour)){
    return "ok","Abschluss und Archiv bestätigt"
   }
  }
  return "unknown","Protokoll und Archivdatum abgleichen"
 }
 if state,detail:=backupFailure(log);state!=""{return state,detail}
 if now.Sub(stamp)<5*time.Minute{return "pending","Abschluss ausstehend"}
 return "failed","Abschlussmeldung fehlt"
}
func backupStatus(h string)backupView{
 b:=backupView{Policy:policy(h),FreeMB:int(storageKiB(backupDir)/1024),NeededMB:startKiB/1024}
 inv,e:=inventoryAt(backupDir,h)
 if e!=nil{b.State="unknown";b.Detail="Backup-Ordner und Archivformat prüfen";return b}
 b.NeededMB=int((inv.needed()+1023)/1024)
 b.Days=len(inv.days);b.Weeks=len(inv.weeks);b.Expired=len(inv.expired(b.Policy))
 if b.Days>0{b.Last=inv.days[b.Days-1].day}
 now:=time.Now()
 r:=currentReport(inv,now,backupBusy())
 b.State,b.Detail=r.State,r.Detail
 if r.State=="failed"{
  if a:=loadRules();a.Backup&&a.RetryBackup&&b.FreeMB>=b.NeededMB{
   b.Detail+=retryNote(r,now,b.Last)
  }
 }
 if b.Policy.Enabled&&b.Policy.Flexible&&b.State!="running"&&b.FreeMB<b.NeededMB{
  if b.Expired>0{
   b.Detail+=" · Aufbewahrungsregel ausstehend"
  }else if n:=len(inv.spacePlan(b.Policy,storageKiB(backupDir)));n>0{
   b.Detail+=fmt.Sprintf(" · Platzregel plant %d ältere Einträge",n)
  }else{
   b.Detail+=" · Platzregel reicht nicht aus, Archive auslagern"
  }
 }
 return b
}
func maintenanceWindow(now time.Time)bool{
 // Do not race the existing 04:30 cron script or an unconfirmed update.
 _,e:=os.Lstat(otaRescue)
 return os.IsNotExist(e)&&!(now.Hour()==4&&now.Minute()>=25&&now.Minute()<=40)
}
// Called under backupMu. The script's own mkdir lock synchronizes with cron.
func pruneBackups(h string)(int,error){
 p:=policy(h)
 if !p.Enabled{return 0,nil}
 if site,_:=readTrim(ad+"/site");site!=h{return 0,errors.New("Standort stimmt nicht überein")}
 inv,e:=inventoryAt(backupDir,h)
 if e!=nil{return 0,e}
 if len(inv.expired(p))==0&&len(inv.spacePlan(p,storageKiB(backupDir)))==0{return 0,nil}
 if !maintenanceWindow(time.Now())||backupBusy(){return 0,errors.New("Wartung gesperrt")}
 ota,e:=takeUpdateLock();if e!=nil{return 0,errors.New("OTA läuft")}
 defer ota.Close()
 if !maintenanceWindow(time.Now()){return 0,errors.New("Wartung gesperrt")}
 if e=os.Mkdir(backupLock,0700);e!=nil{return 0,e}
 defer os.Remove(backupLock)
 inv,e=inventoryAt(backupDir,h);if e!=nil{return 0,e}
 day:=time.Now().Format("20060102")
 before:=storageKiB(backupDir)
 if before<0{return 0,errors.New("Speicher nicht messbar")}
 n,e:=inv.rotate(p,day)
 if e==nil&&p.Flexible{
  if current,err:=inventoryAt(backupDir,h);err==nil{
   plan:=current.spacePlan(p,storageKiB(backupDir))
   if len(plan)>0{
    extra,err:=current.unlink(plan,day)
    n+=extra;e=err
   }
  }else{e=err}
 }
 if n>0{
  after:=storageKiB(backupDir)
  if after<0{return n,errors.New("Freier Speicher nicht messbar")}
  event(fmt.Sprintf("Rotation · %d ältere Einträge entfernt · vorher %d MiB, jetzt %d MiB frei",n,before/1024,after/1024))
 }
 return n,e
}
func setPolicy(h string,p *backupPolicy)error{
 if p==nil||!p.valid(){return errors.New("Aufbewahrung außerhalb des erlaubten Bereichs")}
 backupMu.Lock();defer backupMu.Unlock()
 if backupBusy()||!maintenanceWindow(time.Now()){return errors.New("Wartung gesperrt. Später erneut versuchen")}
 data,_:=json.Marshal(p)
 return atomic(policyFile,data)
}
// No caller supplies a program, destination, log path or command line.
func runBackup(h string,automatic bool)error{
 backupMu.Lock();defer backupMu.Unlock()
 if !maintenanceWindow(time.Now())||backupBusy(){return errors.New("Backup oder Wartung läuft")}
 script,e:=os.Lstat(backupScript)
 if e!=nil||!script.Mode().IsRegular()||script.Mode().Perm()&0022!=0{return errors.New("Backup-Skript prüfen")}
 if site,_:=readTrim(ad+"/site");site!=h{return errors.New("Standort stimmt nicht überein")}
 if _,e=pruneBackups(h);e!=nil{return e}
 inv,e:=inventoryAt(backupDir,h);if e!=nil{return e}
 ota,e:=takeUpdateLock();if e!=nil{return errors.New("OTA läuft")}
 handedOff:=false
 defer func(){if !handedOff{ota.Close()}}()
 now:=time.Now()
 if !maintenanceWindow(now)||backupBusy(){return errors.New("Backup oder Wartung läuft")}
 day:=now.Format(backupDay)
 exists:=lastDay(inv)==day
 if !exists&&storageKiB(backupDir)<inv.needed(){return errors.New("Speicherreserve zu niedrig. Ältere Archive auslagern")}
 previous:=currentReport(inv,now,false)
 if e=rememberReport(previous);e!=nil{return errors.New("Backup-Verlauf nicht speicherbar")}
 var j backupHistory
 var n,limit int
 if automatic{
  rules:=loadRules()
  if !rules.Backup||!rules.RetryBackup{return nil}
  var due time.Time
  j,n,limit,due,e=retryPlan(previous,now,lastDay(inv))
  if e!=nil{return e}
  if n==0||now.Before(due){return nil}
 }
 f,e:=os.CreateTemp("/tmp",".g5tc-backup-");if e!=nil{return e}
 label:="Manuelles Backup"
 if automatic{
  // Charge before launch. A killed daemon cannot restart a retry loop.
  j.Day,j.Attempts,j.Started=day,n,now
  if e=j.save(backupJournal);e!=nil{f.Close();os.Remove(f.Name());return e}
  label=fmt.Sprintf("Backup-Wiederholung %d/%d",n,limit)
  event(label+" gestartet")
 }
 runningBackup.Store(true)
 handedOff=true
 go func(){
  defer ota.Close()
  defer runningBackup.Store(false)
  defer os.Remove(f.Name())
  cmd:=exec.Command(backupScript)
  cmd.Stdout=f;cmd.Stderr=f
  err:=cmd.Run()
  if err!=nil{fmt.Fprintln(f,"\nG5TC_SCRIPT_FAILED")}
  closeErr:=f.Close()
  if err!=nil{
   if data,_:=os.ReadFile(f.Name());bytes.Contains(data,[]byte("Backup locked")){
    event(label+" ausgesetzt · Sicherung gesperrt");return
   }
  }
  if closeErr!=nil||os.Rename(f.Name(),backupLog)!=nil{event(label+" · Protokoll konnte nicht gespeichert werden");return}
  fresh,invErr:=inventoryAt(backupDir,h)
  text,stamp:=readBackupLog()
  result:=reportFor(text,stamp,time.Now(),fresh,false,backupReport{})
  if invErr!=nil||result.State!="ok"&&result.State!="failed"{
   event(label+" · Abschluss oder Archiv prüfen");return
  }
  backupMu.Lock()
  saveErr:=rememberReport(result)
  backupMu.Unlock()
  if saveErr!=nil{event("Backup-Verlauf nicht speicherbar")}
  if err!=nil||result.State!="ok"{
   event(label+" fehlgeschlagen · "+result.Detail)
   recordBackup(backupView{State:"failed",Detail:result.Detail,FreeMB:int(storageKiB(backupDir)/1024)})
   return
  }
  if exists{event(label+" · Tagesarchiv bereits vorhanden, keine zweite Kopie erstellt")}else{event(label+" erfolgreich · Tagesarchiv bestätigt")}
  recordBackup(backupView{State:"ok"})
 }()
 return nil
}
func maintainBackups(h string,a autoRules,state edge){
 if backupBusy(){return}
 // Preserve the terminal cron result even within the no-maintenance window.
 backupMu.Lock()
 var saveErr error
 if inv,e:=inventoryAt(backupDir,h);e==nil&&!backupBusy(){
  saveErr=rememberReport(currentReport(inv,time.Now(),false))
 }
 backupMu.Unlock()
 if state.rising("backup-log",saveErr!=nil){event("Backup-Verlauf nicht speicherbar")}
 if !maintenanceWindow(time.Now()){return}
 b:=backupStatus(h)
 if b.State=="running"{return}
 if b.Policy.Enabled&&(b.Expired>0||(b.Policy.Flexible&&b.FreeMB<b.NeededMB)){
  backupMu.Lock()
  _,e:=pruneBackups(h)
  backupMu.Unlock()
  if state.rising("rotation",e!=nil){event("Backup-Rotation ausgesetzt · Dateien prüfen")}
  b=backupStatus(h)
 }
 if b.State=="ok"||a.Backup&&b.State=="failed"{recordBackup(b)}
 if !a.Backup||b.Days==0&&b.State=="unknown"{return}
 if state.rising("storage",b.FreeMB<b.NeededMB&&b.State!="failed"){
  event(fmt.Sprintf("Nächstes Backup gefährdet · %d MiB frei, %d MiB benötigt",b.FreeMB,b.NeededMB))
 }
 if a.RetryBackup&&b.State=="failed"&&b.FreeMB>=b.NeededMB{_=runBackup(h,true)}
}
