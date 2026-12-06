package main

// AdGuard owns subsequent downloads and redirects. For custom sources,
// only public content endpoints of known Git hosting providers are accepted.
// This is deliberately not an arbitrary HTTPS proxy or an SSRF-safe general
// URL downloader. Never admit user-controlled hostnames or credentials.
import(
 "errors"
 "net/url"
 "regexp"
 "strings"
 "unicode"
)
var sourceSegment=regexp.MustCompile("^[A-Za-z0-9._~@+-]+$")
func customFilterSource(input,name string)(string,string,error){
 invalid:=errors.New("Nur öffentliche HTTPS-Raw-URLs von GitHub, GitLab, Codeberg oder jsDelivr; keine IP-Adressen, Zugangsdaten, Parameter oder lokalen Dateien")
 input=strings.TrimSpace(input);name=strings.TrimSpace(name)
 if name==""||len(name)>120||strings.IndexFunc(name,unicode.IsControl)>=0{return "","",errors.New("Name muss 1 bis 120 Byte lang sein")}
 if len(input)>2048||strings.ContainsAny(input,"%\\?#\r\n\t"){return "","",invalid}
 u,e:=url.Parse(input)
 if e!=nil||u.Scheme!="https"||u.User!=nil||u.Opaque!=""||u.Host==""||u.Host!=u.Hostname()||u.RawQuery!=""||u.Fragment!=""{return "","",invalid}
 host:=strings.ToLower(u.Host)
 parts:=strings.Split(strings.TrimPrefix(u.Path,"/"),"/")
 if !strings.HasPrefix(u.Path,"/"){return "","",invalid}
 for _,part:=range parts{
  if part=="."||part==".."||!sourceSegment.MatchString(part){return "","",invalid}
 }
 switch host{
 case "github.com":
  if len(parts)<5||parts[2]!="blob"{return "","",invalid}
  parts=append(append([]string{},parts[:2]...),parts[3:]...)
  host="raw.githubusercontent.com"
 case "raw.githubusercontent.com":
  if len(parts)<4{return "","",invalid}
 case "gitlab.com":
  valid:=false
  for i:=2;i+3<len(parts);i++{if parts[i]=="-"&&parts[i+1]=="raw"{valid=true;break}}
  if !valid{return "","",invalid}
 case "codeberg.org":
  if len(parts)<6||parts[2]!="raw"||(parts[3]!="branch"&&parts[3]!="tag"&&parts[3]!="commit"){return "","",invalid}
 case "cdn.jsdelivr.net":
  if len(parts)<4||parts[0]!="gh"{return "","",invalid}
 default:
  return "","",invalid
 }
 return "https://"+host+"/"+strings.Join(parts,"/"),name,nil
}
