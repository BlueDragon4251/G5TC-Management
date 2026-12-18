package main

import (
    "encoding/json"
    "errors"
    "fmt"
    "net/http"
    "net/http/httptest"
    "os"
    "path/filepath"
    "reflect"
    "strings"
    "testing"
    "time"
)
func pairForTest(t *testing.T)(*cluster,*cluster,func()){
    t.Helper()
    a:=&cluster{house:"1",dbPath:filepath.Join(t.TempDir(),"one"),records:registry{digest("stale"):{Bindings:map[string]string{"1":"02:00:00:00:00:99"}}}}
    b:=&cluster{house:"2",dbPath:filepath.Join(t.TempDir(),"two"),records:registry{}}
    syncPair:=func(){
        t.Helper()
        _,e:=a.exchangeReplica(func(q replicaRequest)(replicaReply,error){
            in,_:=json.Marshal(q);var req replicaRequest
            if e:=json.Unmarshal(in,&req);e!=nil{t.Fatal(e)}
            r,_,err:=b.respondReplica(req)
            if err!=nil{return r,err}
            out,_:=json.Marshal(r);var reply replicaReply
            err=json.Unmarshal(out,&reply)
            return reply,err
        })
        if e!=nil{t.Fatal(e)}
    }
    syncPair()
    if len(a.records)!=0||a.db==nil||b.db==nil{t.Fatal("bad bootstrap")}
    return a,b,syncPair
}
func enrollTest(t *testing.T,c *cluster,id,mac string){
    t.Helper();if e:=c.transact(roamRequest{House:c.house,Hash:digest(id),MAC:mac,Action:"enroll"});e!=nil{t.Fatal(e)}
}
func editTest(t *testing.T,c *cluster,id,action string){
    t.Helper();if e:=c.transact(roamRequest{House:c.house,ID:deviceID(digest(id)),Action:action,Seconds:60});e!=nil{t.Fatal(e)}
}
func TestBothHousesWriteOffline(t *testing.T){
    a,b,pair:=pairForTest(t)
    enrollTest(t,a,"one","02:00:00:00:00:01")
    enrollTest(t,b,"two","02:00:00:00:00:02")
    pair();pair()
    if len(a.records)!=2||!reflect.DeepEqual(a.db,b.db){t.Fatal("lost offline devices")}
    editTest(t,a,"one","pause");editTest(t,b,"one","resume")
    editTest(t,b,"two","pause")
    pair()
    if a.records[digest("one")].PauseUntil!=0||a.records[digest("two")].PauseUntil==0{t.Fatal("pause conflict")}
    editTest(t,b,"one","remove")
    editTest(t,a,"one","pause")
    stale:=copyReplica(a.db)
    pair()
    if len(a.records)!=1||!reflect.DeepEqual(a.db,b.db){t.Fatal("remove lost")}
    raw,e:=os.ReadFile(a.dbPath);if e!=nil{t.Fatal(e)}
    reboot,e:=readReplica(raw,"1");if e!=nil||!reflect.DeepEqual(reboot,a.db){t.Fatal("restart",e)}
    again,e:=mergeReplica(reboot,stale);if e!=nil||len(again.project())!=1{t.Fatal("resurrection")}
    enrollTest(t,a,"one","02:00:00:00:00:03")
    pair();if len(b.records)!=2||b.records[digest("one")].PauseUntil!=0{t.Fatal("explicit re-enroll")}
    if _,e=b.authority(roamRequest{House:"1",Action:"snapshot"});e==nil{t.Fatal("legacy writer still enabled")}
}
func TestSameTokenOfflineAndInflightEdit(t *testing.T){
    a,b,pair:=pairForTest(t)
    enrollTest(t,a,"one","02:00:00:00:00:01")
    enrollTest(t,b,"one","02:00:00:00:00:02")
    _,e:=a.exchangeReplica(func(q replicaRequest)(replicaReply,error){
        r,_,e:=b.respondReplica(q)
        editTest(t,a,"one","pause")
        return r,e
    })
    if e!=nil{t.Fatal(e)};pair()
    if len(b.records[digest("one")].Bindings)!=2||b.records[digest("one")].PauseUntil==0{t.Fatal("lost edit")}
    _,_=a.exchangeReplica(func(q replicaRequest)(replicaReply,error){return replicaReply{},errors.New("offline")})
    editTest(t,a,"one","resume")
    pair()
    if !reflect.DeepEqual(a.db,b.db)||b.records[digest("one")].PauseUntil!=0{t.Fatal("resume lost")}
    view:=routerView{House:"1"}
    a.includeOffline(&view)
    if len(view.Devices)!=1||view.Devices[0].Present||view.Devices[0].LastSeen!=0{t.Fatal("false presence")}
}
func TestReplicaValidationAndFailure(t *testing.T){
    a,b,_:=pairForTest(t)
    enrollTest(t,a,"one","02:00:00:00:00:01")
    bad:=copyReplica(a.db)
    bad[digest("collision")]=bad[digest("one")]
    if _,_,e:=b.respondReplica(replicaRequest{Data:bad,Digest:bad.sum()});e==nil||len(b.records)!=0{t.Fatal("collision")}
    a.dbPath=filepath.Join(t.TempDir(),"missing","file")
    if a.transact(roamRequest{House:"1",ID:deviceID(digest("one")),Action:"remove"})==nil||len(a.records)!=1{t.Fatal("write failure")}
    raw,_:=json.Marshal(replicaDisk{2,"1",a.db});if _,e:=readReplica(raw,"2");e==nil{t.Fatal("wrong house")}
}
func sampleMetric(slot int64)string{
    return fmt.Sprintf("2026-12-18T17:14:00Z house=1 slot=%d up=2384 load=2.14/2.17 tasks=2/885 mem=517364/262140/212208 ct=321/65536 lan=1 ts=34 tcp=2222,9445,9444,9443, HM=22218/12116/0/8/9/1281 AG=21767/156292/0/10/18/1960 TS=21423/44984/0/11/32/1000 wan=ok peer=ok net=452542/0/3956/960106/0/0 tz0=-273000 cpu=953902/646554 src=v3 checked=%d via=ok dns=ok kernel=ct_full@100.30",slot,slot+15)
}
func TestMetricsMirror(t *testing.T){
    d:=t.TempDir();if e:=os.Chmod(d,0700);e!=nil{t.Fatal(e)}
    now:=time.Now().Unix()/60*60
    one,two:=sampleMetric(now-60),sampleMetric(now)
    p:=filepath.Join(d,"watch.log");os.WriteFile(p,[]byte("# head\n"+one+"\nsecret\n"+two+"\npartial"),0600)
    batch,e:=pendingMetrics(d,0,now);if e!=nil||len(batch)!=2{t.Fatal(batch,e)}
    for i:=0;i<2;i++{
        ack,e:=saveMetrics(d,batch,now,diagSize);if e!=nil||ack!=digest(two){t.Fatal(ack,e)}
    }
    log:=filepath.Join(d,"house1.log");raw,_:=os.ReadFile(log)
    if string(raw)!=one+"\n"+two+"\n"{t.Fatal("duplicate")}
    for _,bad:=range []string{one+"\nsecret",strings.Replace(one,"house=1","house=2",1),sampleMetric(now+3600),"token"}{
        if _,e:=saveMetrics(d,[]string{bad},now,diagSize);e==nil{t.Fatal("accepted invalid metric")}
    }
    os.WriteFile(log,append(raw,[]byte("partial")...),0600)
    if _,e:=saveMetrics(d,[]string{sampleMetric(now+60)},now+60,1);e!=nil{t.Fatal(e)}
    prev,_:=os.ReadFile(filepath.Join(d,"house1.prev"));if string(prev)!=string(raw){t.Fatal("rotation")}
}
func TestDiagnosticsDoNotMarkRegistryConnected(t *testing.T){
    key:=digest("shared")
    m:=&manager{c:config{House:"1"},cluster:&cluster{house:"1",cfg:peerConfig{PeerIP:"100.64.1.1",SharedKey:key}}}
    for _,op:=range []string{"diag-v1","sync-v2"}{
        r:=httptest.NewRequest(http.MethodPost,peerPath,strings.NewReader("{\"Op\":\""+op+"\"}"))
        r.RemoteAddr="100.64.1.1:1234";r.Header.Set("Authorization","Bearer "+key);r.Header.Set("Content-Type","application/json")
        w:=httptest.NewRecorder();m.peerHandler(w,r);if w.Code!=403{t.Fatal(w.Code)}
    }
    if m.cluster.syncState()!="offline"{t.Fatal("fake sync")}
}
func TestAuthenticatedReplicaEndpointAndLegacyFence(t *testing.T){
    key:=digest("paired")
    c:=&cluster{house:"2",dbPath:filepath.Join(t.TempDir(),"state"),cfg:peerConfig{PeerIP:"100.64.1.1",SharedKey:key},records:registry{}}
    // Avoid system tools by using an already bootstrapped replica.
    if _,_,e:=c.respondReplica(replicaRequest{});e!=nil{t.Fatal(e)}
    m:=&manager{c:config{House:"2"},cluster:c}
    post:=func(q peerRequest,secret string)int{
        raw,_:=json.Marshal(q)
        r:=httptest.NewRequest(http.MethodPost,peerPath,strings.NewReader(string(raw)))
        r.RemoteAddr="100.64.1.1:1234";r.Header.Set("Authorization","Bearer "+secret);r.Header.Set("Content-Type","application/json")
        w:=httptest.NewRecorder();m.peerHandler(w,r);return w.Code
    }
    q:=peerRequest{Op:"sync-v2",Sync:&replicaRequest{Digest:c.db.sum()}}
    if post(q,key)!=200||post(q,digest("wrong"))!=403{t.Fatal("sync authentication")}
    if post(peerRequest{Op:"registry",Change:roamRequest{House:"1",Action:"snapshot"}},key)!=409{t.Fatal("legacy write path not sealed")}
    if post(peerRequest{Op:"diag-v1"},digest("wrong"))!=403{t.Fatal("diagnostics accepted")}
}
func TestReplicaPauseExpiryAndOfflineVisit(t *testing.T){
    a,b,pair:=pairForTest(t)
    enrollTest(t,b,"X","02:00:00:00:00:02");pair()
    now:=time.Unix(1797609000,0)
    if e:=a.localEdit(roamRequest{House:"1",Action:"visit",Hash:digest("X"),MAC:"02:00:00:00:00:05"},now);e!=nil{t.Fatal(e)}
    if e:=b.localEdit(roamRequest{House:"2",Action:"pause",ID:deviceID(digest("X")),Seconds:60},now);e!=nil{t.Fatal(e)}
    pair()
    dev,paused:=projectRegistry(a.snapshot(),"1",nil,now.Add(61*time.Second))
    if len(paused)!=0||len(dev)!=1||len(a.records[digest("X")].Bindings)!=2{t.Fatal("late pause replay or lost local visit")}
}
