package main

import (
 "encoding/json"
 "fmt"
 "os"
 "os/exec"
 "path/filepath"
 "sort"
 "strconv"
 "strings"
 "time"
)

const rulesFile=base+"/automations.json"
const eventsFile=base+"/events.json"
type autoRules struct{
 Peer,DNS,RestartDNS,CPU,Memory,Devices,Backup,RetryBackup,Sync bool
 MaxC,MinMB int
}
type autoEvent struct{At int64; Message string}
func (a autoRules) valid()bool{
 return a.MaxC>=60&&a.MaxC<=100&&a.MinMB>=64&&a.MinMB<=512&&(!a.RestartDNS||a.DNS)&&(!a.RetryBackup||a.Backup)
}
func loadRules()autoRules{
 var a autoRules
 if b,e:=os.ReadFile(rulesFile);e==nil&&json.Unmarshal(b,&a)==nil&&a.valid(){return a}
 return autoRules{Peer:true,DNS:true,CPU:true,Memory:true,Backup:true,Sync:true,MaxC:85,MinMB:128}
}
func event(s string){
 var rows []autoEvent
 b,_:=os.ReadFile(eventsFile);_=json.Unmarshal(b,&rows)
 rows=append(rows,autoEvent{time.Now().Unix(),s})
 if len(rows)>48{rows=rows[len(rows)-48:]}
 data,_:=json.Marshal(rows);_=atomic(eventsFile,data)
}
func cpuPeak()int{
 paths,_:=filepath.Glob("/sys/class/thermal/thermal_zone*/type")
 max:=0
 for _,p:=range paths{
  if s,_:=readTrim(p);strings.HasPrefix(s,"cpuss-"){
   t,_:=readTrim(filepath.Dir(p)+"/temp");v,_:=strconv.Atoi(t)
   if v>max&&v<=150000{max=v}
  }
 }
 return max/1000
}
func kb(s,name string)int{
 for _,l:=range strings.Split(s,"\n"){
  f:=strings.Fields(l);if len(f)>1&&f[0]==name+":"{v,_:=strconv.Atoi(f[1]);return v}
 }
 return 0
}
// No command lines, environment, URLs or token values in snapshots.
func memoryTop()string{
 type proc struct{name string;size int}
 var ps []proc
 paths,_:=filepath.Glob("/proc/[0-9]*/status")
 for _,p:=range paths{
  s,_:=readTrim(p);fields:=strings.Fields(s)
  if len(fields)>1{ps=append(ps,proc{fields[1],kb(s,"VmRSS")})}
 }
 sort.Slice(ps,func(i,j int)bool{return ps[i].size>ps[j].size})
 if len(ps)>4{ps=ps[:4]}
 var out []string
 for _,p:=range ps{out=append(out,fmt.Sprintf("%s %d MiB",p.name,p.size/1024))}
 return strings.Join(out,", ")
}
type edge map[string]bool
func (d edge) rising(key string,on bool)bool{old:=d[key];d[key]=on;return on&&!old}
func dropping(values []int)bool{
 if len(values)<6||values[0]-values[len(values)-1]<64{return false}
 for i,v:=range values{if i>0&&values[i-1]<v{return false}}
 return true
}
func (m *manager) automationLoop(){
 state:=edge{}
 var seen map[string]bool
 var samples []int
 var restarted,checked,deviceScan,backupScan time.Time
 since:=time.Now()
 failures:=0
 backupDone:=make(chan error,1)
 busy:=false
 for ; ;time.Sleep(10*time.Second){
  a:=loadRules()
  if c:=m.cluster;c!=nil{
   c.mu.Lock();last:=c.lastSync;c.mu.Unlock()
   if last.IsZero(){last=since}
   offline:=time.Since(last)>30*time.Second
   if state.rising("offline",offline)&&a.Peer{event("Seit über 30 Sekunden kein bestätigter Geräteabgleich mit Haus "+otherHouse(m.c.House))}
   if state.rising("online",!offline)&&a.Sync&&time.Since(since)>30*time.Second{event("Verbindung wieder da. Geräteabgleich bestätigt.")}
  }
  if a.DNS{
   if m.cmd(ad+"/dnsprobe",m.c.Gateway.String()+":5354")!=nil{failures++}else{
    if failures>=3{event("DNS wieder erreichbar")};failures=0
   }
   if failures==3{event("Lokaler DNS-Test dreimal fehlgeschlagen")}
   if failures>=3&&a.RestartDNS&&time.Since(restarted)>30*time.Minute&&time.Since(since)>time.Minute{
    stamp,_:=readTrim(base+"/dns-restart");at,_:=strconv.ParseInt(stamp,10,64)
    if time.Now().Unix()-at>=1800&&atomic(base+"/dns-restart",[]byte(strconv.FormatInt(time.Now().Unix(),10)))==nil{
     restarted=time.Now()
     if m.cmd("/etc/init.d/g5tc-adguard","restart")==nil{event("AdGuard-Neustart angefordert")}else{event("AdGuard-Neustart nicht bestätigt")}
    }
   }
  }else{failures=0}
  if time.Since(checked)>=time.Minute{
   checked=time.Now()
   peak:=cpuPeak()
   if state.rising("hot",a.CPU&&peak>=a.MaxC){
    load,_:=readTrim("/proc/loadavg")
    event(fmt.Sprintf("CPU %d °C · Last %s · %s",peak,load,memoryTop()))
   }
   info,_:=readTrim("/proc/meminfo");mb:=kb(info,"MemAvailable")/1024
   if mb>0{
    samples=append(samples,mb);if len(samples)>6{samples=samples[1:]}
    if state.rising("low",a.Memory&&(mb<a.MinMB||dropping(samples))){event(fmt.Sprintf("RAM verfügbar %d MiB · %s",mb,memoryTop()))}
   }
  }
  if !a.Devices{seen=nil}else if time.Since(deviceScan)>time.Minute{
   deviceScan=time.Now()
   if lm,e:=m.leaseMap();e==nil{
    first:=seen==nil
    if first{seen=map[string]bool{}}
    var added []string
    for mac,l:=range lm{
     if !first&&!seen[mac]{added=append(added,l.IP.String()+" · "+mac)}
     seen[mac]=true
    }
    if len(added)>0{sort.Strings(added);if len(added)>6{added=append(added[:6],"…")};event("Neu im DHCP · "+strings.Join(added,", "))}
    if len(seen)>2048{seen=nil}
   }
  }
  select{
  case e:=<-backupDone:
   busy=false
   if e==nil{event("Backup wiederholt und abgeschlossen")}else{event("Backup-Wiederholung fehlgeschlagen")}
  default:
  }
  if a.Backup&&!busy&&time.Since(backupScan)>time.Minute{
   backupScan=time.Now()
   for _,path:=range []string{"/tmp/g5tc-backup-auto.log","/tmp/g5tc-backup.log"}{
    st,e:=os.Stat(path);if e!=nil||st.Size()>65536{continue}
    s,_:=readTrim(path)
    _,lock:=os.Stat("/tmp/g5tc-backup-auto.lock")
    fail:=time.Since(st.ModTime())>=5*time.Minute&&time.Since(st.ModTime())<24*time.Hour&&os.IsNotExist(lock)&&!strings.Contains(s,"Backup completed:")&&s!=""
    if state.rising("backup",fail){event("Letztes Backup ohne Abschlussmeldung")}
    if fail&&a.RetryBackup{
     day:=time.Now().Format("20060102");last,_:=readTrim(base+"/backup-retry")
     if day!=last&&atomic(base+"/backup-retry",[]byte(day))==nil{
      busy=true;event("Wiederhole Backup einmal")
      go func(){backupDone<-exec.Command("/data/g5tc-backup/backup-auto.sh").Run()}()
     }
    }
    break
   }
  }
 }
}
