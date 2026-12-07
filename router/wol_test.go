package main

import (
 "bytes"
 "os"
 "path/filepath"
 "testing"
)
func TestMagicPacket(t *testing.T){
 b,e:=magicPacket("02:12:34:56:78:90")
 if e!=nil||len(b)!=102{t.Fatalf("invalid packet: %v",e)}
 if !bytes.Equal(b[:6],bytes.Repeat([]byte{255},6)){t.Fatal("invalid header")}
 if !bytes.Equal(b[6:],bytes.Repeat([]byte{2,18,52,86,120,144},16)){t.Fatal("invalid payload")}
 for _,mac:=range []string{"","ff:ff:ff:ff:ff:ff","01:00:5e:00:00:01","00:00:00:00:00:00","bad"}{if _,e:=magicPacket(mac);e==nil{t.Fatalf("accepted %q",mac)}}
}
func TestWOLRegistry(t *testing.T){
 p:=filepath.Join(t.TempDir(),"wol.json")
 if v,e:=readWOL(p);e!=nil||len(v)!=0{t.Fatal("missing registry should be empty")}
 if e:=os.WriteFile(p,[]byte(`{"02:12:34:56:78:90":"Desktop"}`),0600);e!=nil{t.Fatal(e)}
 if v,e:=readWOL(p);e!=nil||v["02:12:34:56:78:90"]!="Desktop"{t.Fatalf("registry: %v %v",v,e)}
 for _,s:=range []string{`null`,`{"ff:ff:ff:ff:ff:ff":"Bad"}`,`{"02:12:34:56:78:90":"\n"}`}{if e:=os.WriteFile(p,[]byte(s),0600);e!=nil{t.Fatal(e)};if _,e:=readWOL(p);e==nil{t.Fatal("accepted invalid registry")}}
}
