package main

import (
 "os"
 "testing"
)
func TestAccountingScope(t *testing.T){
 dir:=t.TempDir()
 c:=trafficTrial{flag:dir+"/acct",marker:dir+"/journal",table:dir}
 if c.status()!="missing"||c.set(true)==nil{t.Fatal("missing flag")}
 if os.WriteFile(c.flag,[]byte("1"),0600)!=nil||c.set(true)==nil||c.set(false)!=nil||c.status()!="present"{t.Fatal("overrode existing policy")}
 if os.WriteFile(c.flag,[]byte("0"),0600)!=nil||c.set(true)!=nil||c.status()!="trial"||c.set(true)==nil{t.Fatal("trial")}
 c.mu.Lock();c.timer.Stop();c.timer=nil;c.mu.Unlock()
 if c.set(false)!=nil||c.status()!="off"{t.Fatal("service restart cleanup")}
 if c.set(true)!=nil||c.set(false)!=nil||c.status()!="off"{t.Fatal("manual stop")}
}
