package main

// One-way metrics. The sender runs outside the manager so that a stalled
// API does not also stall the local Watch process. No remote file paths.
import (
    "bytes"
    "encoding/json"
    "errors"
    "fmt"
    "io"
    "net/http"
    "os"
    "path/filepath"
    "regexp"
    "strconv"
    "strings"
    "sync"
    "syscall"
    "time"
)

const diagDir="/data/g5tc-diag"
const diagBatch=16
const diagSize=6<<20
var diagLock sync.Mutex
var badMetrics=errors.New("invalid or missing Watch data")

// Exact Watch format only. Free text, DNS payloads, client IDs, addresses,
// tokens and raw kernel lines cannot pass through an open-ended field.
var metricLine=regexp.MustCompile(
    `^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z house=1 slot=([0-9]{10})`+
    ` up=[0-9]+ load=[0-9.]+/[0-9.]+ tasks=[0-9]+/[0-9]+ mem=[0-9]+/[0-9]+/[0-9]+ ct=[0-9-]+/[0-9-]+`+
    ` lan=[01-] ts=[0-9-]+ tcp=(?:(?:2222|9443|9444|9445),){0,4}`+
    ` HM=[0-9/-]+ AG=[0-9/-]+ TS=[0-9/-]+ wan=(?:ok|fail|na) peer=(?:ok|fail|na)`+
    ` net=[0-9/-]+ tz0=[0-9-]+ cpu=[0-9]+/[0-9]+ src=(?:v3|local) checked=[0-9]{10} via=(?:ok|fail|na) dns=(?:ok|fail|na)`+
    ` kernel=(?:none|na|(?:oom|ct_full|netdev|lockup|modem|alloc|thermal)@[0-9.?]+)$`)

func metricSlot(line string)int64{
    if len(line)>768{return 0}
    parts:=metricLine.FindStringSubmatch(line);if parts==nil{return 0}
    t,_:=strconv.ParseInt(parts[1],10,64)
    if t%60!=0{return 0};return t
}
func diagTail(file string)([]string,error){
    fi,e:=os.Lstat(file)
    if os.IsNotExist(e){return nil,nil}
    if e!=nil||!fi.Mode().IsRegular(){return nil,badMetrics}
    f,e:=os.Open(file);if e!=nil{return nil,e};defer f.Close()
    pos:=fi.Size()-32768;if pos<0{pos=0}
    data,e:=io.ReadAll(io.NewSectionReader(f,pos,32768));if e!=nil{return nil,e}
    lines:=strings.Split(string(data),"\n")
    return lines[:len(lines)-1],nil
}
func pendingMetrics(dir string,after,now int64)([]string,error){
    var out []string
    for _,name:=range []string{"watch.prev","watch.log"}{
        lines,e:=diagTail(filepath.Join(dir,name));if e!=nil{return nil,e}
        for _,line:=range lines{
            slot:=metricSlot(line)
            if slot>after&&slot>=now-3600&&slot<=now+120{
                out=append(out,line);after=slot
            }
        }
    }
    if len(out)>diagBatch{out=out[len(out)-diagBatch:]}
    return out,nil
}
// Within one boot, uptime orders samples even across repeated wall minutes.
func metricUp(line string)int64{
    if metricSlot(line)==0{return -1}
    f:=strings.Fields(line)
    up,e:=strconv.ParseInt(strings.TrimPrefix(f[3],"up="),10,64)
    if e!=nil{return -1};return up
}
func pendingByUptime(dir string,after,now,uptime int64)([]string,error){
    var out []string
    for _,name:=range []string{"watch.prev","watch.log"}{
        lines,e:=diagTail(filepath.Join(dir,name));if e!=nil{return nil,e}
        for _,line:=range lines{
            if strings.HasPrefix(line,"# Watch start "){out=nil;continue}
            slot:=metricSlot(line)
            if slot==0||slot<now-3900||slot>now+120{continue}
            u:=metricUp(line)
            if u<=after||u>uptime+5||u<uptime-3900{continue}
            if len(out)>0&&u<=metricUp(out[len(out)-1]){continue}
            out=append(out,line)
        }
    }
    if len(out)>diagBatch{out=out[len(out)-diagBatch:]}
    return out,nil
}
func saveMetrics(dir string,lines []string,now int64,limit int64)(string,error){
    return saveOrdered(dir,lines,now,limit,"")
}
func saveOrdered(dir string,lines []string,now,limit int64,boot string)(string,error){
    if len(lines)<1||len(lines)>diagBatch{return "",badMetrics}
    if boot!=""&&!validToken(boot){return "",badMetrics}
    key:=metricSlot
    if boot!=""{key=metricUp}
    last:=int64(-1)
    for _,line:=range lines{
        slot:=metricSlot(line)
        if slot==0||key(line)<=last||slot<now-3900||slot>now+300{return "",badMetrics}
        last=key(line)
    }
    diagLock.Lock();defer diagLock.Unlock()
    if err:=os.MkdirAll(dir,0700);err!=nil{return "",err}
    if fi,e:=os.Lstat(dir);e!=nil||!fi.IsDir()||fi.Mode().Perm()&0022!=0{return "",badMetrics}
    dst:=filepath.Join(dir,"house1.log")
    prev:=filepath.Join(dir,"house1.prev")
    // Recover a partial final write before a retry. The sender keeps its
    // unacknowledged samples and the receiver deduplicates by UTC minute.
    var size,cursor int64
    if fi,e:=os.Lstat(dst);e==nil{
        if !fi.Mode().IsRegular(){return "",badMetrics}
        size=fi.Size()
        if size>0{
            f,e:=os.Open(dst);if e!=nil{return "",e}
            n:=size;if n>1024{n=1024}
            buf,e:=io.ReadAll(io.NewSectionReader(f,size-n,n));f.Close();if e!=nil{return "",e}
            cut:=bytes.LastIndexByte(buf,'\n')+1
            if cut==0&&size>1024{return "",badMetrics}
            if int64(cut)<n{
                size-=n-int64(cut)
                if e=os.Truncate(dst,size);e!=nil{return "",e}
            }
        }
    }else if !os.IsNotExist(e){return "",e}
    path:=dst;if size==0{path=prev}
    saved,e:=diagTail(path);if e!=nil{return "",e}
    cursor=-1
    var prevLine,prevBoot,suffix string
    if boot!=""{suffix=" boot="+boot}
    if len(saved)>0{
        prevLine,prevBoot,_=strings.Cut(saved[len(saved)-1]," boot=")
        if metricSlot(prevLine)==0||(prevBoot!=""&&!validToken(prevBoot)){return "",badMetrics}
        if boot==""||boot==prevBoot||prevBoot==""{
            cursor=key(prevLine)
            // First v2 sample after a reboot with only a legacy cursor.
            if boot!=""&&prevBoot==""&&cursor>last&&metricSlot(prevLine)<metricSlot(lines[len(lines)-1]){cursor=-1}
        }
    }
    var payload strings.Builder
    for _,line:=range lines{if key(line)>cursor{payload.WriteString(line+suffix+"\n")}}
    ack:=digest(lines[len(lines)-1])
    if cursor>last{return "",badMetrics}
    if payload.Len()==0{
        if prevLine!=lines[len(lines)-1]{return "",badMetrics}
        f,e:=os.Open(path);if e!=nil{return "",e};defer f.Close()
        return ack,f.Sync()
    }
    var fs syscall.Statfs_t
    if syscall.Statfs(dir,&fs)!=nil||fs.Bavail*uint64(fs.Bsize)<32<<20{return "",errors.New("low disk space")}
    if size>0&&size+int64(payload.Len())>limit{if e=os.Rename(dst,prev);e!=nil{return "",e}}
    f,e:=os.OpenFile(dst,os.O_CREATE|os.O_WRONLY|os.O_APPEND|syscall.O_NOFOLLOW,0600);if e!=nil{return "",e}
    if _,e=f.WriteString(payload.String());e==nil{e=f.Sync()}
    closeErr:=f.Close();if e!=nil{return "",e};if closeErr!=nil{return "",closeErr}
    return ack,nil
}
func (m *manager) receiveDiagnostics(w http.ResponseWriter,lines []string){
    if m.cluster.house!="2"||m.c.House!="2"{jsonOut(w,403,peerReply{Error:"wrong diagnostic destination"});return}
    ack,e:=saveMetrics(diagDir,lines,time.Now().Unix(),diagSize)
    if e!=nil{jsonOut(w,409,peerReply{Error:"diagnostic write rejected"});return}
    jsonOut(w,200,peerReply{Ack:ack})
}
func (m *manager) receiveOrdered(w http.ResponseWriter,lines []string){
    if m.c.House!="2"||m.cluster.house!="2"||len(lines)<3||!validToken(lines[0]){
        problem(w,400,"invalid diagnostic header");return
    }
    // A peer may correct its clock before this router. Validate sample
    // freshness against the authenticated sender's bounded reference time.
    sent,e:=strconv.ParseInt(lines[1],10,64);now:=time.Now().Unix()
    if e!=nil||sent<now-10800||sent>now+10800{problem(w,409,"diagnostic time rejected");return}
    ack,e:=saveOrdered(diagDir,lines[2:],sent,diagSize,lines[0])
    if e!=nil{problem(w,409,"diagnostic write rejected");return}
    jsonOut(w,200,peerReply{Ack:ack})
}
func forwardDiagnostics()error{
    h,e:=readTrim(ad+"/site");if e!=nil||h!="1"{return errors.New("sender requires House 1")}
    raw,e:=os.ReadFile(base+"/peer.json");var p peerConfig
    if e!=nil||json.Unmarshal(raw,&p)!=nil||!p.valid(){return errors.New("invalid peer configuration")}
    if !forwardingEnabled(){return errors.New("sender disabled")}
    lk,e:=senderLock();if e!=nil{return e};defer lk.Close()
    if e=startWatch();e!=nil{return errors.New("Watch unavailable")}
    c:=cluster{cfg:p,house:h}
    var after int64
    seenUp:=int64(-1)
    boot:=digest("diag-v2:"+bootID)
    for forwardingEnabled(){
        if _,e=os.Stat("/tmp/g5tc-watch-h1.lock");os.IsNotExist(e){return errors.New("Watch has stopped")}
        now:=time.Now().Unix()
        lines,err:=pendingByUptime(diagDir,seenUp,now,uptimeMs()/1000)
        if err!=nil{return badMetrics}
        if len(lines)>0{
            last:=lines[len(lines)-1]
            header:=[]string{boot,strconv.FormatInt(now,10)}
            r,e:=c.call(peerRequest{Op:"diag-v2",Diag:append(header,lines...)},8*time.Second)
            if e!=nil&&strings.Contains(e.Error(),"unsupported peer operation"){
                r,e=c.call(peerRequest{Op:"diag-v1",Diag:lines},8*time.Second)
            }
            status:="retry"
            if e==nil&&r.Ack==digest(last){after=metricSlot(last);seenUp=metricUp(last);status="confirmed"}
            msg:=fmt.Sprintf("%s %s sent=%d confirmed=%d\n",time.Now().UTC().Format(time.RFC3339),status,metricSlot(last),after)
            _=atomic("/tmp/g5tc-forward.status",[]byte(msg))
            if status=="retry"{time.Sleep(20*time.Second)}
        }
        time.Sleep(10*time.Second)
    }
    return nil
}
