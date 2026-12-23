package main

import (
 "encoding/json"
 "strconv"
 "strings"
)

// Source precedence: direct signal, station average, then alternate APIs.
// Neither quality percentages nor 0/-1 driver sentinels are dBm readings.
func dbm(s string)string{
 n,e:=strconv.Atoi(s)
 if e!=nil||n < -120||n > -2{return ""}
 return strconv.Itoa(n)+" dBm"
}
func radioInterface(s string)bool{return len(s)>0&&len(s)<=15&&s[0]!='-'&&cleanHostname(s)==s}
type stationMap map[string][2]string
func (d stationMap)record(mac,link,signal string){
 if mac==""||!radioInterface(link){return}
 if old,ok:=d[mac];ok&&old[1]!=""{return}
 d[mac]=[2]string{link,signal}
}
func (d stationMap)iwDump(name,dump string,counts map[string]volume){
 mac,instant,average:="","",""
 var tx,rx int64
 flush:=func(){
  if mac==""{return}
  if instant==""{instant=average}
  d.record(mac,name,instant)
  if tx>=0&&rx>=0{counts[mac]=volume{tx,rx}}
 }
 for _,line:=range strings.Split(dump,"\n"){
  f:=strings.Fields(line);if len(f)<2{continue}
  if f[0]=="Station"{flush();mac=normalizeMAC(f[1]);instant="";average="";rx=-1;tx=-1;continue}
  if mac==""{continue}
  if f[0]=="signal:"{instant=dbm(f[1])}
  if len(f)<3{continue}
  if f[0]=="signal"&&f[1]=="avg:"{average=dbm(f[2])}
  if f[1]=="bytes:"{
   n,e:=strconv.ParseInt(f[2],10,64);if e!=nil||n<0{continue}
   if f[0]=="tx"{tx=n}else if f[0]=="rx"{rx=n}
  }
 }
 flush()
}
type stationStats struct{
 MAC string
 Signal,SignalAvg int
 RX,TX struct{Bytes *int64}
}
func (d stationMap)apiDump(iface,raw string,counts map[string]volume){
 var x struct{Results []stationStats;Clients map[string]stationStats}
 if json.Unmarshal([]byte(raw),&x)!=nil{return}
 add:=func(key string,v stationStats){
  mac:=normalizeMAC(key);if mac==""{return}
  sig:=dbm(strconv.Itoa(v.Signal))
  if sig==""{sig=dbm(strconv.Itoa(v.SignalAvg))}
  d.record(mac,iface,sig)
  if _,ok:=counts[mac];!ok&&v.TX.Bytes!=nil&&v.RX.Bytes!=nil&&*v.TX.Bytes>=0&&*v.RX.Bytes>=0{
   counts[mac]=volume{*v.TX.Bytes,*v.RX.Bytes}
  }
 }
 for _,v:=range x.Results{add(v.MAC,v)}
 for key,v:=range x.Clients{add(key,v)}
}
func (d stationMap)cliDump(iface,raw string){
 for _,line:=range strings.Split(raw,"\n"){
  f:=strings.Fields(line)
  if len(f)>=3&&f[2]=="dBm"{d.record(normalizeMAC(f[0]),iface,dbm(f[1]))}
 }
}
func stations(m *manager,counts map[string]volume)stationMap{
 d:=stationMap{}
 links:=map[string]bool{}
 add:=func(s string){if radioInterface(s)&&len(links)<12{links[s]=true}}
 raw,_:=m.run("iw","dev")
 for _,line:=range strings.Split(raw,"\n"){
  f:=strings.Fields(line);if len(f)!=2||f[0]!="Interface"||!radioInterface(f[1]){continue}
  add(f[1])
  if dump,e:=m.run("iw","dev",f[1],"station","dump");e==nil{d.iwDump(f[1],dump,counts)}
 }
 services,_:=m.run("ubus","list","hostapd.*")
 host:=map[string]bool{}
 for _,s:=range strings.Fields(services){
  if name,ok:=strings.CutPrefix(s,"hostapd.");ok&&radioInterface(name){host[name]=true;add(name)}
 }
 var dev struct{Devices []string}
 if reply,e:=m.run("ubus","call","iwinfo","devices");e==nil&&json.Unmarshal([]byte(reply),&dev)==nil{
  for _,s:=range dev.Devices{add(s)}
 }
 if len(links)==0{
  raw,_=m.run("iwinfo")
  for _,line:=range strings.Split(raw,"\n"){
   f:=strings.Fields(line);if len(f)>=2&&f[1]=="ESSID:"{add(f[0])}
  }
 }
 for name:=range links{
  missing:=func()bool{
   found:=false
   for _,v:=range d{if v[0]==name{if v[1]==""{return true};found=true}}
   return !found
  }
  if !missing(){continue}
  args,_:=json.Marshal(map[string]string{"device":name})
  if raw,e:=m.run("ubus","call","iwinfo","assoclist",string(args));e==nil{d.apiDump(name,raw,counts)}
  if missing()&&host[name]{
   if raw,e:=m.run("ubus","call","hostapd."+name,"get_clients");e==nil{d.apiDump(name,raw,counts)}
  }
  if missing(){
   if raw,e:=m.run("iwinfo",name,"assoclist");e==nil{d.cliDump(name,raw)}
  }
 }
 return d
}
