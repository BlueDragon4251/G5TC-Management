package main

import (
 "path/filepath"
 "strings"
 "testing"
)
func TestBootBaselineAndDaemonRestart(t *testing.T){
 path:=filepath.Join(t.TempDir(),"marker")
 for _,id:=range []string{"first","first","first"}{
  if b,e:=needsBootCheck(path,id);e!=nil||b{t.Fatal("OTA or service restart",b,e)}
 }
 for i:=0;i<2;i++{
  if b,e:=needsBootCheck(path,"second");e!=nil||!b{t.Fatal("lost pending boot",b,e)}
 }
 rows:=[]autoEvent{{Kind:bootReportKind,Boot:"first"},{Kind:"backup-failed",Boot:"second"}}
 if bootRecorded(rows,"second")||!bootRecorded(rows,"first"){t.Fatal("event identity")}
 if e:=atomic(path,[]byte("second"));e!=nil{t.Fatal(e)}
 if b,e:=needsBootCheck(path,"second");e!=nil||b{t.Fatal("duplicate check")}
 if b,e:=needsBootCheck(path,"");e==nil||b{t.Fatal("missing id")}
}
func TestBootReadinessAndDeadline(t *testing.T){
 good:=bootChecks{true,true,true,"corrected"}
 if msg,done:=good.result(212000);!done||!strings.Contains(msg,"nach 212 s")||!strings.Contains(msg,"UTC korrigiert"){t.Fatal(msg)}
 for _,b:=range []bootChecks{
  {false,true,true,"ok"},{true,false,true,"ok"},{true,true,false,"ok"},
  {true,true,true,"waiting"},{true,true,true,"failed"},{true,true,true,"deferred"},
 }{
  if _,done:=b.result(bootLimitMs-1);done{t.Fatal("early failure",b)}
  if msg,done:=b.result(bootLimitMs);!done||!strings.Contains(msg,"unvollständig"){t.Fatal(msg)}
 }
 good.clock="disabled"
 if msg,done:=good.result(42000);!done||!strings.Contains(msg,"UTC aus"){t.Fatal("UTC was not requested",msg)}
 good.clock="ok"
 if msg,done:=good.result(bootLimitMs+1);!done||!strings.Contains(msg,"erst nach 10 min"){t.Fatal(msg)}
}
