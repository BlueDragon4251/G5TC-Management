package main
import "testing"

func TestStationSources(t *testing.T){
 mac:="02:03:04:05:06:07"
 d:=stationMap{};bytes:=map[string]volume{}
 d.iwDump("wlan0","Station "+mac+" (on wlan0)\n signal: 0 dBm\n signal avg: -59 [-61,-59] dBm\n tx bytes: 42\n rx bytes: 18",bytes)
 if d[mac][1]!="-59 dBm"||bytes[mac]!=(volume{42,18}){t.Fatal(d,bytes)}
 d.apiDump("wifi1",`{"clients":{"02:03:04:05:06:07":{"signal":-90},"02:03:04:05:06:08":{"signal":-64}}}`,bytes)
 if d[mac][1]!="-59 dBm"||d["02:03:04:05:06:08"][1]!="-64 dBm"{t.Fatal(d)}
 d.apiDump("wifi1",`{"results":[{"mac":"02:03:04:05:06:09","signal":0,"rx":{"bytes":29},"tx":{"bytes":11}}]}`,bytes)
 other:="02:03:04:05:06:09"
 if d[other][1]!=""||bytes[other]!=(volume{11,29}){t.Fatal(d)}
 d.cliDump("wifi1",other+"   -71 dBm / -95 dBm")
 if d[other][1]!="-71 dBm"{t.Fatal(d)}
 for _,v:=range []string{"-1","0","42","-127","-273000","?"}{if dbm(v)!=""{t.Fatal(v)}}
}
func TestStationWithoutIW(t *testing.T){
 m:=manager{run:func(name string,args ...string)(string,error){
  if name=="ubus"&&args[0]=="list"{return "hostapd.wlan0\n",nil}
  if name=="ubus"&&args[0]=="call"&&args[1]=="hostapd.wlan0"{return `{"clients":{"02:03:04:05:06:07":{"signal":-69}}}`,nil}
  return "",nil
 }}
 if stations(&m,map[string]volume{})["02:03:04:05:06:07"][1]!="-69 dBm"{t.Fatal("hostapd fallback")}
}
