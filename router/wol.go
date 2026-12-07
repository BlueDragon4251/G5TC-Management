package main

import (
 "context"
 "encoding/json"
 "errors"
 "net"
 "os"
 "sort"
 "strings"
 "syscall"
 "time"
 "unicode"
 "unicode/utf8"
)

const wolPath = base + "/wol-devices.json"
type wolDevice struct { MAC string; Name string; Hostname string; IP string }
type wolCandidate struct { MAC string; IP string; Hostname string }
type wolView struct { Devices []wolDevice; Candidates []wolCandidate; Error string }

func validWOLName(s string) bool {
 if s != strings.TrimSpace(s) || s == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s)>64 { return false }
 for _,r:=range s { if unicode.IsControl(r) { return false } }
 return true
}
func readWOL(path string)(map[string]string,error){
 b,e:=os.ReadFile(path)
 if os.IsNotExist(e){return map[string]string{},nil}
 if e!=nil{return nil,e}
 var v map[string]string
 if e=json.Unmarshal(b,&v);e!=nil||v==nil||len(v)>128{return nil,errors.New("invalid WOL registry")}
 for mac,name:=range v{if normalizeMAC(mac)!=mac||!validWOLName(name){return nil,errors.New("invalid WOL registry entry")}}
 return v,nil
}
func magicPacket(mac string)([]byte,error){
 if normalizeMAC(mac)==""{return nil,errors.New("invalid unicast MAC")}
 hw,e:=net.ParseMAC(mac);if e!=nil{return nil,e}
 b:=make([]byte,102)
 for i:=0;i<6;i++{b[i]=255}
 for i:=0;i<16;i++{copy(b[6+i*6:],hw)}
 return b,nil
}
func sendWOL(c config,mac string)error{
 b,e:=magicPacket(mac);if e!=nil{return e}
 if !validHouse(c.House)||c.LAN.Bits()!=24||c.Gateway.String()!=houseGateway(c.House)||!c.LAN.Contains(c.Gateway){return errors.New("invalid WOL site configuration")}
 dst:=c.LAN.Masked().Addr().As4();dst[3]=255
 lc:=net.ListenConfig{Control:func(network,address string,raw syscall.RawConn)error{
  var se error
  e:=raw.Control(func(fd uintptr){
   se=syscall.SetsockoptString(int(fd),syscall.SOL_SOCKET,syscall.SO_BINDTODEVICE,iface)
   if se==nil{se=syscall.SetsockoptInt(int(fd),syscall.SOL_SOCKET,syscall.SO_BROADCAST,1)}
  });if e!=nil{return e};return se
 }}
 ctx,cancel:=context.WithTimeout(context.Background(),3*time.Second);defer cancel()
 pc,e:=lc.ListenPacket(ctx,"udp4",net.JoinHostPort(c.Gateway.String(),"0"))
 if e!=nil{return e};defer pc.Close()
 if e=pc.SetWriteDeadline(time.Now().Add(2*time.Second));e!=nil{return e}
 n,e:=pc.WriteTo(b,&net.UDPAddr{IP:net.IP(dst[:]),Port:9})
 if e!=nil||n!=len(b){return errors.New("magic packet could not be sent")}
 return nil
}
func (m *manager) wolStatus()*wolView{
 v:=&wolView{Devices:[]wolDevice{},Candidates:[]wolCandidate{}}
 records,e:=readWOL(wolPath);if e!=nil{v.Error="WOL registry unavailable";return v}
 lm,_:=m.leaseMap()
 for mac,name:=range records{d:=wolDevice{MAC:mac,Name:name};if l,ok:=lm[mac];ok{d.Hostname=l.Hostname;d.IP=l.IP.String()};v.Devices=append(v.Devices,d)}
 sort.Slice(v.Devices,func(i,j int)bool{return v.Devices[i].MAC<v.Devices[j].MAC})
 for mac,l:=range lm{if _,ok:=records[mac];!ok{v.Candidates=append(v.Candidates,wolCandidate{mac,l.IP.String(),l.Hostname})}}
 sort.Slice(v.Candidates,func(i,j int)bool{return v.Candidates[i].MAC<v.Candidates[j].MAC})
 return v
}
func (m *manager) manageWOL(q manageRequest)error{
 m.wolMu.Lock();defer m.wolMu.Unlock()
 mac:=normalizeMAC(q.MAC)
 if mac==""||q.IP!=""||q.ID!=""||q.Seconds!=0{return errors.New("invalid WOL request")}
 records,e:=readWOL(wolPath);if e!=nil{return errors.New("WOL registry unavailable")}
 switch q.Action{
 case "wol-add":
  if !validWOLName(q.Name){return errors.New("device name must contain 1-64 printable characters")}
  if _,ok:=records[mac];!ok&&len(records)>=128{return errors.New("WOL registry full")}
  records[mac]=q.Name
 case "wol-remove":
  if q.Name!=""{return errors.New("invalid WOL request")}
  if _,ok:=records[mac];!ok{return errors.New("WOL device not registered")}
  delete(records,mac)
 case "wol-wake":
  if q.Name!=""||!q.Confirm{return errors.New("explicit wake confirmation required")}
  if _,ok:=records[mac];!ok{return errors.New("WOL device not registered")}
  if !m.lastWOL.IsZero()&&time.Since(m.lastWOL)<2*time.Second{return errors.New("WOL rate limit; retry manually")}
  m.lastWOL=time.Now()
  if e=sendWOL(m.c,mac);e!=nil{return errors.New("local magic packet send failed")}
  return nil
 default:return errors.New("unsupported WOL action")
 }
 b,e:=json.Marshal(records);if e!=nil{return e};return atomic(wolPath,b)
}
