package main

// Independent, opt-in UTC correction. Never changes the vendor's NITZ flags,
// time services or timezone. A public NTP sample alone is not trusted to set
// the clock: two separately authenticated HTTPS origins must corroborate it.
import (
 "bytes"
 "context"
 "crypto/rand"
 "crypto/tls"
 "encoding/binary"
 "encoding/hex"
 "errors"
 "fmt"
 "net"
 "net/http"
 "os"
 "strings"
 "syscall"
 "time"
)

const clockFlag=base+"/clock.enabled"
const ntpEpoch=2208988800
type clockView struct {
 Enabled bool
 State,Detail string
 OffsetMs int64
 Measured bool
}
type clockSample struct { utc, received time.Time }
func (s clockSample) at(now time.Time)time.Time{return s.utc.Add(now.Sub(s.received))}
func clockAbs(d time.Duration)time.Duration{if d<0{return -d};return d}
func clockEnabled(h string)bool{
 f,e:=os.Lstat(clockFlag)
 if e!=nil||!f.Mode().IsRegular()||f.Mode().Perm()&0022!=0{return false}
 v,e:=readTrim(clockFlag);return e==nil&&validHouse(h)&&v==h
}
func (m *manager) clockControl(enable bool)error{
 m.clockMu.Lock();defer m.clockMu.Unlock()
 if site,e:=readTrim(ad+"/site");e!=nil||site!=m.c.House||!validHouse(site){return errors.New("Standort stimmt nicht überein")}
 if enable{
  if clockEnabled(m.c.House){return nil}
  if e:=atomic(clockFlag,[]byte(m.c.House+"\n"));e!=nil{return e}
  m.clockState=clockView{Enabled:true,State:"waiting",Detail:"Warte auf unabhängigen Zeitvergleich"}
 }else{
  if e:=os.Remove(clockFlag);e!=nil&&!os.IsNotExist(e){return e}
  m.clockState=clockView{}
 }
 return nil
}
func (m *manager) clockStatus()clockView{
 m.clockMu.Lock();defer m.clockMu.Unlock()
 if !clockEnabled(m.c.House){return clockView{State:"disabled",Detail:"Automatische Korrektur ausgeschaltet"}}
 v:=m.clockState;v.Enabled=true
 if v.State==""{v.State="waiting";v.Detail="Warte auf unabhängigen Zeitvergleich"}
 return v
}
func ntpTime(p []byte)(time.Time,error){
 if len(p)!=8||bytes.Equal(p,make([]byte,8)){return time.Time{},errors.New("NTP-Zeit fehlt")}
 sec:=int64(binary.BigEndian.Uint32(p[:4]))-ntpEpoch
 // Resolve the 2036 era rollover within our deliberately bounded service life.
 if sec<0{sec+=1<<32}
 t:=time.Unix(sec,int64((uint64(binary.BigEndian.Uint32(p[4:]))*1000000000)>>32)).UTC()
 if t.Year()<2020||t.Year()>2099{return time.Time{},errors.New("NTP-Zeit außerhalb des Bereichs")}
 return t,nil
}
func parseNTP(reply,request []byte,rtt time.Duration)(time.Time,error){
 bad:=errors.New("NTP-Antwort ungültig")
 if len(reply)<48||len(request)!=48||rtt<0||rtt>2*time.Second||
  reply[0]>>6==3||(reply[0]>>3&7)<3||(reply[0]>>3&7)>4||reply[0]&7!=4||
  reply[1]==0||reply[1]>15||!bytes.Equal(reply[24:32],request[40:48])||
  binary.BigEndian.Uint32(reply[8:12])>10*65536{return time.Time{},bad}
 receive,e:=ntpTime(reply[32:40]);if e!=nil{return time.Time{},bad}
 transmit,e:=ntpTime(reply[40:48]);if e!=nil{return time.Time{},bad}
 processing:=transmit.Sub(receive)
 if processing<0||processing>rtt+10*time.Millisecond{return time.Time{},bad}
 delay:=rtt-processing;if delay<0{delay=0}
 return transmit.Add(delay/2),nil
}
func sampleNTP()(clockSample,error){
 var s clockSample
 ctx,cancel:=context.WithTimeout(context.Background(),4*time.Second);defer cancel()
 conn,e:=(&net.Dialer{}).DialContext(ctx,"udp4","pool.ntp.org:123");if e!=nil{return s,e}
 defer conn.Close()
 if e=conn.SetDeadline(time.Now().Add(2*time.Second));e!=nil{return s,e}
 req:=make([]byte,48);req[0]=0x23
 binary.BigEndian.PutUint32(req[40:44],uint32(time.Now().Unix()+ntpEpoch))
 if _,e=rand.Read(req[44:48]);e!=nil{return s,e}
 start:=time.Now()
 if _,e=conn.Write(req);e!=nil{return s,e}
 buf:=make([]byte,512);n,e:=conn.Read(buf);end:=time.Now();if e!=nil{return s,e}
 utc,e:=parseNTP(buf[:n],req,end.Sub(start))
 return clockSample{utc,end},e
}
func sampleHTTPS(url string)(clockSample,error){
 var s clockSample
 nonce:=make([]byte,16);if _,e:=rand.Read(nonce);e!=nil{return s,e}
 transport:=&http.Transport{TLSClientConfig:&tls.Config{MinVersion:tls.VersionTLS12},DisableKeepAlives:true}
 defer transport.CloseIdleConnections()
 client:=http.Client{Transport:transport,Timeout:5*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return errors.New("Zeitquelle hat umgeleitet")}}
 req,e:=http.NewRequest("GET",url+"?g5tc_clock="+hex.EncodeToString(nonce),nil);if e!=nil{return s,e}
 req.Header.Set("Cache-Control","no-cache, no-store")
 start:=time.Now();r,e:=client.Do(req);end:=time.Now();if e!=nil{return s,e}
 defer r.Body.Close()
 if r.StatusCode<200||r.StatusCode>=300||end.Sub(start)>3*time.Second||r.TLS==nil{return s,errors.New("HTTPS-Zeitquelle nicht verfügbar")}
 if age:=strings.TrimSpace(r.Header.Get("Age"));age!=""&&age!="0"{return s,errors.New("Gecachte Zeitantwort")}
 d,e:=http.ParseTime(r.Header.Get("Date"))
 if e!=nil||d.Year()<2020||d.Year()>2099{return s,errors.New("HTTPS-Zeit fehlt")}
 return clockSample{d.Add(end.Sub(start)/2),end},nil
}
func clockConsensus(samples []clockSample,now time.Time)(time.Time,error){
 if len(samples)!=3{return time.Time{},errors.New("Drei Zeitquellen erforderlich")}
 var times [3]time.Time
 for i,s:=range samples{
  if !freshClock(s,now){return time.Time{},errors.New("Zeitmessung veraltet")}
  times[i]=s.at(now)
 }
 for i:=range times{for j:=i+1;j<len(times);j++{if clockAbs(times[i].Sub(times[j]))>3*time.Second{return time.Time{},errors.New("Zeitquellen widersprechen sich")}}}
 return times[0],nil // highest resolution: NTP, corroborated by TLS
}
// GitHub and Microsoft share an operator group and cannot form a pair.
type clockOrigin struct { name, group, url string }
var clockOrigins = [...]clockOrigin{
 {"Google","google","https://www.google.com/generate_204"},
 {"Cloudflare","cloudflare","https://www.cloudflare.com/cdn-cgi/trace"},
 {"Microsoft","microsoft","https://login.microsoftonline.com/common/v2.0/.well-known/openid-configuration"},
 {"GitHub","microsoft","https://github.com/"},
}

type sourceReading struct {
 sample clockSample
 err error
}

// All calls have independent, bounded deadlines. Channels preserve the
// source identity regardless of completion order.
func collectClock(ntp func()(clockSample,error),https func(string)(clockSample,error))(sourceReading,[]sourceReading){
 primary:=make(chan sourceReading,1)
 go func(){
  s,e:=ntp()
  primary<-sourceReading{s,e}
 }()
 pending:=make([]chan sourceReading,len(clockOrigins))
 for i,origin:=range clockOrigins{
  ch:=make(chan sourceReading,1)
  pending[i]=ch
  go func(url string,out chan<- sourceReading){
   s,e:=https(url)
   out<-sourceReading{s,e}
  }(origin.url,ch)
 }
 readings:=make([]sourceReading,len(pending))
 for i,ch:=range pending{readings[i]=<-ch}
 return <-primary,readings
}

func freshClock(s clockSample,now time.Time)bool{
 age:=now.Sub(s.received)
 return !s.utc.IsZero()&&!s.received.IsZero()&&age>=0&&age<=25*time.Second
}

// NTP is mandatory. Require a mutually consistent triple at one instant,
// never average outliers or count two endpoints of the same operator.
func selectClock(primary sourceReading,readings []sourceReading,now time.Time)(clockSample,string,error){
 if primary.err!=nil||!freshClock(primary.sample,now){
  return clockSample{},"",errors.New("NTP-Anfrage fehlgeschlagen oder veraltet")
 }
 if len(readings)!=len(clockOrigins){return clockSample{},"",errors.New("Zeitvergleich unvollständig")}
 ref:=primary.sample.at(now)
 var details []string
 var chosen string
 for i,r:=range readings{
  origin:=clockOrigins[i]
  if r.err!=nil||!freshClock(r.sample,now){
   details=append(details,origin.name+" fehlt")
   continue
  }
  delta:=r.sample.at(now).Sub(ref)
  details=append(details,fmt.Sprintf("%s %+.1f s",origin.name,delta.Seconds()))
  if chosen!=""{continue}
  for j,other:=range readings[:i]{
   if other.err!=nil||clockOrigins[j].group==origin.group{continue}
   if _,e:=clockConsensus([]clockSample{primary.sample,other.sample,r.sample},now);e==nil{
    chosen=clockOrigins[j].name+" + "+origin.name
    break
   }
  }
 }
 report:="Abweichung zu NTP: "+strings.Join(details,", ")
 if chosen==""{return clockSample{},report,errors.New("Keine zwei unabhängigen HTTPS-Bestätigungen")}
 // Keep the original receipt time for the final age check under lock.
 return primary.sample,chosen+" · "+report,nil
}

func clockTarget()(clockSample,string,error){
 primary,readings:=collectClock(sampleNTP,sampleHTTPS)
 return selectClock(primary,readings,time.Now())
}
// Allow seconds-scale adjustments, or the observed Austrian NITZ offset.
// Never repair an arbitrary bad date, or jump forward by hours.
func clockAllowed(delta time.Duration)bool{
 if clockAbs(delta)<=30*time.Second{return true}
 return clockAbs(delta+time.Hour)<=15*time.Second||clockAbs(delta+2*time.Hour)<=15*time.Second
}
func clockWindow(a,b time.Time)bool{
 // Do not jump across a date boundary or through a scheduled backup window.
 for _,loc:=range []*time.Location{time.UTC,time.Local}{
  x,y:=a.In(loc),b.In(loc)
  if x.Format("20060102")!=y.Format("20060102"){return false}
  lo,hi:=x.Hour()*60+x.Minute(),y.Hour()*60+y.Minute()
  if lo>hi{lo,hi=hi,lo}
  if lo<=5*60&&hi>=3*60{return false}
 }
 return true
}
func clockHasPause(records registry,a,b time.Time)bool{
 earliest:=a;if b.Before(a){earliest=b}
 for _,r:=range records{if r.PauseUntil>earliest.Unix(){return true}}
 return false
}
// Hold the existing OTA flock and backup mkdir lock through the short clock
// step. Keep registry edits and projection out of the same instant.
func (m *manager) correctClock(sample clockSample,lastStep *time.Time)clockView{
 m.clockMu.Lock();defer m.clockMu.Unlock()
 if !clockEnabled(m.c.House){return clockView{State:"disabled",Detail:"Automatische Korrektur ausgeschaltet"}}
 v:=clockView{Enabled:true,Measured:true}
 deferState:=func(detail string)clockView{v.State="deferred";v.Detail=detail;return v}
 n:=time.Now();target:=sample.at(n);delta:=target.Sub(n);v.OffsetMs=-delta.Milliseconds()
 if clockAbs(delta)<=5*time.Second{v.State="ok";v.Detail="UTC bestätigt";return v}
 if !clockAllowed(delta){v.State="blocked";v.Detail="Unplausible Zeitabweichung · keine Korrektur";return v}
 if !lastStep.IsZero()&&time.Since(*lastStep)<30*time.Minute{return deferState("Korrektursperre nach letztem Zeitsprung")}
 if !backupMu.TryLock(){return deferState("Backup-Wartung läuft")}
 defer backupMu.Unlock()
 if backupBusy()||!maintenanceWindow(n)||!clockWindow(n,target){return deferState("Backup- oder Wartungszeitfenster")}
 ota,e:=takeUpdateLock();if e!=nil{return deferState("OTA-Update läuft")}
 defer ota.Close()
 if _,e=os.Lstat(otaRescue);!os.IsNotExist(e){return deferState("OTA-Wiederherstellung ausstehend")}
 if e=os.Mkdir(backupLock,0700);e!=nil{return deferState("Backup gesperrt")}
 defer os.Remove(backupLock)
 m.mu.Lock();defer m.mu.Unlock()
 if c:=m.cluster;c!=nil{
  c.mu.Lock();defer c.mu.Unlock()
  if c.db==nil||clockHasPause(c.records,n,target){return deferState("Geräteabgleich oder Schutzpause aktiv")}
 }else if len(m.paused)>0{return deferState("Schutzpause aktiv")}
 // Recheck immediately before the syscall; do not act on a stale sample.
 n=time.Now();target=sample.at(n);delta=target.Sub(n);v.OffsetMs=-delta.Milliseconds()
 if n.Sub(sample.received)>25*time.Second||!clockAllowed(delta)||!clockWindow(n,target){return deferState("Zeitmessung wiederholen")}
 if clockAbs(delta)<=5*time.Second{v.State="ok";v.Detail="UTC bestätigt";return v}
 if site,e:=readTrim(ad+"/site");e!=nil||site!=m.c.House{return deferState("Standort stimmt nicht überein")}
 *lastStep=n
 tv:=syscall.NsecToTimeval(target.UnixNano())
 if e=syscall.Settimeofday(&tv);e!=nil{v.State="failed";v.Detail="Systemzeit konnte nicht gesetzt werden";return v}
 now:=time.Now();v.OffsetMs=now.Sub(sample.at(now)).Milliseconds()
 if clockAbs(time.Duration(v.OffsetMs)*time.Millisecond)>3*time.Second{v.State="failed";v.Detail="Zeitkorrektur nicht bestätigt";return v}
 v.State="corrected";v.Detail=fmt.Sprintf("UTC korrigiert (%+d s)",delta/time.Second)
 return v
}
func (m *manager) clockLoop(){
 started:=time.Now()
 var lastCheck,lastStep time.Time
 lastState:=""
 interval:=time.Duration(0)
 for ; ;time.Sleep(10*time.Second){
  if !clockEnabled(m.c.House){lastCheck=time.Time{};lastState="";continue}
  if time.Since(started)<90*time.Second||(!lastCheck.IsZero()&&time.Since(lastCheck)<interval){continue}
  lastCheck=time.Now()
  target,report,e:=clockTarget()
  v:=clockView{Enabled:true,State:"failed"}
  if e!=nil{v.Detail=e.Error()}else{v=m.correctClock(target,&lastStep)}
  if report!=""&&v.State!="disabled"{v.Detail+=" · "+report}
  m.clockMu.Lock()
  enabled:=clockEnabled(m.c.House)
  if enabled{m.clockState=v}
  m.clockMu.Unlock()
  if !enabled{continue}
  interval=2*time.Minute
  switch v.State{
  case "ok":interval=15*time.Minute
   if lastState=="failed"||lastState=="blocked"{event("UTC-Zeitprüfung wieder erfolgreich · "+v.Detail)}
  case "corrected":event(v.Detail)
  case "failed","blocked":if lastState!=v.State{event("UTC-Zeitprüfung · "+v.Detail)}
  case "deferred":if lastState!=v.State&&v.Measured&&clockAbs(time.Duration(v.OffsetMs)*time.Millisecond)>time.Minute{event("UTC-Korrektur verschoben · "+v.Detail)}
  }
  lastState=v.State
 }
}
