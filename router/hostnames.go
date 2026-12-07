package main

// DHCP names are untrusted presentation data, never device identity.
func cleanHostname(s string) string {
 if s==""||s=="*"||len(s)>253{return ""}
 for _,r:=range s{
  if !(r>='a'&&r<='z'||r>='A'&&r<='Z'||r>='0'&&r<='9'||r=='.'||r=='-'||r=='_'){return ""}
 }
 return s
}
