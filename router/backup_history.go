package main

import (
    "encoding/json"
    "errors"
    "fmt"
    "os"
    "regexp"
    "strings"
    "time"
)

// Only persist classified messages. Raw logs may contain credentials or
// private paths. The .log suffix is excluded by the snapshot tool.
const backupJournal = base + "/backup-results.log"
const retryFile = base + "/backup-retry"
const backupDay = "20060102"
const changedPrefix = "Quelle geändert "
var safeUCIName = regexp.MustCompile("^etc/config/[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,63}$")

func backupFailure(log string) (string,string) {
    lines := strings.Split(log, "\n")
    for i:=len(lines)-1; i>=0; i-- {
        line:=strings.TrimSpace(lines[i])
        switch {
        case strings.Contains(line,"Backup locked"):
            return "unknown","Sicherung war gesperrt"
        case strings.Contains(line,"Insufficient free"), strings.Contains(strings.ToLower(line),"storage reserve"),strings.Contains(strings.ToLower(line),"no space left on device"):
            return "failed","Speicherreserve unterschritten"
        case strings.HasPrefix(line,"Backup error:"):
            reason:=strings.TrimSpace(strings.TrimPrefix(line,"Backup error:"))
            for _,step:=range []struct{prefix,when string}{
                {"source changed before snapshot: ","vor der Sicherung"},
                {"source changed during snapshot: ","während der Sicherung"},
            }{
                if name,ok:=strings.CutPrefix(reason,step.prefix);ok{
                    detail:=changedPrefix+step.when
                    if safeUCIName.MatchString(name){detail+=" · /"+name}
                    return "failed",detail
                }
            }
            if reason=="configuration changed during snapshot; retry"{
                return "failed",changedPrefix+"während der Sicherung · Konfiguration"
            }
            return "failed","Archivierung fehlgeschlagen · Backup-Protokoll prüfen"
        case strings.HasPrefix(line,"ERROR:"),line=="House mismatch":
            return "failed","Fehler im Backup-Skript"
        }
    }
    return "",""
}

type backupReport struct{
    At time.Time
    State,Detail,ArchiveDay string
}
type backupHistory struct{
    Reports []backupReport
    Day string
    Attempts int
    Started time.Time
}

func loadHistory(path string)(backupHistory,error){
    var j backupHistory
    data,e:=os.ReadFile(path)
    if os.IsNotExist(e){return j,nil}
    if e!=nil{return j,e}
    if len(data)>65536||json.Unmarshal(data,&j)!=nil||len(j.Reports)>16||j.Attempts<0||j.Attempts>3{
        return backupHistory{},errors.New("Backup-Verlauf ungültig")
    }
    return j,nil
}
func (j backupHistory) save(path string)error{
    b,e:=json.Marshal(j)
    if e!=nil{return e}
    return atomic(path,b)
}
func (j backupHistory) latest()backupReport{
    if len(j.Reports)==0{return backupReport{}}
    return j.Reports[len(j.Reports)-1]
}
func (j *backupHistory) add(r backupReport)bool{
    if r.At.IsZero()||r.State!="ok"&&r.State!="failed"{return false}
    old:=j.latest()
    if old.At.Equal(r.At)&&old.State==r.State&&old.Detail==r.Detail{return false}
    j.Reports=append(j.Reports,r)
    if len(j.Reports)>16{j.Reports=j.Reports[len(j.Reports)-16:]}
    return true
}

func lastDay(inv inventory)string{
    if len(inv.days)==0{return ""}
    return inv.days[len(inv.days)-1].day
}

// A log in /tmp belongs to the current boot. Only use persisted results
// when /tmp is empty. A historical success still needs its archive.
func reportFor(log string,stamp,now time.Time,inv inventory,busy bool,prior backupReport)backupReport{
    if !busy&&stamp.IsZero()&&prior.State!=""{
        if prior.At.IsZero()||prior.At.After(now.Add(3*time.Hour))||now.Sub(prior.At)>26*time.Hour{
            return backupReport{State:"unknown",Detail:"Gespeichertes Protokoll veraltet · Datum prüfen"}
        }
        if prior.State=="ok"&&(prior.ArchiveDay==""||lastDay(inv)!=prior.ArchiveDay){
            return backupReport{State:"unknown",Detail:"Gespeicherter Abschluss passt nicht zum Archiv"}
        }
        return prior
    }
    state,detail:=classifyBackup(log,stamp,now,inv,busy)
    return backupReport{stamp,state,detail,lastDay(inv)}
}

func currentReport(inv inventory,now time.Time,busy bool)backupReport{
    log,stamp:=readBackupLog()
    j,_:=loadHistory(backupJournal)
    return reportFor(log,stamp,now,inv,busy,j.latest())
}

// Called under backupMu. Avoid writes on every poll and never store a
// partial cron log. A script can retry internally while its lock exists.
func rememberReport(r backupReport)error{
    j,e:=loadHistory(backupJournal)
    if e!=nil{return e}
    if j.add(r){return j.save(backupJournal)}
    return nil
}

func (j backupHistory) next(r backupReport,now time.Time,archiveDay,legacy string)(int,int,time.Time){
    day:=now.Format(backupDay)
    if r.State!="failed"||r.At.Format(backupDay)!=day||archiveDay>=day||j.Day>day||legacy>day{
        return 0,0,time.Time{}
    }
    used:=0
    since:=r.At
    if j.Day==day {
        used=j.Attempts
        if j.Started.After(since){since=j.Started}
    }
    if legacy==day&&used==0{used=1}
    limit:=1
    if strings.HasPrefix(r.Detail,changedPrefix){limit=3}
    if used>=limit{return 0,limit,time.Time{}}
    wait:=[]time.Duration{5,15,30}[used]*time.Minute
    return used+1,limit,since.Add(wait)
}
func retryPlan(r backupReport,now time.Time,day string)(backupHistory,int,int,time.Time,error){
    j,e:=loadHistory(backupJournal)
    if e!=nil{return j,0,0,time.Time{},e}
    legacy,e:=readTrim(retryFile)
    if e!=nil&&!os.IsNotExist(e){return j,0,0,time.Time{},e}
    n,total,when:=j.next(r,now,day,legacy)
    return j,n,total,when,nil
}
func retryNote(r backupReport,now time.Time,archiveDay string)string{
    _,n,total,when,e:=retryPlan(r,now,archiveDay)
    if e!=nil{return " · Wiederholungen gesperrt, Verlauf prüfen"}
    if total==0{return ""}
    if n==0{return " · Tageslimit erreicht"}
    return fmt.Sprintf(" · Wiederholung %d/%d frühestens %s UTC",n,total,when.UTC().Format("15:04:05"))
}
