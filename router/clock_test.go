package main

import (
 "encoding/binary"
 "encoding/json"
 "errors"
 "strings"
 "testing"
 "time"
)
func putNTP(p []byte,t time.Time){
 binary.BigEndian.PutUint32(p,uint32(t.Unix()+ntpEpoch))
 binary.BigEndian.PutUint32(p[4:],uint32(uint64(t.Nanosecond())*(1<<32)/1000000000))
}
func TestIndependentNTP(t *testing.T){
 for _,year:=range []int{2026,2037}{
  now:=time.Date(year,12,22,18,0,0,0,time.UTC)
  req:=make([]byte,48);putNTP(req[40:],now.Add(time.Hour))
  resp:=make([]byte,48);resp[0]=0x24;resp[1]=2
  copy(resp[24:],req[40:]);putNTP(resp[32:],now);putNTP(resp[40:],now.Add(10*time.Millisecond))
  got,e:=parseNTP(resp,req,110*time.Millisecond)
  if e!=nil||clockAbs(got.Sub(now.Add(60*time.Millisecond)))>time.Millisecond{t.Fatal(got,e)}
  for _,i:=range []int{0,1,24,32,40}{
   b:=append([]byte(nil),resp...)
   switch i{case 0:b[0]=0xe4;case 1:b[1]=0;case 24:b[24]^=1;default:for j:=i;j<i+8;j++{b[j]=0}}
   if _,e:=parseNTP(b,req,time.Second);e==nil{t.Fatal("accepted malformed packet",i)}
  }
  if _,e:=parseNTP(resp,req,3*time.Second);e==nil{t.Fatal("slow sample accepted")}
 }
}
func TestIndependentClockConsensus(t *testing.T){
 now:=time.Now()
 ref:=time.Date(2026,12,22,18,0,0,0,time.UTC)
 samples:=[]clockSample{{ref.Add(-2*time.Second),now.Add(-2*time.Second)},{ref.Add(-time.Second),now.Add(-time.Second)},{ref,now}}
 if got,e:=clockConsensus(samples,now);e!=nil||!got.Equal(ref){t.Fatal(got,e)}
 samples[2].utc=ref.Add(time.Hour)
 if _,e:=clockConsensus(samples,now);e==nil{t.Fatal("accepted inconsistent time")}
 if _,e:=clockConsensus(samples[:2],now);e==nil{t.Fatal("accepted missing source")}
 samples[2]=clockSample{ref.Add(-30*time.Second),now.Add(-30*time.Second)}
 if _,e:=clockConsensus(samples,now);e==nil{t.Fatal("accepted old sample")}
}
func TestClockSafetyPolicy(t *testing.T){
 for _,d:=range []time.Duration{-time.Hour,-2*time.Hour,10*time.Second,-20*time.Second,-time.Hour+10*time.Second}{
  if !clockAllowed(d){t.Fatal("rejected",d)}
 }
 for _,d:=range []time.Duration{time.Hour,2*time.Hour,5*time.Minute,-10*time.Hour,-time.Hour+time.Minute}{
  if clockAllowed(d){t.Fatal("unsafe",d)}
 }
 n:=time.Date(2026,12,22,18,0,0,0,time.UTC)
 if !clockWindow(n,n.Add(-time.Hour)){t.Fatal("ordinary window")}
 if clockWindow(n.Add(-13*time.Hour),n.Add(-14*time.Hour)){t.Fatal("backup window")}
 if clockWindow(n.Add(-18*time.Hour),n.Add(-19*time.Hour)){t.Fatal("date boundary")}
 r:=registry{"x":{PauseUntil:n.Add(-30*time.Minute).Unix()}}
 if !clockHasPause(r,n,n.Add(-time.Hour)){t.Fatal("resurrected pause")}
 if clockHasPause(r,n,n.Add(-time.Minute)){t.Fatal("expired pause")}
}
func TestClockLegacyWire(t *testing.T){
 b,_:=json.Marshal(maintenance{})
 if strings.Contains(string(b),"Clock"){t.Fatal("legacy inspect changed")}
 b,_=json.Marshal(maintenance{Clock:&clockView{Enabled:true}})
 if !strings.Contains(string(b),"Clock"){t.Fatal("missing explicit clock details")}
}

func TestClockQuorumAfterNITZBoot(t *testing.T){
 now:=time.Now()
 ref:=now.Add(-3598*time.Second).UTC()
 reading:=func(offset,age time.Duration)sourceReading{
  return sourceReading{sample:clockSample{ref.Add(offset-age),now.Add(-age)}}
 }
 primary:=reading(0,2*time.Second)
 missing:=sourceReading{err:errors.New("unavailable")}
 good:=reading(0,time.Second)
 stale:=reading(-9*time.Second,0)
 cases:=[]struct{
  name string
  ntp sourceReading
  readings []sourceReading
  want bool
 }{
  {"frozen GitHub",primary,[]sourceReading{good,good,missing,stale},true},
  {"backup pair",primary,[]sourceReading{missing,good,good,stale},true},
  {"GitHub fallback",primary,[]sourceReading{good,missing,missing,good},true},
  {"only Microsoft group",primary,[]sourceReading{missing,missing,good,good},false},
  {"only one HTTPS",primary,[]sourceReading{good,missing,missing,missing},false},
  {"missing NTP",missing,[]sourceReading{good,good,good,good},false},
  {"outlying NTP",stale,[]sourceReading{good,good,good,good},false},
  {"exact boundary",primary,[]sourceReading{good,reading(3*time.Second,0),missing,missing},true},
  {"outside boundary",primary,[]sourceReading{good,reading(3*time.Second+1,0),missing,missing},false},
  {"inconsistent pair",primary,[]sourceReading{reading(-2*time.Second,0),reading(2*time.Second,0),missing,missing},false},
  {"expired corroboration",primary,[]sourceReading{good,reading(0,26*time.Second),missing,stale},false},
  {"expired NTP",reading(0,26*time.Second),[]sourceReading{good,good,good,good},false},
 }
 for _,tc:=range cases{
  t.Run(tc.name,func(t *testing.T){
   target,detail,err:=selectClock(tc.ntp,tc.readings,now)
   if (err==nil)!=tc.want{t.Fatal(detail,err)}
   if !tc.want&&!target.utc.IsZero(){t.Fatal("target on failure")}
   if tc.want&&(target!=primary.sample||!target.at(now).Equal(ref)||!clockAllowed(target.at(now).Sub(now))){t.Fatal(target)}
   if tc.name=="frozen GitHub"&&(!strings.Contains(detail,"GitHub -9.0 s")||!strings.Contains(detail,"Google + Cloudflare")){t.Fatal(detail)}
  })
 }
}

func TestClockParallelCollection(t *testing.T){
 n:=len(clockOrigins)+1
 started:=make(chan string,n)
 release:=make(chan struct{})
 defer func(){if release!=nil{close(release)}}()
 barrier:=release
 ready:=make(chan bool,1)
 sample:=func(url string)(clockSample,error){
  started<-url
  <-barrier
  return clockSample{utc:time.Unix(int64(len(url)),0)},nil
 }
 go func(){
  ntp,readings:=collectClock(func()(clockSample,error){return sample("ntp")},sample)
  ok:=ntp.sample.utc.Unix()==3&&len(readings)==len(clockOrigins)
  for i,r:=range readings{ok=ok&&r.sample.utc.Unix()==int64(len(clockOrigins[i].url))}
  ready<-ok
 }()
 deadline:=time.After(5*time.Second)
 seen:=map[string]bool{}
 for i:=0;i<n;i++{
  select{
  case url:=<-started:
   if seen[url]{t.Fatal("duplicate source",url)}
   seen[url]=true
  case <-deadline:t.Fatal("not all sources started in parallel")
  }
 }
 close(release)
 release=nil
 select{
 case ok:=<-ready:if !ok{t.Fatal("source mismatch")}
 case <-deadline:t.Fatal("collection did not finish")
 }
}
