package main

import (
 "encoding/json"
 "fmt"
 "os"
 "path/filepath"
 "strings"
 "testing"
 "time"
)
func TestClockAndLegacyAPI(t *testing.T){
 r:=autoEvent{At:1000,Message:"test",UpMs:1000,Boot:"a",Resolved:true}
 if eventAge(r,"a",61000)!=60000||eventAge(r,"b",61000)!=-1||eventAge(r,"a",800)!=-1{t.Fatal("age from wrong boot")}
 b,_:=json.Marshal(opsResult{House:"2",Events:[]autoEvent{{At:100,Message:"old"}}})
 for _,s:=range []string{"Info","UpMs","Resolved","Kind","Boot"}{if strings.Contains(string(b),s){t.Fatal("legacy reply",string(b))}}
}
func TestBackupEvents(t *testing.T){
 now:=time.Now()
 inv:=inventory{days:[]archive{{day:now.Format("20060102")}}}
 s,_:=classifyBackup("ERROR: Insufficient free storage",now,now,inv,false)
 if s!="failed"{t.Fatal(s)}
 rows:=[]autoEvent{{Message:"Letztes Backup ohne Abschlussmeldung"}}
 for _,st:=range []string{"pending","running","unknown","failed"}{
  if _,changed:=updateBackupEvents(rows,backupView{State:st},autoEvent{});changed{t.Fatal("premature resolution or duplicate")}
 }
 if s,_:=classifyBackup("Backup completed: date",now,now,inventory{},false);s=="ok"{t.Fatal("missing archive")}
 if st,_:=classifyBackup("Backup completed: date",now,now.Add(27*time.Hour),inv,false);st=="ok"{t.Fatal("stale success")}
 if st,_:=classifyBackup("Backup completed: date\nBackup started: date\nERROR: failed",now,now,inv,false);st!="failed"{t.Fatal("newer failure")}
 s,_=classifyBackup("Backup completed: date",now,now,inv,false)
 rows,changed:=updateBackupEvents(rows,backupView{State:s},autoEvent{})
 if !changed||len(rows)!=2||!rows[0].Resolved||rows[1].Kind!="backup-resolved"{t.Fatal(rows)}
 if _,changed=updateBackupEvents(rows,backupView{State:s},autoEvent{});changed{t.Fatal("duplicate resolution")}
}
func TestManagedRetention(t *testing.T){
 d:=t.TempDir();os.Chmod(d,0700)
 path:=func(n int)string{return filepath.Join(d,fmt.Sprintf("house2-daily-202612%02d.tar.gz.age",n))}
 data:=[]byte("age-encryption.org/v1\n"+strings.Repeat("x",1500))
 for n:=1;n<=6;n++{if e:=os.WriteFile(path(n),data,0600);e!=nil{t.Fatal(e)}}
 week:=strings.Replace(path(1),"house2-daily","house2-weekly",1)
 if e:=os.Link(path(1),week);e!=nil{t.Fatal(e)}
 for _,name:=range []string{"house2-baseline-20261201.tar.gz.age","house2-postpair-20261201.tar.gz.age","house1-daily-20261201.tar.gz.age"}{os.WriteFile(filepath.Join(d,name),data,0600)}
 inv,e:=inventoryAt(d,"2");if e!=nil{t.Fatal(e)}
 p:=defaultPolicy("2")
 if p.Enabled||len(inv.expired(p))!=0||p.Daily!=4||p.Weekly!=2{t.Fatal(p)}
 p.Enabled=true
 if n,e:=inv.rotate(p,"20261205");n!=0||e==nil{t.Fatal("future dates")}
 if n,e:=inv.rotate(p,"20261218");n!=2||e!=nil{t.Fatal(n,e)}
 if _,e=os.Stat(week);e!=nil{t.Fatal("weekly lost")}
 files,_:=os.ReadDir(d);if len(files)!=8{t.Fatal(len(files))}
 if e=os.Symlink(week,path(1));e!=nil{t.Fatal(e)}
 if _,e=inventoryAt(d,"2");e==nil{t.Fatal("symlink accepted")}
 if (backupPolicy{Enabled:true,Daily:1,Weekly:1}).valid(){t.Fatal("retention too short")}
}
func TestDiagnosticRollback(t *testing.T){
 d:=t.TempDir();os.Chmod(d,0700)
 now:=time.Now().Unix()/60*60
 before:=sampleMetric(now)
 after:=strings.Replace(sampleMetric(now-3600),"up=2384","up=2444",1)
 if e:=os.WriteFile(filepath.Join(d,"watch.log"),[]byte(before+"\n# Uhr zurueckgestellt\n"+after+"\n"),0600);e!=nil{t.Fatal(e)}
 pending,e:=pendingByUptime(d,2384,now-3600,2445)
 if e!=nil||len(pending)!=1||pending[0]!=after{t.Fatal(e,pending)}
 boot:=digest("same boot")
 if _,e=saveOrdered(d,[]string{before},now,diagSize,boot);e!=nil{t.Fatal(e)}
 for i:=0;i<2;i++{
  a,e:=saveOrdered(d,pending,now-3600,diagSize,boot);if e!=nil||a!=digest(after){t.Fatal(e)}
 }
 lines,_:=diagTail(filepath.Join(d,"house1.log"));if len(lines)!=2{t.Fatal("duplicate")}
 if _,e=saveOrdered(d,[]string{before},now,diagSize,boot);e==nil{t.Fatal("older uptime accepted")}
 if _,e=saveOrdered(d,[]string{before},now,diagSize,digest("reboot"));e!=nil{t.Fatal(e)}
 if _,e=saveOrdered(d,[]string{after},now,diagSize,"bad");e==nil{t.Fatal("invalid boot")}
}

func TestSpacePlanReservesAndHardlinks(t *testing.T){
 d:=t.TempDir();os.Chmod(d,0700)
 for i:=1;i<=5;i++{
  f:=filepath.Join(d,fmt.Sprintf("house1-daily-2026120%d.tar.gz.age",i))
  if e:=os.WriteFile(f,[]byte("age-encryption.org/v1\n"+strings.Repeat("x",8192)),0600);e!=nil{t.Fatal(e)}
  if i==1{if e:=os.Link(f,strings.Replace(f,"-daily-","-weekly-",1));e!=nil{t.Fatal(e)}}
 }
 inv,e:=inventoryAt(d,"1");if e!=nil{t.Fatal(e)}
 p:=defaultPolicy("1");p.Enabled=true
 if len(inv.spacePlan(p,startKiB-1))!=0{t.Fatal("extra deletion without explicit opt in")}
 p.Flexible=true
 plan:=inv.spacePlan(p,startKiB-1)
 if len(plan)!=1||plan[0].day!="20261202"{t.Fatal("unproductive unlink",plan)}
 if len(inv.spacePlan(p,startKiB))!=0||len(inv.spacePlan(p,-1))!=0||len(inv.spacePlan(p,0))!=0{t.Fatal("unsafe cleanup")}
}

func TestPressureKeepsProtectedNamesAndRechecksInventory(t *testing.T){
 dir:=t.TempDir()
 if e:=os.Chmod(dir,0700);e!=nil{t.Fatal(e)}
 name:=func(kind string,n int)string{return filepath.Join(dir,fmt.Sprintf("house2-%s-202612%02d.tar.gz.age",kind,n))}
 data:=[]byte("age-encryption.org/v1\n"+strings.Repeat("x",8192))
 for n:=1;n<=6;n++{if e:=os.WriteFile(name("daily",n),data,0600);e!=nil{t.Fatal(e)}}
 for _,n:=range []int{1,6}{if e:=os.Link(name("daily",n),name("weekly",n));e!=nil{t.Fatal(e)}}
 if e:=os.Link(name("daily",2),name("baseline",2));e!=nil{t.Fatal(e)}
 p:=backupPolicy{true,true,7,4}
 inv,e:=inventoryAt(dir,"2");if e!=nil{t.Fatal(e)}
 plan:=inv.spacePlan(p,startKiB-1)
 if len(plan)!=1||plan[0].path!=name("daily",3){t.Fatal("expected only oldest independent file",plan)}
 if e=os.Link(name("daily",3),name("postpair",3));e!=nil{t.Fatal(e)}
 if n,e:=inv.unlink(plan,"20261222");n!=0||e==nil{t.Fatal("modified link count")}
 inv,e=inventoryAt(dir,"2");if e!=nil{t.Fatal(e)}
 plan=inv.spacePlan(p,startKiB-1)
 if len(plan)!=2||plan[0].day!="20261201"||plan[1].day!="20261201"{t.Fatal("need both eligible names",plan)}
 if n,e:=inv.unlink(plan,"20261222");n!=2||e!=nil{t.Fatal(n,e)}
 inv,e=inventoryAt(dir,"2");if e!=nil{t.Fatal(e)}
 if len(inv.days)!=5||len(inv.weeks)!=1||len(inv.spacePlan(p,startKiB-1))!=0{t.Fatal("retained links must not count")}
 for _,path:=range []string{name("baseline",2),name("postpair",3),name("weekly",6),name("daily",4),name("daily",5),name("daily",6)}{
  if _,e=os.Stat(path);e!=nil{t.Fatal(path,e)}
 }
}
