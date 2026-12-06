package main
import (
 "context"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
)
func boolptr(b bool)*bool{return &b}
func TestDNSRequestValidation(t *testing.T){
 for _,q:=range []dnsRequest{
  {House:"2",View:"stats",Action:"filter-remove"},
  {House:"2",View:"queries",Offset:1001},
  {House:"3",View:"stats"},
 }{if validateDNS(q,false)==nil{t.Fatal(q)}}
 for _,q:=range []dnsRequest{
  {House:"2",Action:"filter-add",Catalog:"http://127.0.0.1/secret"},
  {House:"2",Action:"filter-enable",FilterID:1},
  {House:"2",Action:"rules-save",Rules:[]string{"||a.com^\n||b.com^"},Revision:strings.Repeat("a",64)},
  {House:"2",Action:"domain-block",Domain:"https://example.com"},
  {House:"2",Action:"domain-block",Domain:"192.168.1.1"},
 }{if validateDNS(q,true)==nil{t.Fatal(q)}}
 if e:=validateDNS(dnsRequest{House:"2",Action:"rules-save",Rules:[]string{},Revision:ruleRevision(nil)},true);e!=nil{t.Fatal(e)}
}
func TestAGHOnlyFixedRoutesAndNoRedirect(t *testing.T){
 s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  u,p,ok:=r.BasicAuth();if !ok||u!="test"||p!="secret"{t.Error("wrong basic auth")}
  if r.URL.Path!="/control/stats"{t.Error("unexpected route",r.URL.Path)}
  http.Redirect(w,r,"/other",302)
 }));defer s.Close()
 a:=newAGHClient(aghCredentials{"test","secret"});a.origin=s.URL
 if e:=a.call(context.Background(),"GET","/stats",nil,nil,&map[string]any{});e==nil{t.Fatal("redirect accepted")}
 if e:=a.call(context.Background(),"GET","/status",nil,nil,nil);e==nil{t.Fatal("unapproved endpoint")}
}
func TestAGHReadStatsAndQueries(t *testing.T){
 s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  switch r.URL.Path{
  case "/control/stats":w.Write([]byte("{\"num_dns_queries\":100,\"num_blocked_filtering\":20,\"avg_processing_time\":0.002,\"top_blocked_domains\":[{\"example.com\":20}]}"))
  case "/control/querylog":
   if r.URL.Query().Get("limit")!="41"||r.URL.Query().Get("search")!="a&b"{t.Error(r.URL.RawQuery)}
   w.Write([]byte("{\"data\":[{\"time\":\"2026-01-01T00:00:00Z\",\"client\":\"192.0.2.3\",\"reason\":\"FilteredBlackList\",\"question\":{\"host\":\"example.com\",\"type\":\"A\"}}]}"))
  default:t.Error(r.URL.Path);w.WriteHeader(404)
  }
 }));defer s.Close()
 a:=newAGHClient(aghCredentials{});a.origin=s.URL
 st,e:=a.read(context.Background(),dnsRequest{House:"2",View:"stats"})
 if e!=nil||st.Stats==nil||st.Stats.Queries!=100||st.Stats.Blocked!=20||st.Stats.AverageMS!=2{t.Fatal(st,e)}
 q,e:=a.read(context.Background(),dnsRequest{House:"2",View:"queries",Search:"a&b"})
 if e!=nil||len(q.Queries)!=1||q.Queries[0].Domain!="example.com"||q.HasMore{t.Fatal(q,e)}
}
func TestAGHFilterWriteUsesExistingIdentity(t *testing.T){
 writes:=0
 s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  switch r.URL.Path{
  case "/control/filtering/status":json.NewEncoder(w).Encode(aghFiltering{Enabled:boolptr(true),Filters:[]aghFilter{{ID:7,Name:"Existing",URL:"https://example.com/list",Enabled:true}}})
  case "/control/filtering/set_url":
   writes++;var b struct{URL string;Whitelist bool;Data struct{Name,URL string;Enabled bool}}
   if json.NewDecoder(r.Body).Decode(&b)!=nil||b.URL!="https://example.com/list"||b.Data.URL!=b.URL||b.Data.Name!="Existing"||b.Data.Enabled||b.Whitelist{t.Error(b)}
  default:t.Error(r.URL.Path);w.WriteHeader(404)
  }
 }));defer s.Close()
 a:=newAGHClient(aghCredentials{});a.origin=s.URL
 if e:=a.write(context.Background(),dnsRequest{House:"2",Action:"filter-enable",FilterID:7,Enabled:boolptr(false)});e!=nil{t.Fatal(e)}
 if e:=a.write(context.Background(),dnsRequest{House:"2",Action:"filter-enable",FilterID:8,Enabled:boolptr(false)});e==nil{t.Fatal("unknown filter")}
 if writes!=1{t.Fatal(writes)}
}
func TestAGHRulesConflictAndAppend(t *testing.T){
 writes:=0
 old:=[]string{"||old.example^"}
 s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  if r.URL.Path=="/control/filtering/status"{json.NewEncoder(w).Encode(aghFiltering{Enabled:boolptr(true),Rules:old});return}
  if r.URL.Path!="/control/filtering/set_rules"{t.Error(r.URL.Path);w.WriteHeader(404);return}
  writes++;var b struct{Rules []string};json.NewDecoder(r.Body).Decode(&b)
  if len(b.Rules)!=2||b.Rules[0]!=old[0]||b.Rules[1]!="@@||new.example^"{t.Error(b)}
 }));defer s.Close()
 a:=newAGHClient(aghCredentials{});a.origin=s.URL
 if e:=a.write(context.Background(),dnsRequest{Action:"rules-save",Revision:ruleRevision(nil),Rules:[]string{}});e==nil{t.Fatal("stale revision accepted")}
 if e:=a.write(context.Background(),dnsRequest{Action:"domain-allow",Domain:"old.example"});e==nil{t.Fatal("opposite rule accepted")}
 if e:=a.write(context.Background(),dnsRequest{Action:"domain-allow",Domain:"new.example"});e!=nil{t.Fatal(e)}
 if writes!=1{t.Fatal(writes)}
}
func TestDNSMasterAuthentication(t *testing.T){
 token:=strings.Repeat("ab",32)
 m:=&manager{c:tc(),adminHash:digest(token)}
 p:=remoteConfig{LocalIP:"100.64.1.1",Allowed:[]string{"100.64.1.2"}}
 for _,x:=range []struct{source,auth,path,body string;code int}{
  {"100.64.1.3",token,"/v1/admin/dns/read","{}",403},
  {"100.64.1.2",strings.Repeat("cd",32),"/v1/admin/dns/read","{}",401},
  {"100.64.1.2",token,"/v1/admin/dns/write","{\"House\":\"2\",\"Action\":\"proxy\",\"URL\":\"http://127.0.0.1\"}",400},
  {"100.64.1.2",token,"/v1/admin/dns/read","{\"House\":\"2\",\"View\":\"unknown\"}",409},
 }{
  r:=httptest.NewRequest("POST",x.path,strings.NewReader(x.body));r.RemoteAddr=x.source+":1234"
  r.Header.Set("X-Home-Protect","1");r.Header.Set("Authorization","Bearer "+x.auth);r.Header.Set("Content-Type","application/json")
  w:=httptest.NewRecorder();m.handleRemote(p,w,r);if w.Code!=x.code{t.Fatal(x,w.Code,w.Body.String())}
 }
}
func TestDNSFilterURLRedaction(t *testing.T){
 if s:=visibleFilterURL("https://user:pass@example.com/list?token=secret#frag");s!="https://example.com/list"{t.Fatal(s)}
 if s:=visibleFilterURL("/data/private.txt");strings.Contains(s,"private"){t.Fatal(s)}
}

func TestPortalRewriteIdempotentAndConflict(t *testing.T){
 rows:=[]aghPortalRewrite{}
 writes:=0
 s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  switch r.URL.Path{
  case "/control/rewrite/list":json.NewEncoder(w).Encode(rows)
  case "/control/rewrite/add":
   writes++;var row aghPortalRewrite
   if json.NewDecoder(r.Body).Decode(&row)!=nil||row.Domain!="protect.example.com"||row.Answer!="192.168.8.254"{t.Error("wrong portal rewrite")}
   rows=append(rows,row)
  default:t.Error("unexpected route",r.URL.Path);w.WriteHeader(404)
  }
 }));defer s.Close()
 a:=newAGHClient(aghCredentials{});a.origin=s.URL
 for i:=0;i<2;i++{if e:=a.ensurePortalRewrite(context.Background(),"protect.example.com","192.168.8.254");e!=nil{t.Fatal(e)}}
 if writes!=1{t.Fatal(writes)}
 if e:=a.ensurePortalRewrite(context.Background(),"protect.example.com","192.168.254.254");e==nil{t.Fatal("conflict accepted")}
 if e:=a.ensurePortalRewrite(context.Background(),"protect.example.com","8.8.8.8");e==nil{t.Fatal("external rewrite accepted")}
 if writes!=1{t.Fatal("conflict caused write")}
}
