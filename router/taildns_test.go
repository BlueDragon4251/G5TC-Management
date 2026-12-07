package main

import (
 "strings"
 "testing"
)
func TestTailDNSValidation(t *testing.T){
 for _,p:=range []tailDNSConfig{
  {LocalIP:"1.1.1.1",Allowed:[]string{}},
  {LocalIP:"100.80.1.2",Allowed:[]string{"192.168.8.2"}},
  {LocalIP:"100.80.1.2",Allowed:[]string{"100.80.1.2"}},
  {LocalIP:"100.80.1.2",Allowed:[]string{"100.80.1.3","100.80.1.3"}},
 }{if p.valid(){t.Fatal("invalid allowlist accepted")}}
 p:=tailDNSConfig{LocalIP:"100.80.1.2",Allowed:[]string{"100.80.1.3"}}
 if !p.valid(){t.Fatal("valid allowlist rejected")}
 for _,nat:=range []bool{false,true}{
  r:=tailDNSRules(p,"192.168.8.1",nat)
  for _,rule:=range r[:2]{s:=strings.Join(rule," ");if !strings.Contains(s,"-s 100.80.1.3/32"){t.Fatal(s)}}
  if !nat&&(len(r)!=3||strings.Join(r[2]," ")!="-j DROP"){t.Fatal("missing terminal drop")}
 }
}
func TestTailDNSDisabled(t *testing.T){
 p:=tailDNSConfig{LocalIP:"100.80.1.2",Allowed:[]string{}}
 if !p.valid()||len(tailDNSRules(p,"192.168.8.1",true))!=0||len(tailDNSRules(p,"192.168.8.1",false))!=1{t.Fatal("disabled policy not closed")}
}
func TestTailDNSPlanScoped(t *testing.T){
 p:=tailDNSConfig{LocalIP:"100.80.1.2",Allowed:[]string{"100.80.1.3"}}
 plan:=tailDNSPlan("filter","G5S2S_IN",tailDNSInput,true,nil,tailDNSRules(p,"192.168.8.1",false),tailDNSJumps(false),3)
 if strings.Contains(plan,"-F G5S2S_IN")||strings.Contains(plan,"-F INPUT")||!strings.Contains(plan,"-I G5S2S_IN 3 -i tailscale0")||!strings.Contains(plan,"--ctorigdst 100.80.1.2 --ctorigdstport 53"){t.Fatal(plan)}
}
func TestCleanHostname(t *testing.T){
 for _,s:=range []string{"*","a b","a/b","a\n","<script>"}{if cleanHostname(s)!=""{t.Fatal(s)}}
 if cleanHostname("PC-01.home")!="PC-01.home"{t.Fatal("valid name lost")}
}
