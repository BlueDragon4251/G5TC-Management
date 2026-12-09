package main

import (
 "context"
 "errors"
 "net"
 "net/netip"
 "syscall"
)

const tailDevice = "tailscale0"

// SO_BINDTODEVICE stores an interface index, not a persistent name. A new
// TUN device with the same name/IP does not revive sockets on the old index.
func tailIndex(ip string)(int,error){
 if !tsAddr(ip){return 0,errors.New("invalid Tailscale IPv4")}
 dev,e:=net.InterfaceByName(tailDevice)
 if e!=nil{return 0,e}
 if dev.Flags&net.FlagUp==0{return 0,errors.New("Tailscale interface down")}
 addrs,e:=dev.Addrs();if e!=nil{return 0,e}
 for _,a:=range addrs{
  prefix,e:=netip.ParsePrefix(a.String())
  if e==nil&&prefix.Addr().String()==ip{return dev.Index,nil}
 }
 return 0,errors.New("Tailscale IPv4 not assigned")
}
func tailBindingCurrent(bound int,ip string,lookup func(string)(int,error))bool{
 current,e:=lookup(ip)
 return e==nil&&bound>0&&current==bound
}
func listenTail(ip,port string)(net.Listener,int,error){
 index,e:=tailIndex(ip);if e!=nil{return nil,0,e}
 lc:=net.ListenConfig{Control:func(network,address string,raw syscall.RawConn)error{
  var se error
  e:=raw.Control(func(fd uintptr){se=syscall.SetsockoptString(int(fd),syscall.SOL_SOCKET,syscall.SO_BINDTODEVICE,tailDevice)})
  if e!=nil{return e};return se
 }}
 ln,e:=lc.Listen(context.Background(),"tcp4",net.JoinHostPort(ip,port))
 if e!=nil{return nil,0,e}
 // Check again after bind to catch changes during setup.
 if !tailBindingCurrent(index,ip,tailIndex){ln.Close();return nil,0,errors.New("Tailscale interface changed during bind")}
 return ln,index,nil
}
