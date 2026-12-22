package main

import (
 "encoding/binary"
 "encoding/json"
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
