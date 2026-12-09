package main

import (
 "errors"
 "testing"
)

func TestTailBindingCurrent(t *testing.T){
 for _,tc:=range []struct{name string; bound,current int; err error; want bool}{
  {"same index",35,35,nil,true},
  {"recreated with same IP",35,36,nil,false},
  {"missing interface",35,0,errors.New("not found"),false},
  {"address removed",35,35,errors.New("address missing"),false},
  {"interface down",35,35,errors.New("down"),false},
  {"invalid initial index",0,0,nil,false},
 }{
  t.Run(tc.name,func(t *testing.T){
   got:=tailBindingCurrent(tc.bound,"100.122.233.24",func(ip string)(int,error){
    if ip!="100.122.233.24"{t.Fatal("unexpected IP")}
    return tc.current,tc.err
   })
   if got!=tc.want{t.Fatalf("binding current = %v, want %v",got,tc.want)}
  })
 }
}
