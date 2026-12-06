package main
import("context";"encoding/json";"net/http";"net/http/httptest";"testing")
func TestCustomFilterSource(t *testing.T){
 for _,pair:=range [][2]string{
  {"https://github.com/user/repo/blob/main/hosts.txt","https://raw.githubusercontent.com/user/repo/main/hosts.txt"},
  {"https://raw.githubusercontent.com/user/repo/refs/heads/main/a.txt","https://raw.githubusercontent.com/user/repo/refs/heads/main/a.txt"},
  {"https://gitlab.com/group/repo/-/raw/main/list.txt","https://gitlab.com/group/repo/-/raw/main/list.txt"},
  {"https://codeberg.org/user/repo/raw/branch/main/list.txt","https://codeberg.org/user/repo/raw/branch/main/list.txt"},
  {"https://cdn.jsdelivr.net/gh/user/repo@main/list.txt","https://cdn.jsdelivr.net/gh/user/repo@main/list.txt"},
 }{got,n,e:=customFilterSource(pair[0]," My list ");if e!=nil||got!=pair[1]||n!="My list"{t.Fatal(pair,got,n,e)}}
 for _,bad:=range []string{"http://raw.githubusercontent.com/a/b/c/d","https://127.0.0.1/list","https://raw.githubusercontent.com.evil.example/a/b/c/d","https://raw.githubusercontent.com:443/a/b/c/d","https://user@raw.githubusercontent.com/a/b/c/d","https://raw.githubusercontent.com/a/b/../d","https://raw.githubusercontent.com/a/b/%2e%2e/d","https://raw.githubusercontent.com/a/b/c/d?x=1","https://github.com/a/b/issues/1","https://gitlab.com/a/b/-/issues/1","https://codeberg.org/a/b/issues/1","file:///etc/passwd"}{
  if _,_,e:=customFilterSource(bad,"x");e==nil{t.Fatal("accepted",bad)}
 }
}
func TestCustomFilterRequestValidation(t *testing.T){
 q:=dnsRequest{House:"2",Action:"filter-custom-add",FilterURL:"https://github.com/u/r/blob/main/list.txt",FilterName:"List",Allowlist:true}
 if e:=validateDNS(q,true);e!=nil{t.Fatal(e)}
 q.Action="filter-refresh";if validateDNS(q,true)==nil{t.Fatal("unexpected URL accepted")}
 q.Action="";q.View="filters";if validateDNS(q,false)==nil{t.Fatal("unexpected URL accepted")}
}
func TestCustomFilterAddUsesCanonicalSource(t *testing.T){
 writes:=0
 s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  switch r.URL.Path{
  case "/control/filtering/status":json.NewEncoder(w).Encode(aghFiltering{Enabled:boolptr(true)})
  case "/control/filtering/add_url":
   var got struct{URL,Name string;Whitelist bool};if json.NewDecoder(r.Body).Decode(&got)!=nil||got.URL!="https://raw.githubusercontent.com/u/r/main/list.txt"||got.Name!="Test"||!got.Whitelist{t.Error(got)}
   writes++
  default:t.Error(r.URL.Path);w.WriteHeader(404)
  }
 }));defer s.Close()
 a:=newAGHClient(aghCredentials{});a.origin=s.URL
 q:=dnsRequest{House:"2",Action:"filter-custom-add",FilterURL:"https://github.com/u/r/blob/main/list.txt",FilterName:"Test",Allowlist:true}
 if e:=a.write(context.Background(),q);e!=nil||writes!=1{t.Fatal(e,writes)}
}
