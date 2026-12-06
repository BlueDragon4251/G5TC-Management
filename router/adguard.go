package main

// Bounded, typed AdGuard Home administration. Never proxy arbitrary URLs,
// expose the AdGuard password, change its listener or touch its DNS routing.
import (
 "bufio"
 "bytes"
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "net"
 "net/http"
 "net/url"
 "os"
 "regexp"
 "strconv"
 "strings"
 "time"
 "unicode"
)

const dnsRequestLimit=192*1024
const aghResponseLimit=4*1024*1024
const aghBase="http://127.0.0.1:3000"
const aghConfigPath=base+"/adguard-admin.json"
const queryLimit=40
type aghCredentials struct { Username string; Password string }
type aghClient struct { origin string; credentials aghCredentials; http *http.Client }
type dnsRequest struct {
 House string
 View string
 Action string
 Search string
 Offset int
 FilterID int64
 Allowlist bool
 Enabled *bool
 Catalog string
 FilterURL string
 FilterName string
 Revision string
 Rules []string
 Domain string
}
type dnsCount struct { Name string; Count int64 }
type dnsStats struct {
 Queries int64
 Blocked int64
 SafeBrowsing int64
 Parental int64
 AverageMS float64
 TopBlocked []dnsCount
 TopQueried []dnsCount
}
type dnsQuery struct { Time string; Domain string; Type string; Client string; Reason string; Status string }
type dnsFilter struct {
 ID int64
 Name string
 URL string
 Enabled bool
 RulesCount int64
 Updated string
 Allowlist bool
}
type dnsCatalog struct { Key string; Name string; URL string }
type dnsInfo struct { ProtectionEnabled *bool; BlockingMode string; RateLimit *int }
type dnsResult struct {
 House string
 View string
 OK bool
 Stats *dnsStats
 Queries []dnsQuery
 Offset int
 HasMore bool
 Filters []dnsFilter
 Catalog []dnsCatalog
 FilteringEnabled *bool
 Rules []string
 Revision string
 Info *dnsInfo
}
type aghFilter struct {
 ID int64 `json:"id"`
 Name string `json:"name"`
 URL string `json:"url"`
 Enabled bool `json:"enabled"`
 RulesCount int64 `json:"rules_count"`
 LastUpdated string `json:"last_updated"`
}
type aghFiltering struct {
 Enabled *bool `json:"enabled"`
 Filters []aghFilter `json:"filters"`
 Whitelist []aghFilter `json:"whitelist_filters"`
 Rules []string `json:"user_rules"`
}
var approvedCatalog=[]dnsCatalog{
 {"adguard-dns","AdGuard DNS filter","https://adguardteam.github.io/AdGuardSDNSFilter/Filters/filter.txt"},
 {"hagezi-normal","HaGeZi Normal","https://raw.githubusercontent.com/hagezi/dns-blocklists/main/adblock/multi.txt"},
 {"hagezi-pro","HaGeZi Pro","https://raw.githubusercontent.com/hagezi/dns-blocklists/main/adblock/pro.txt"},
 {"hagezi-proplus","HaGeZi Pro++","https://raw.githubusercontent.com/hagezi/dns-blocklists/main/adblock/pro.plus.txt"},
 {"hagezi-ultimate","HaGeZi Ultimate","https://raw.githubusercontent.com/hagezi/dns-blocklists/main/adblock/ultimate.txt"},
}
func validAGHCredentials(c aghCredentials)bool{
 if len(c.Username)>128||len(c.Password)>512||strings.Contains(c.Username,":"){return false}
 if (c.Username=="")!=(c.Password==""){return false}
 return !strings.ContainsAny(c.Username+c.Password,"\r\n\x00")
}
func loadAGHCredentials()(aghCredentials,error){
 var c aghCredentials
 f,e:=os.Open(aghConfigPath);if e!=nil{return c,errors.New("AdGuard-Zugang noch nicht lokal eingerichtet")}
 defer f.Close()
 st,e:=f.Stat();if e!=nil||!st.Mode().IsRegular()||st.Mode().Perm()&0077!=0||st.Size()>4096{return c,errors.New("AdGuard-Zugangsdatei ist nicht ausreichend geschützt")}
 if strictReader(io.LimitReader(f,4097),&c)!=nil||!validAGHCredentials(c){return c,errors.New("Ungültige lokale AdGuard-Zugangsdaten")}
 return c,nil
}
func newAGHClient(c aghCredentials)*aghClient{
 d:=&net.Dialer{Timeout:3*time.Second}
 return &aghClient{origin:aghBase,credentials:c,http:&http.Client{
  Transport:&http.Transport{Proxy:nil,DialContext:d.DialContext,DisableKeepAlives:true,ResponseHeaderTimeout:40*time.Second},
  Timeout:45*time.Second,
  CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse},
 }}
}
func(a *aghClient)call(ctx context.Context,method,path string,params url.Values,body any,out any)error{
 // This defense also covers future callers: endpoint and method are exact.
 allowed:=map[string]string{
  "/stats":"GET","/querylog":"GET","/filtering/status":"GET","/dns_info":"GET",
  "/filtering/add_url":"POST","/filtering/remove_url":"POST","/filtering/set_url":"POST",
  "/filtering/set_rules":"POST","/filtering/refresh":"POST",
  "/rewrite/list":"GET","/rewrite/add":"POST",
 }
 if allowed[path]!=method{return errors.New("AdGuard-Endpunkt nicht freigegeben")}
 var input io.Reader
 if body!=nil{b,e:=json.Marshal(body);if e!=nil{return errors.New("Ungültige AdGuard-Anfrage")};input=bytes.NewReader(b)}
 endpoint:=a.origin+"/control"+path
 if len(params)>0{endpoint+="?"+params.Encode()}
 req,e:=http.NewRequestWithContext(ctx,method,endpoint,input)
 if e!=nil{return errors.New("AdGuard-Anfrage konnte nicht erstellt werden")}
 req.Header.Set("Accept","application/json")
 if body!=nil{req.Header.Set("Content-Type","application/json")}
 if a.credentials.Username!=""{req.SetBasicAuth(a.credentials.Username,a.credentials.Password)}
 resp,e:=a.http.Do(req)
 if e!=nil{return errors.New("Lokale AdGuard-API nicht erreichbar oder Zeitlimit überschritten")}
 defer resp.Body.Close()
 if resp.StatusCode==401||resp.StatusCode==403{return errors.New("AdGuard-Anmeldung fehlgeschlagen; Zugang lokal prüfen")}
 if resp.StatusCode<200||resp.StatusCode>=300{return fmt.Errorf("AdGuard-API: HTTP %d (Änderung ggf. prüfen)",resp.StatusCode)}
 if out==nil{_,_=io.Copy(io.Discard,io.LimitReader(resp.Body,4096));return nil}
 b,e:=io.ReadAll(io.LimitReader(resp.Body,aghResponseLimit+1))
 if e!=nil||len(b)>aghResponseLimit{return errors.New("AdGuard-Antwort zu groß oder unvollständig")}
 if json.Unmarshal(b,out)!=nil{return errors.New("AdGuard-API lieferte keine gültigen JSON-Daten")}
 return nil
}
func(a *aghClient)filtering(ctx context.Context)(aghFiltering,error){
 var f aghFiltering
 e:=a.call(ctx,"GET","/filtering/status",nil,nil,&f)
 if e==nil&&f.Enabled==nil{e=errors.New("AdGuard-Filterstatus nicht bestätigt")}
 return f,e
}
func short(s string,max int)string{
 r:=[]rune(strings.Map(func(c rune)rune{if unicode.IsControl(c){return ' '};return c},s))
 if len(r)>max{return string(r[:max])+"…"};return string(r)
}
// Never expose credentials embedded in pre-existing custom feed URLs.
func visibleFilterURL(s string)string{
 u,e:=url.Parse(s);if e!=nil||u.Host==""||u.Scheme!="https"&&u.Scheme!="http"{return "(lokale oder benutzerdefinierte Quelle)"}
 u.User=nil;u.RawQuery="";u.Fragment="";u.ForceQuery=false
 return short(u.String(),320)
}
func ruleRevision(r []string)string{
 if r==nil{r=[]string{}}
 b,_:=json.Marshal(r);h:=sha256.Sum256(b);return hex.EncodeToString(h[:])
}
func validRules(r []string)bool{
 if r==nil||len(r)>500{return false}
 total:=0
 for _,s:=range r{
  total+=len(s)
  if len(s)>2048||strings.ContainsAny(s,"\r\n\x00")||total>64*1024{return false}
 }
 return true
}
var labelPattern=regexp.MustCompile("^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$")
func domainRule(s string,allow bool)(string,error){
 d:=strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s),"."))
 if len(d)>253||!strings.Contains(d,".")||net.ParseIP(d)!=nil{return "",errors.New("Nur vollständige DNS-Domain, keine IP oder URL")}
 for _,label:=range strings.Split(d,"."){if !labelPattern.MatchString(label){return "",errors.New("Ungültige DNS-Domain (IDN als Punycode)")}}
 if allow{return "@@||"+d+"^",nil};return "||"+d+"^",nil
}
func validateDNS(q dnsRequest,write bool)error{
 if !validHouse(q.House){return errors.New("Ungültiger Standort")}
 if (q.FilterURL!=""||q.FilterName!="")&&(!write||q.Action!="filter-custom-add"){return errors.New("Unerwartete Filterquelle")}
 if !write{
  if q.Action!=""||q.FilterID!=0||q.Allowlist||q.Enabled!=nil||q.Catalog!=""||q.Revision!=""||q.Rules!=nil||q.Domain!=""{return errors.New("Ungültige Leseparameter")}
  switch q.View{
  case "stats","filters","rules","info":
   if q.Search!=""||q.Offset!=0{return errors.New("Unerwartete Suchparameter")}
  case "queries":
   if len(q.Search)>253||strings.ContainsAny(q.Search,"\r\n\x00")||q.Offset<0||q.Offset>1000{return errors.New("Ungültige Abfrageparameter")}
  default:return errors.New("DNS-Ansicht nicht freigegeben")
  }
  return nil
 }
 if q.View!=""||q.Search!=""||q.Offset!=0{return errors.New("Ungültige Schreibparameter")}
 noFilter:=q.FilterID==0&&!q.Allowlist&&q.Enabled==nil
 noRule:=q.Revision==""&&q.Rules==nil&&q.Domain==""
 switch q.Action{
 case "filter-enable":
  if q.FilterID<=0||q.Enabled==nil||q.Catalog!=""||!noRule{return errors.New("Ungültige Filterliste")}
 case "filter-remove":
  if q.FilterID<=0||q.Enabled!=nil||q.Catalog!=""||!noRule{return errors.New("Ungültige Filterliste")}
 case "filter-add":
  if !noFilter||!noRule{return errors.New("Ungültige Kataloganfrage")}
  for _,c:=range approvedCatalog{if c.Key==q.Catalog{return nil}}
  return errors.New("Nur freigegebene Filterkataloge")
 case "filter-custom-add":
  if q.FilterID!=0||q.Enabled!=nil||q.Catalog!=""||!noRule{return errors.New("Ungültige Filterquelle")}
  _,_,e:=customFilterSource(q.FilterURL,q.FilterName);return e
 case "filter-refresh":
  if q.FilterID!=0||q.Enabled!=nil||q.Catalog!=""||!noRule{return errors.New("Ungültige Aktualisierung")}
 case "rules-save":
  if !noFilter||q.Catalog!=""||q.Domain!=""||!validToken(q.Revision)||!validRules(q.Rules){return errors.New("Regelliste ungültig oder zu groß")}
 case "domain-block","domain-allow":
  if !noFilter||q.Catalog!=""||q.Revision!=""||q.Rules!=nil{return errors.New("Ungültige Domainregel")}
  _,e:=domainRule(q.Domain,q.Action=="domain-allow");return e
 default:return errors.New("DNS-Schreiboperation nicht freigegeben")
 }
 return nil
}
func topCounts(input []map[string]int64)[]dnsCount{
 result:=[]dnsCount{}
 for _,entry:=range input{
  for k,n:=range entry{
   if n>=0{result=append(result,dnsCount{short(k,253),n})}
   if len(result)==10{return result}
  }
 }
 return result
}
func(a *aghClient)read(ctx context.Context,q dnsRequest)(dnsResult,error){
 r:=dnsResult{House:q.House,View:q.View,OK:true}
 switch q.View{
 case "stats":
  var data struct{
   Queries *int64 `json:"num_dns_queries"`
   Blocked int64 `json:"num_blocked_filtering"`
   SafeBrowsing int64 `json:"num_replaced_safebrowsing"`
   Parental int64 `json:"num_replaced_parental"`
   Average float64 `json:"avg_processing_time"`
   TopBlocked []map[string]int64 `json:"top_blocked_domains"`
   TopQueried []map[string]int64 `json:"top_queried_domains"`
  }
  if e:=a.call(ctx,"GET","/stats",nil,nil,&data);e!=nil{return r,e}
  if data.Queries==nil{return r,errors.New("AdGuard-Statistikformat nicht bestätigt")}
  r.Stats=&dnsStats{*data.Queries,data.Blocked,data.SafeBrowsing,data.Parental,data.Average*1000,topCounts(data.TopBlocked),topCounts(data.TopQueried)}
 case "queries":
  var data struct{
   Data []struct{
    Time string `json:"time"`
    Client string `json:"client"`
    Reason string `json:"reason"`
    Status string `json:"status"`
    Question struct{Host string `json:"host"`;Type string `json:"type"`} `json:"question"`
   } `json:"data"`
  }
  values:=url.Values{"limit":{strconv.Itoa(queryLimit+1)},"offset":{strconv.Itoa(q.Offset)}}
  if q.Search!=""{values.Set("search",q.Search)}
  if e:=a.call(ctx,"GET","/querylog",values,nil,&data);e!=nil{return r,e}
  r.Queries=[]dnsQuery{};r.Offset=q.Offset;r.HasMore=len(data.Data)>queryLimit&&q.Offset+queryLimit<=1000
  for i,d:=range data.Data{
   if i>=queryLimit{break}
   r.Queries=append(r.Queries,dnsQuery{short(d.Time,64),short(d.Question.Host,253),short(d.Question.Type,20),short(d.Client,128),short(d.Reason,80),short(d.Status,40)})
  }
 case "filters","rules":
  f,e:=a.filtering(ctx);if e!=nil{return r,e}
  r.FilteringEnabled=f.Enabled
  if q.View=="rules"{
   if f.Rules==nil{f.Rules=[]string{}}
   if !validRules(f.Rules){return r,errors.New("Regeln zu groß für die App; nicht abgeschnitten. AdGuard-Weboberfläche verwenden")}
   r.Rules=f.Rules;r.Revision=ruleRevision(f.Rules)
  }else{
   if len(f.Filters)+len(f.Whitelist)>256{return r,errors.New("Zu viele Filterlisten für diese Ansicht")}
   r.Filters=[]dnsFilter{}
   for i,group:=range [][]aghFilter{f.Filters,f.Whitelist}{
    for _,v:=range group{
     r.Filters=append(r.Filters,dnsFilter{v.ID,short(v.Name,160),visibleFilterURL(v.URL),v.Enabled,v.RulesCount,short(v.LastUpdated,64),i==1})
    }
   }
   for _,c:=range approvedCatalog{
    found:=false;for _,v:=range f.Filters{if v.URL==c.URL{found=true;break}}
    if !found{r.Catalog=append(r.Catalog,c)}
   }
  }
 case "info":
  var data struct{
   Enabled *bool `json:"protection_enabled"`
   Mode string `json:"blocking_mode"`
   RateLimit *int `json:"ratelimit"`
  }
  if e:=a.call(ctx,"GET","/dns_info",nil,nil,&data);e!=nil{return r,e}
  r.Info=&dnsInfo{data.Enabled,short(data.Mode,80),data.RateLimit}
 default:return r,errors.New("DNS-Ansicht nicht freigegeben")
 }
 return r,nil
}
func(a *aghClient)write(ctx context.Context,q dnsRequest)error{
 f,e:=a.filtering(ctx);if e!=nil{return e}
 switch q.Action{
 case "filter-enable","filter-remove":
  group:=f.Filters;if q.Allowlist{group=f.Whitelist}
  var entry *aghFilter
  for i:=range group{if group[i].ID==q.FilterID{entry=&group[i];break}}
  if entry==nil{return errors.New("Filterliste nicht mehr vorhanden; neu laden")}
  if q.Action=="filter-remove"{
   return a.call(ctx,"POST","/filtering/remove_url",nil,map[string]any{"url":entry.URL,"whitelist":q.Allowlist},nil)
  }
  if entry.Enabled==*q.Enabled{return nil}
  return a.call(ctx,"POST","/filtering/set_url",nil,map[string]any{"url":entry.URL,"whitelist":q.Allowlist,"data":map[string]any{"url":entry.URL,"name":entry.Name,"enabled":*q.Enabled}},nil)
 case "filter-add":
  for _,c:=range approvedCatalog{
   if c.Key!=q.Catalog{continue}
   for _,entry:=range f.Filters{if entry.URL==c.URL{return nil}}
   return a.call(ctx,"POST","/filtering/add_url",nil,map[string]any{"url":c.URL,"name":c.Name,"whitelist":false},nil)
  }
  return errors.New("Filterkatalog nicht freigegeben")
 case "filter-custom-add":
  source,name,e:=customFilterSource(q.FilterURL,q.FilterName);if e!=nil{return e}
  group:=f.Filters;if q.Allowlist{group=f.Whitelist}
  for _,entry:=range group{if entry.URL==source{return nil}}
  return a.call(ctx,"POST","/filtering/add_url",nil,map[string]any{"url":source,"name":name,"whitelist":q.Allowlist},nil)
 case "filter-refresh":
  return a.call(ctx,"POST","/filtering/refresh",nil,map[string]any{"whitelist":q.Allowlist,"force":false},nil)
 case "rules-save","domain-allow","domain-block":
  if f.Rules==nil{f.Rules=[]string{}}
  if !validRules(f.Rules){return errors.New("Bestehende Regeln zu groß; keine Änderung vorgenommen")}
  rules:=q.Rules
  if q.Action=="rules-save"{
   if q.Revision!=ruleRevision(f.Rules){return errors.New("Regeln wurden zwischenzeitlich geändert. Neu laden und Änderungen erneut prüfen")}
  }else{
   allow:=q.Action=="domain-allow";rule,e:=domainRule(q.Domain,allow);if e!=nil{return e}
   opposite,_:=domainRule(q.Domain,!allow)
   for _,old:=range f.Rules{
    if old==opposite{return errors.New("Gegenteilige Regel vorhanden. Bitte im Regel-Editor prüfen")}
   }
   for _,old:=range f.Rules{if old==rule{return nil}}
   rules=append(append([]string{},f.Rules...),rule)
  }
  if !validRules(rules){return errors.New("Regelliste zu groß")}
  return a.call(ctx,"POST","/filtering/set_rules",nil,map[string]any{"rules":rules},nil)
 default:return errors.New("DNS-Schreiboperation nicht freigegeben")
 }
}
func(m *manager)dnsOperation(q dnsRequest,write,allowRemote bool)(dnsResult,error){
 result:=dnsResult{House:q.House,View:q.View}
 if e:=validateDNS(q,write);e!=nil{return result,e}
 if q.House!=m.c.House{
  if !allowRemote||m.cluster==nil{return result,errors.New("Partnerrouter nicht gekoppelt")}
  op:="dns-read";if write{op="dns-write"}
  reply,e:=m.cluster.call(peerRequest{Op:op,DNS:&q},110*time.Second)
  if e!=nil{return result,e}
  if reply.DNS==nil||reply.DNS.House!=q.House||!reply.DNS.OK||(!write&&reply.DNS.View!=q.View){return result,errors.New("Ungültige DNS-Antwort des Partners")}
  return *reply.DNS,nil
 }
 // No firewall or DNS-health lock is held during AGH requests.
 if write{m.dnsMu.Lock();defer m.dnsMu.Unlock()}
 credentials,e:=loadAGHCredentials();if e!=nil{return result,e}
 a:=newAGHClient(credentials);defer a.http.CloseIdleConnections()
 timeout:=20*time.Second;if write{timeout=75*time.Second}
 ctx,cancel:=context.WithTimeout(context.Background(),timeout);defer cancel()
 if !write{return a.read(ctx,q)}
 if e=a.write(ctx,q);e!=nil{return result,e}
 result.OK=true;return result,nil
}
// Only used by the local root CLI; never exposed through the Master API.
type aghPortalRewrite struct {
 Domain string `json:"domain"`
 Answer string `json:"answer"`
 Enabled *bool `json:"enabled,omitempty"`
}
func(a *aghClient) ensurePortalRewrite(ctx context.Context,host,vip string)error{
 if !validWebHostname(host)||(vip!="192.168.8.254"&&vip!="192.168.254.254"){return errors.New("invalid local portal rewrite")}
 check:=func()(bool,error){
  var rows []aghPortalRewrite
  if e:=a.call(ctx,"GET","/rewrite/list",nil,nil,&rows);e!=nil{return false,e}
  if rows==nil{return false,errors.New("invalid rewrite list")}
  count:=0
  for _,row:=range rows{
   if strings.EqualFold(strings.TrimSuffix(row.Domain,"."),host){
    if row.Answer!=vip||(row.Enabled!=nil&&!*row.Enabled){return false,errors.New("conflicting portal rewrite; review locally")}
    count++
   }
  }
  if count>1{return false,errors.New("duplicate portal rewrites; review locally")}
  return count==1,nil
 }
 if found,e:=check();e!=nil||found{return e}
 enabled:=true
 if e:=a.call(ctx,"POST","/rewrite/add",nil,aghPortalRewrite{host,vip,&enabled},nil);e!=nil{return e}
 if found,e:=check();e!=nil{return e}else if !found{return errors.New("portal rewrite not confirmed")}
 return nil
}
func adguardCommand(args []string)error{
 if len(args)!=1{return errors.New("usage: adguard-config | adguard-status | adguard-disable | adguard-portal")}
 switch args[0]{
 case "adguard-config":
  // Exactly two lines on stdin (username and password). No secrets in argv,
  // stdout, logs, repo or phone. The setup shell script disables tty echo.
  s:=bufio.NewScanner(io.LimitReader(os.Stdin,2049))
  if !s.Scan(){return errors.New("missing AdGuard username")}
  c:=aghCredentials{Username:s.Text()}
  if !s.Scan(){return errors.New("missing AdGuard password")};c.Password=s.Text()
  if s.Scan()||s.Err()!=nil||!validAGHCredentials(c){return errors.New("invalid AdGuard credentials")}
  a:=newAGHClient(c);defer a.http.CloseIdleConnections()
  ctx,cancel:=context.WithTimeout(context.Background(),12*time.Second);defer cancel()
  if _,e:=a.filtering(ctx);e!=nil{return e}
  b,e:=json.Marshal(c);if e!=nil{return e}
  if e=atomic(aghConfigPath,b);e!=nil{return e}
  fmt.Println("AdGuard API verified; local root-only configuration saved. No restart required.")
  return nil
 case "adguard-status":
  c,e:=loadAGHCredentials();if e!=nil{return e}
  a:=newAGHClient(c);defer a.http.CloseIdleConnections()
  ctx,cancel:=context.WithTimeout(context.Background(),12*time.Second);defer cancel()
  f,e:=a.filtering(ctx);if e!=nil{return e}
  fmt.Printf("configured=true\napi=verified\nfiltering=%t\nblocklists=%d\nallowlists=%d\n",*f.Enabled,len(f.Filters),len(f.Whitelist))
  return nil
 case "adguard-portal":
  w,e:=readWebConfig();if e!=nil{return e};if !w.StandardHTTPS{return errors.New("standard HTTPS portal not configured")}
  site,e:=loadConfig();if e!=nil{return e}
  vip:="";switch site.House{case "1":vip="192.168.8.254";case "2":vip="192.168.254.254";default:return errors.New("unknown house")}
  c,e:=loadAGHCredentials();if e!=nil{return e}
  a:=newAGHClient(c);defer a.http.CloseIdleConnections()
  ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second);defer cancel()
  if e=a.ensurePortalRewrite(ctx,w.Hostname,vip);e!=nil{return e}
  fmt.Println("Portal DNS rewrite verified. Test actual DNS resolution on both client paths.")
  return nil
 case "adguard-disable":
  if e:=os.Remove(aghConfigPath);e!=nil&&!os.IsNotExist(e){return e}
  fmt.Println("AdGuard management credentials removed. DNS filtering unchanged.")
  return nil
 default:return errors.New("unknown AdGuard command")
 }
}
