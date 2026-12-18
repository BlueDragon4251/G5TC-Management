package main

import (
    _ "embed"
    "errors"
    "fmt"
    "log"
    "os"
    "os/exec"
    "strings"
    "syscall"
    "time"
)

//go:embed diag-watch.sh
var watchSource string

const sendFlag=diagDir+"/forward.enabled"

func forwardingEnabled()bool{
    fi,e:=os.Lstat(sendFlag)
    return e==nil&&fi.Mode().IsRegular()&&fi.Mode().Perm()&0022==0
}
func diagControl(action string)error{
    h,e:=readTrim(ad+"/site")
    if e!=nil||h!="1"{return errors.New("diagnostic sender is only for physical House 1")}
    if action=="diag-disable"{
        if e=os.Remove(sendFlag);e!=nil&&!os.IsNotExist(e){return e}
        fmt.Println("Forwarding disabled. Local Watch is independent.")
        return nil
    }
    if action=="diag-enable"{
        if e=os.MkdirAll(diagDir,0700);e!=nil{return e}
        fi,err:=os.Lstat(diagDir)
        if err!=nil||!fi.IsDir()||fi.Mode().Perm()&0022!=0{return errors.New("invalid diagnostics directory")}
        if !forwardingEnabled(){
            _=os.Remove("/tmp/g5tc-forward.status")
            if e=atomic(sendFlag,[]byte("house1-to-house2\n"));e!=nil{return e}
        }
    }
    fmt.Printf("forwarding_enabled=%t\n",forwardingEnabled())
    if status,e:=readTrim("/tmp/g5tc-forward.status");e==nil{fmt.Println(status)}
    return nil
}
// Watch remains a separate shell process. No network request is made from
// the sampling loop. Only the sender reads the paired credentials.
func superviseForwarder(){
    for{
        if forwardingEnabled(){
            e:=exec.Command(base+"/g5tc-home-manager","diag-forward").Run()
            if e!=nil{log.Print("diagnostic sender unavailable; check local Watch and pairing")}
            time.Sleep(30*time.Second)
        }else{time.Sleep(5*time.Second)}
    }
}
func startWatch()error{
    cmd:=exec.Command("/bin/sh","-s","--","start")
    cmd.Stdin=strings.NewReader(watchSource)
    return cmd.Run()
}
func senderLock()(*os.File,error){
    f,e:=os.OpenFile(diagDir+"/send.lock",os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW,0600)
    if e!=nil{return nil,e}
    if e=syscall.Flock(int(f.Fd()),syscall.LOCK_EX|syscall.LOCK_NB);e!=nil{f.Close();return nil,e}
    return f,nil
}
