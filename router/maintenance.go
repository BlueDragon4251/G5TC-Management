package main

import (
 "encoding/json"
 "fmt"
 "os"
 "strconv"
 "strings"
 "sync"
 "time"
)

// Extra metadata is returned only for the new "inspect" operation. A 0.7.0
// gateway strictly decodes all other replies, including those during rollout.
type maintenance struct {
 NowMs int64
 Ages []int64
 Resolved []bool
 Backup backupView
 Clock *clockView `json:",omitempty"`
}
var eventsMu sync.Mutex
var bootID,_=readTrim("/proc/sys/kernel/random/boot_id")
func uptimeMs()int64{
 s,_:=readTrim("/proc/uptime")
 fields:=strings.Fields(s)
 if len(fields)==0{return 0}
 v,_:=strconv.ParseFloat(fields[0],64)
 return int64(v*1000)
}
func eventAge(row autoEvent,boot string,up int64)int64{
 if boot!=""&&row.Boot==boot&&row.UpMs>0&&row.UpMs<=up{return up-row.UpMs}
 return -1
}
func readEvents()[]autoEvent{
 var rows []autoEvent
 b,_:=os.ReadFile(eventsFile)
 if json.Unmarshal(b,&rows)!=nil{return nil}
 return rows
}
func storeEvents(rows []autoEvent)error{
 if len(rows)>48{rows=rows[len(rows)-48:]}
 data,_:=json.Marshal(rows)
 return atomic(eventsFile,data)
}
func newEvent(s string)autoEvent{
 return autoEvent{At:time.Now().Unix(),Message:s,Boot:bootID,UpMs:uptimeMs()}
}
func event(s string){
 eventsMu.Lock();defer eventsMu.Unlock()
 storeEvents(append(readEvents(),newEvent(s)))
}
func isBackupFailure(row autoEvent)bool{
 return row.Kind=="backup-failed"||row.Message=="Letztes Backup ohne Abschlussmeldung"||row.Message=="Backup-Wiederholung fehlgeschlagen"
}
func updateBackupEvents(rows []autoEvent,b backupView,now autoEvent)([]autoEvent,bool){
 open:=false
 for i:=range rows{
  if isBackupFailure(rows[i])&&!rows[i].Resolved{
   open=true
   if b.State=="ok"{rows[i].Resolved=true}
  }
 }
 if open&&b.State=="ok"{
  now.Kind="backup-resolved"
  now.Message="Backup-Problem behoben · Tagesarchiv und Abschluss bestätigt"
 }else if !open&&b.State=="failed"{
  now.Kind="backup-failed"
  now.Message=fmt.Sprintf("Backup fehlgeschlagen · %s · %d MiB frei",b.Detail,b.FreeMB)
 }else{return rows,false}
 return append(rows,now),true
}
func recordBackup(b backupView){
 eventsMu.Lock();defer eventsMu.Unlock()
 if rows,changed:=updateBackupEvents(readEvents(),b,newEvent(""));changed{storeEvents(rows)}
}
func (v *opsResult) attachEvents(details bool){
 if details{
  v.Info=&maintenance{Backup:backupStatus(v.House)}
 }
 v.Events=readEvents()
 up:=uptimeMs()
 for i,r:=range v.Events{
  if details{
   v.Info.Ages=append(v.Info.Ages,eventAge(r,bootID,up))
   v.Info.Resolved=append(v.Info.Resolved,r.Resolved)
  }
  v.Events[i]=autoEvent{At:r.At,Message:r.Message}
 }
 if details{v.Info.NowMs=time.Now().UnixMilli()}
}
