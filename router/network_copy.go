package main

import (
 "crypto/sha256"
 "encoding/hex"
 "errors"
 "fmt"
 "io"
 "net"
 "net/http"
 "os"
 "path/filepath"
 "strconv"
 "strings"
 "syscall"
 "time"
)

// A pull is possible only with both sites opted in. Never send a filename
// or let a peer choose a path. Keep replicas outside the local backup tree.
const copyDir="/data/g5tc-mirror"
const copyLimit=384<<20
func copyName(h string)string{return "house"+otherHouse(h)+"-latest.tar.gz.age"}
func receivedDay(h string)string{
 fi,e:=os.Lstat(filepath.Join(copyDir,copyName(h)))
 if e!=nil||!fi.Mode().IsRegular(){return ""}
 return fi.ModTime().UTC().Format(backupDay)
}
func (m *manager) sendCopy(w http.ResponseWriter){
 deny:=func(){http.Error(w,"unavailable",409)}
 p,e:=preferences()
 if e!=nil||!p.Mirror||backupBusy()||!m.center.sending.TryLock(){deny();return}
 defer m.center.sending.Unlock()
 h:=m.c.House
 inv,e:=inventoryAt(backupDir,h)
 if e!=nil||len(inv.days)==0||currentReport(inv,time.Now(),backupBusy()).State!="ok"{deny();return}
 a:=inv.days[len(inv.days)-1]
 if a.info.Size()>copyLimit{deny();return}
 f,e:=os.OpenFile(a.path,os.O_RDONLY|syscall.O_NOFOLLOW,0);if e!=nil{deny();return};defer f.Close()
 fi,e:=f.Stat()
 if e!=nil||!os.SameFile(a.info,fi)||fi.Size()!=a.info.Size(){deny();return}
 hash:=sha256.New()
 if size,e:=io.Copy(hash,io.LimitReader(f,copyLimit+1));e!=nil||size!=fi.Size(){deny();return}
 if _,e=f.Seek(0,0);e!=nil{deny();return}
 w.Header().Set("Content-Length",strconv.FormatInt(fi.Size(),10))
 w.Header().Set("X-G5-Day",a.day)
 w.Header().Set("X-G5-House",h)
 w.Header().Set("X-G5-Digest",hex.EncodeToString(hash.Sum(nil)))
 w.Header().Set("Content-Type","application/octet-stream")
 _,_=io.CopyN(w,f,fi.Size())
}
func fitsCopy(free,minimum,size int64)bool{
 return size>=1024&&size<=copyLimit&&free>=minimum+(size+1023)/1024+8192
}
func storeCopy(reader io.Reader,path,hash string,size int64,date time.Time)error{
 if !validToken(hash)||size<1024||size>copyLimit{return errors.New("Ungültige Kopie")}
 f,e:=os.CreateTemp(filepath.Dir(path),".incoming-");if e!=nil{return e}
 defer os.Remove(f.Name());defer f.Close()
 digest:=sha256.New()
 header:=make([]byte,len("age-encryption.org/v1\n"))
 tee:=io.TeeReader(io.LimitReader(reader,size+1),io.MultiWriter(f,digest))
 if _,e=io.ReadFull(tee,header);e!=nil||string(header)!="age-encryption.org/v1\n"{return errors.New("Archivformat ungültig")}
 if n,e:=io.Copy(io.Discard,tee);e!=nil||n+int64(len(header))!=size||hex.EncodeToString(digest.Sum(nil))!=hash{return errors.New("Archivprüfung fehlgeschlagen")}
 if e=os.Chtimes(f.Name(),date,date);e!=nil{return e}
 if e=f.Sync();e!=nil{return e}
 if e=f.Close();e!=nil{return e}
 return os.Rename(f.Name(),path)
}
func (m *manager) pullCopy()string{
 h:=m.c.House
 if !maintenanceWindow(time.Now())||backupBusy(){return "Wartungsfenster abwarten"}
 if e:=os.Mkdir(copyDir,0700);e!=nil&&!os.IsExist(e){return "Zielordner nicht verfügbar"}
 fi,e:=os.Lstat(copyDir);if e!=nil||!fi.IsDir()||fi.Mode().Perm()&0077!=0{return "Rechte des Zielordners prüfen"}
 for files,_:=filepath.Glob(copyDir+"/.incoming-*");len(files)>0;files=files[1:]{_ = os.Remove(files[0])}
 c:=m.cluster
 api:=c.peerClient(120*time.Second);defer api.CloseIdleConnections()
 req,e:=http.NewRequest("POST","https://"+net.JoinHostPort(c.cfg.PeerIP,peerPort)+peerPath,strings.NewReader(`{"Op":"net-copy"}`))
 if e!=nil{return "Partneradresse prüfen"}
 req.Header.Set("Authorization","Bearer "+c.cfg.SharedKey)
 req.Header.Set("Content-Type","application/json")
 r,e:=api.Do(req);if e!=nil{return "Partner nicht erreichbar"}
 defer r.Body.Close()
 day:=r.Header.Get("X-G5-Day")
 date,e:=time.Parse(backupDay,day)
 if e!=nil||r.StatusCode!=200||r.Header.Get("X-G5-House")!=otherHouse(h)||date.After(time.Now().UTC()){return "Freigabe oder bestätigtes Partnerarchiv fehlt"}
 if day<=receivedDay(h){return "Partnerkopie aktuell"}
 if !backupMu.TryLock(){return "Lokale Sicherung läuft"}
 defer backupMu.Unlock()
 lock,e:=takeUpdateLock();if e!=nil{return "Update aktiv"};defer lock.Close()
 if !maintenanceWindow(time.Now())||backupBusy()||os.Mkdir(backupLock,0700)!=nil{return "Sicherung gesperrt"}
 defer os.Remove(backupLock)
 inv,e:=inventoryAt(backupDir,h)
 if e!=nil||!fitsCopy(storageKiB(copyDir),inv.needed(),r.ContentLength){return "Zu wenig Reserve oder Archivgröße ungültig"}
 p,e:=preferences();if e!=nil||!p.Mirror{return "Kopie ausgeschaltet"}
 if e=storeCopy(r.Body,filepath.Join(copyDir,copyName(h)),r.Header.Get("X-G5-Digest"),r.ContentLength,date);e!=nil{return "Übertragung oder Prüfung fehlgeschlagen"}
 msg:=fmt.Sprintf("Partnerkopie aus Haus %s · %s · SHA-256 bestätigt",otherHouse(h),day)
 event(msg);return msg
}
func (m *manager) startCopy()error{
 n:=&m.center
 if !n.copyMu.TryLock(){return errors.New("Übertragung läuft bereits")}
 n.mu.Lock();n.view.Copy="Partnerarchiv wird geprüft";n.mu.Unlock()
 go func(){
  defer n.copyMu.Unlock()
  msg:=m.pullCopy()
  n.mu.Lock();n.view.Copy=msg;n.mu.Unlock()
 }()
 return nil
}
