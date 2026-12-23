package main

import (
 "errors"
 "os"
 "sync"
 "syscall"
 "time"
)

// Optional measurement only. Leave existing system accounting alone.
// Use a boot-local journal so a service restart can undo an unfinished trial.
type trafficTrial struct{
 mu sync.Mutex
 flag,marker,table string
 timer *time.Timer
}
var trial=trafficTrial{flag:"/proc/sys/net/netfilter/nf_conntrack_acct",marker:"/tmp/g5tc-ipv4-measure",table:"/proc/net/nf_conntrack"}

func (t *trafficTrial)status()string{
 t.mu.Lock();defer t.mu.Unlock()
 state,e:=readTrim(t.flag)
 if e!=nil{return "missing"}
 if _,e=os.Stat(t.table);e!=nil{return "missing"}
 if state=="1"{
  if t.owned(){return "trial"}
  return "present"
 }
 if state=="0"{return "off"}
 return "missing"
}
func (t *trafficTrial)owned()bool{
 if t.timer!=nil{return true}
 info,e:=os.Lstat(t.marker)
 if e!=nil||!info.Mode().IsRegular()||info.Mode().Perm()!=0600||info.Size()!=8{return false}
 // Check that the journal belongs to this user before relying on its contents.
 flag,e:=os.Stat(t.flag);if e!=nil||!sameOwner(info,flag){return false}
 val,e:=readTrim(t.marker)
 return e==nil&&val=="enabled"
}
func (t *trafficTrial)set(enabled bool)error{
 t.mu.Lock();defer t.mu.Unlock()
 if !enabled{return t.stopLocked()}
 current,e:=readTrim(t.flag)
 if e!=nil||current!="0"||t.timer!=nil{return errors.New("IPv4-Zähler nicht verfügbar oder bereits aktiv")}
 if _,e=os.Stat(t.table);e!=nil{return errors.New("IPv4-Tabelle nicht verfügbar")}
 if atomic(t.marker,[]byte("enabled\n"))!=nil{return errors.New("Messprotokoll fehlt")}
 if e=t.write("1");e!=nil{_ = t.stopLocked();return e}
 t.arm(15*time.Minute)
 return nil
}
func (t *trafficTrial)write(s string)error{
 file,e:=os.OpenFile(t.flag,os.O_WRONLY|os.O_TRUNC,0)
 if e!=nil{return errors.New("Zähler nicht schreibbar")}
 _,e=file.WriteString(s+"\n");closed:=file.Close()
 if now,err:=readTrim(t.flag);e!=nil||closed!=nil||err!=nil||now!=s{return errors.New("Zähleränderung nicht bestätigt")}
 return nil
}
func (t *trafficTrial)arm(delay time.Duration){
 var timer *time.Timer
 timer=time.AfterFunc(delay,func(){
  t.mu.Lock();defer t.mu.Unlock()
  if t.timer==timer{_ = t.stopLocked()}
 })
 t.timer=timer
}
func (t *trafficTrial)stopLocked()error{
 if !t.owned(){return nil}
 if t.timer!=nil{t.timer.Stop();t.timer=nil}
 if current,e:=readTrim(t.flag);e!=nil||current!="0"{
  if e=t.write("0");e!=nil{t.arm(time.Minute);return e}
 }
 if e:=os.Remove(t.marker);e!=nil&&!os.IsNotExist(e){return errors.New("Messprotokoll nicht entfernbar")}
 return nil
}
func sameOwner(a,b os.FileInfo)bool{
 x,ok:=a.Sys().(*syscall.Stat_t);y,ok2:=b.Sys().(*syscall.Stat_t)
 return ok&&ok2&&x.Uid==y.Uid
}
