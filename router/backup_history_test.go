package main

import (
 "encoding/json"
 "os"
 "path/filepath"
 "strings"
 "testing"
 "time"
)

const houseTwoFailure = "Backup started: Wed Dec 23 04:30:00 UTC 2026\nAvailable storage: 789280 KiB\nBackup error: source changed before snapshot: etc/config/zwrt_data_commit\n"

func TestHouseTwoErrorAndInternalRecovery(t *testing.T){
 now:=time.Date(2026,12,23,4,30,0,0,time.UTC)
 inv:=inventory{days:[]archive{{day:"20261223"}}}
 for _,tc:=range []struct{log,state,detail string}{
  {houseTwoFailure,"failed","Quelle geändert vor der Sicherung · /etc/config/zwrt_data_commit"},
  {houseTwoFailure+"Backup completed: date","ok","Abschluss und Archiv bestätigt"},
  {"Backup error: configuration changed during snapshot; retry","failed","Quelle geändert während der Sicherung · Konfiguration"},
  {"Backup error: source changed during snapshot: etc/config/network","failed","Quelle geändert während der Sicherung · /etc/config/network"},
  {"Backup error: source changed before snapshot: data/g5tc-manager/private.token","failed","Quelle geändert vor der Sicherung"},
  {"Backup error: source changed before snapshot: etc/config/../../secret","failed","Quelle geändert vor der Sicherung"},
  {"Backup error: private data","failed","Archivierung fehlgeschlagen · Backup-Protokoll prüfen"},
  {"Backup completed: date\nG5TC_SCRIPT_FAILED","failed","Fehler im Backup-Skript"},
  {"ERROR: Insufficient free storage","failed","Speicherreserve unterschritten"},
  {"Backup started: date","pending","Abschluss ausstehend"},
  {"ERROR: Backup locked","unknown","Sicherung war gesperrt"},
 }{
  s,d:=classifyBackup(tc.log,now,now,inv,false)
  if s!=tc.state||d!=tc.detail{t.Fatalf("%q -> %s %s",tc.log,s,d)}
 }
 if s,_:=classifyBackup(houseTwoFailure,now,now,inv,true);s!="running"{t.Fatal(s)}
}
func TestRetrySpacingLimitAndReboot(t *testing.T){
 path:=filepath.Join(t.TempDir(),"results.log")
 now:=time.Date(2026,12,23,4,30,0,0,time.UTC)
 j:=backupHistory{}
 r:=reportFor(houseTwoFailure,now,now,inventory{},false,backupReport{})
 if n,total,_:=j.next(r,now,"","20261223");n!=2||total!=3{t.Fatal("old retry not counted")}
 for i,min:=range []int{5,15,30}{
  j.add(r)
  n,total,due:=j.next(r,now,"20261222","")
  if n!=i+1||total!=3||due.Sub(now)!=time.Duration(min)*time.Minute{t.Fatal(n,total,due)}
  j.Day="20261223";j.Attempts=n;j.Started=due
  if e:=j.save(path);e!=nil{t.Fatal(e)}
  restored,e:=loadHistory(path);if e!=nil{t.Fatal(e)}
  j=restored
  if i<2{
   if next,_,when:=j.next(r,due,"","");next!=n+1||!when.After(due){t.Fatal("restart loop")}
  }
  now=due.Add(time.Minute)
  r.At=now
 }
 if n,_,_:=j.next(r,now,"","");n!=0{t.Fatal("fourth attempt")}
 if n,_,_:= (backupHistory{}).next(r,now,"20261223","");n!=0{t.Fatal("today exists")}
 if n,_,_:= (backupHistory{}).next(r,now.Add(24*time.Hour),"","");n!=0{t.Fatal("stale failure")}
 r.Detail="Speicherreserve unterschritten"
 if n,limit,_:=(backupHistory{}).next(r,now,"","");n!=1||limit!=1{t.Fatal(n,limit)}
 if n,_,_:=(backupHistory{Day:"20261223",Attempts:1}).next(r,now,"","");n!=0{t.Fatal("permanent failure retried twice")}
 r.State="ok"
 if n,_,_:=(backupHistory{}).next(r,now,"","");n!=0{t.Fatal("success retried")}
}
func TestBoundedBackupJournal(t *testing.T){
 now:=time.Date(2026,12,23,5,0,0,0,time.UTC)
 inv:=inventory{days:[]archive{{day:"20261223"}}}
 j:=backupHistory{}
 for i:=0;i<20;i++{
  at:=now.Add(time.Duration(i)*time.Minute)
  r:=reportFor("Backup completed: OK",at,at,inv,false,backupReport{})
  if !j.add(r)||j.add(r){t.Fatal("journal duplicate")}
 }
 if len(j.Reports)!=16||!j.Reports[0].At.Equal(now.Add(4*time.Minute)){t.Fatal("retention")}
 old:=j.latest()
 if reportFor("",time.Time{},now.Add(time.Hour),inv,false,old).State!="ok"{t.Fatal("reboot")}
 if reportFor("",time.Time{},now,inventory{},false,old).State=="ok"{t.Fatal("missing archive")}
 if reportFor("",time.Time{},now.Add(30*time.Hour),inv,false,old).State=="ok"{t.Fatal("stale")}
 if reportFor(houseTwoFailure,now,now,inv,false,old).State!="failed"{t.Fatal("old success hid failure")}
 if j.add(backupReport{State:"running",At:now}){t.Fatal("busy")}
 file:=filepath.Join(t.TempDir(),"corrupt")
 if e:=os.WriteFile(file,[]byte("{"),0600);e!=nil{t.Fatal(e)}
 if _,e:=loadHistory(file);e==nil{t.Fatal("bad retry ledger accepted")}
 b,_:=json.Marshal(opsResult{House:"1"})
 if strings.Contains(string(b),"Reports"){t.Fatal("breaks old gateways")}
}
