package main

import (
 "fmt"
 "log"
 "os"
 "time"
)

// boot_id changes on a kernel boot. Persist the first observed ID as a
// baseline so an OTA or daemon restart cannot manufacture a router boot.
const bootMarker=base+"/last-diagnosed-boot"
const bootLimitMs=int64(10*time.Minute/time.Millisecond)
const bootReportKind="boot-check"

func needsBootCheck(marker,id string)(bool,error){
 if id==""{return false,fmt.Errorf("Boot-ID fehlt")}
 previous,e:=readTrim(marker)
 if os.IsNotExist(e){return false,atomic(marker,[]byte(id+"\n"))}
 if e!=nil{return false,e}
 if previous==""{return false,fmt.Errorf("Leere Startmarkierung")}
 return previous!=id,nil
}

type bootChecks struct{
 dns,tail,synced bool
 clock string
}

func (m *manager) bootSnapshot()bootChecks{
 b:=bootChecks{clock:m.clockStatus().State}
 if c:=m.cluster;c!=nil{
  _,e:=tailIndex(c.cfg.LocalIP)
  b.tail=e==nil
  c.mu.Lock()
  b.synced=c.db!=nil&&!c.lastSync.IsZero()&&time.Since(c.lastSync)<=30*time.Second
  c.mu.Unlock()
 }
 b.dns=m.cmd(ad+"/dnsprobe",m.c.Gateway.String()+":5354")==nil
 return b
}

func (b bootChecks) result(up int64)(string,bool){
 if up<=0{return "",false}
 clock:="nicht bestätigt"
 switch b.clock{
 case "disabled":clock="aus"
 case "corrected":clock="korrigiert"
 case "ok":clock="bestätigt"
 }
 ready:=b.dns&&b.tail&&b.synced&&clock!="nicht bestätigt"
 if !ready&&up<bootLimitMs{return "",false}
 label:=func(ok bool)string{if ok{return "OK"};return "offen"}
 title:="OK"
 if !ready{title="unvollständig"}else if up>bootLimitMs{title="erst nach 10 min geprüft"}
 return fmt.Sprintf("Startdiagnose · %s · nach %d s · DNS %s · Tailscale %s · Abgleich %s · UTC %s",
  title,up/1000,label(b.dns),label(b.tail),label(b.synced),clock),true
}

func bootRecorded(rows []autoEvent,id string)bool{
 for _,r:=range rows{if r.Boot==id&&r.Kind==bootReportKind{return true}}
 return false
}

func recordBoot(message string)error{
 eventsMu.Lock()
 defer eventsMu.Unlock()
 rows:=readEvents()
 // A restart between the event write and marker write must not duplicate it.
 if !bootRecorded(rows,bootID){
  row:=newEvent(message)
  row.Kind=bootReportKind
  if e:=storeEvents(append(rows,row));e!=nil{return e}
 }
 return atomic(bootMarker,[]byte(bootID+"\n"))
}

func (m *manager) bootDiagnostics(){
 needed,e:=needsBootCheck(bootMarker,bootID)
 if e!=nil{log.Printf("Startdiagnose: %v",e);return}
 if !needed{return}
 for {
  snapshot:=m.bootSnapshot()
  up:=uptimeMs()
  if up<=0{log.Print("Startdiagnose: Laufzeit fehlt");return}
  if message,done:=snapshot.result(up);done{
   if e:=recordBoot(message);e!=nil{log.Printf("Startdiagnose: %v",e)}
   return
  }
  delay:=10*time.Second
  if left:=time.Duration(bootLimitMs-up)*time.Millisecond;left<delay{delay=left}
  time.Sleep(delay)
 }
}
