package main

// Each site owns its MAC register. Odd generations are persistent removal
// markers. Re-enrollment after observing removal starts a new even generation.
// A two-site version vector orders pauses independently from MAC changes.
import (
    "bytes"
    "encoding/json"
    "errors"
    "fmt"
    "log"
    "os"
    "reflect"
    "strings"
    "time"
)

type replica map[string]replicaRow
type replicaRow struct {
    Generation uint64 `json:"g"`
    MAC [2]string `json:"m"`
    Binding [2]uint64 `json:"b"`
    Pause [2]uint64 `json:"p"`
    Until int64 `json:"u"`
}

type replicaDisk struct {
    Version int
    House string
    Data replica
}
type replicaRequest struct {
    Digest string
    Data replica
}
type replicaReply struct {
    Digest string
    Data *replica `json:",omitempty"`
}

var errReplica=errors.New("invalid device replica or conflicting bindings")
const maxReplicaBytes=160*1024

func (db replica) project() registry {
    r:=registry{}
    for h,v:=range db{
        if v.Generation%2==1{continue}
        rec:=roamRecord{Bindings:map[string]string{},PauseUntil:v.Until}
        for i,k:=range []string{"1","2"}{if v.MAC[i]!=""{rec.Bindings[k]=v.MAC[i]}}
        r[h]=rec
    }
    return r
}

func (db replica) check()error{
    if db==nil || len(db)>1024{return errReplica}
    for hash,v:=range db{
        if !validToken(hash)||hash!=strings.ToLower(hash)||v.Generation>=1<<60{return errReplica}
        if v.Generation%2==1{
            if v!=(replicaRow{Generation:v.Generation}){return errReplica}
            continue
        }
        for i:=range v.MAC{
            if (v.MAC[i]=="")!=(v.Binding[i]==0)||v.Binding[i]>=1<<60||v.Pause[i]>=1<<60{return errReplica}
        }
        if v.Until < 0 || v.Until>1<<40{return errReplica}
    }
    if e:=validateRegistry(db.project());e!=nil{return errReplica}
    if b,e:=json.Marshal(db);e!=nil||len(b)>maxReplicaBytes{return errReplica}
    return nil
}
func (db replica) sum()string{ b,_:=json.Marshal(db);return digest(string(b)) }
func copyReplica(a replica)replica{
    b:=replica{};for k,v:=range a{b[k]=v};return b
}
func seedReplica(r registry)replica{
    db:=replica{}
    for hash,rec:=range r{
        v:=replicaRow{Until:rec.PauseUntil}
        for i,k:=range []string{"1","2"}{
            if mac:=rec.Bindings[k];mac!=""{v.MAC[i]=mac;v.Binding[i]=1}
        }
        db[hash]=v
    }
    return db
}
func (db replica) edit(q roamRequest, now time.Time)(replica,error){
    old:=db.project()
    updated,e:=applyRoam(old,q,now);if e!=nil{return nil,e}
    key:=q.Hash;if q.ID!=""{key=hashForID(old,q.ID)}
    if key==""{return db,nil}
    row:=db[key];rec,exists:=updated[key]
    if !exists && q.Action!="remove"{return db,nil}
    next:=copyReplica(db)
    if q.Action=="remove"{
        next[key]=replicaRow{Generation:row.Generation+1}
    }else{
        if row.Generation%2==1{row=replicaRow{Generation:row.Generation+1}}
        i:=0;if q.House=="2"{i=1}
        if mac:=rec.Bindings[q.House];mac!=row.MAC[i]{row.MAC[i]=mac;row.Binding[i]++}
        if q.Action=="pause"||q.Action=="resume"{row.Pause[i]++;row.Until=rec.PauseUntil}
        next[key]=row
    }
    return next,next.check()
}
func mergeReplica(a,b replica)(replica,error){
    if e:=b.check();e!=nil{return nil,e}
    out:=copyReplica(a)
    for k,y:=range b{
        x,ok:=out[k]
        if !ok||y.Generation>x.Generation{out[k]=y;continue}
        if y.Generation<x.Generation||x.Generation%2==1{continue}
        for i:=range x.MAC{
            if y.Binding[i]>x.Binding[i]{x.Binding[i]=y.Binding[i];x.MAC[i]=y.MAC[i]
            }else if y.Binding[i]==x.Binding[i]&&y.MAC[i]!=x.MAC[i]{return nil,errReplica}
        }
        // Concurrent resume beats pause. Of two concurrent pauses use the earlier expiry.
        left:=x.Pause[0]>y.Pause[0]||x.Pause[1]>y.Pause[1]
        right:=x.Pause[0]<y.Pause[0]||x.Pause[1]<y.Pause[1]
        if !left&&!right&&x.Until!=y.Until{return nil,errReplica}
        if right&&(!left||y.Until<x.Until){x.Until=y.Until}
        for i:=range x.Pause{if y.Pause[i]>x.Pause[i]{x.Pause[i]=y.Pause[i]}}
        out[k]=x
    }
    return out,out.check()
}
func readReplica(raw []byte,house string)(replica,error){
    var d replicaDisk
    if strictReader(bytes.NewReader(raw),&d)!=nil||d.Version!=2||d.House!=house||d.Data.check()!=nil{return nil,errReplica}
    return d.Data,nil
}
// All commits and snapshots are serialized locally. An in-flight exchange
// always merges into the current state, including edits made during the call.
func (c *cluster) commitReplica(next replica)error{
    if reflect.DeepEqual(c.db,next){return nil}
    if e:=next.check();e!=nil{return e}
    raw,e:=json.Marshal(replicaDisk{2,c.house,next});if e!=nil{return e}
    if e=atomic(c.dbPath,raw);e!=nil{return errors.New("cannot persist device replica")}
    c.db=next;c.records=next.project()
    return nil
}
func (c *cluster) localEdit(q roamRequest,now time.Time)error{
    next,e:=c.db.edit(q,now);if e!=nil{return e}
    return c.commitReplica(next)
}
func (c *cluster) writable()bool{c.mu.Lock();defer c.mu.Unlock();return c.db!=nil}
func (c *cluster) respondReplica(req replicaRequest)(replicaReply,bool,error){
    c.mu.Lock();defer c.mu.Unlock()
    var reply replicaReply
    if c.house!="2"{return reply,false,errReplica}
    // Only the old authority seeds a pair. Never seed from a stale v1 cache.
    db:=c.db
    if db==nil{
        if req.Digest!=""||req.Data!=nil{return reply,false,errReplica}
        db=seedReplica(c.records)
    }
    if req.Data!=nil{
        if req.Digest!=req.Data.sum(){return reply,false,errReplica}
        var err error
        db,err=mergeReplica(db,req.Data);if err!=nil{return reply,false,err}
    }
    if req.Data==nil&&req.Digest!=""&&!validToken(req.Digest){return reply,false,errReplica}
    changed:=!reflect.DeepEqual(db,c.db)
    if e:=c.commitReplica(db);e!=nil{return reply,false,e}
    reply.Digest=db.sum()
    if reply.Digest!=req.Digest{snap:=copyReplica(db);reply.Data=&snap}
    if req.Data!=nil||req.Digest==reply.Digest{c.lastSync=time.Now()}
    return reply,changed,nil
}
func (c *cluster) exchangeReplica(call func(replicaRequest)(replicaReply,error))(bool,error){
    c.opMu.Lock();defer c.opMu.Unlock()
    c.mu.Lock()
    req:=replicaRequest{}
    if c.db!=nil{
        req.Digest=c.db.sum()
        if c.syncDigest!=req.Digest{req.Data=copyReplica(c.db)}
    }
    c.mu.Unlock()
    reply,e:=call(req);if e!=nil{return false,e}
    c.mu.Lock();defer c.mu.Unlock()
    if !validToken(reply.Digest){return false,errReplica}
    if reply.Data==nil{
        if reply.Digest!=req.Digest||c.db==nil{return false,errReplica}
    }else{
        if reply.Digest!=(*reply.Data).sum(){return false,errReplica}
        merged,e:=mergeReplica(c.db,*reply.Data);if e!=nil{return false,e}
        if e=c.commitReplica(merged);e!=nil{return false,e}
    }
    c.syncDigest=reply.Digest
    c.lastSync=time.Now()
    return reply.Data!=nil,nil
}
func (m *manager) replicaLoop(){
    failed:=false
    for{
        changed,e:=m.cluster.exchangeReplica(func(q replicaRequest)(replicaReply,error){
            r,e:=m.cluster.call(peerRequest{Op:"sync-v2",Sync:&q},8*time.Second)
            if e!=nil{return replicaReply{},e}
            if r.Sync==nil{return replicaReply{},errReplica}
            return *r.Sync,nil
        })
        if e!=nil&&!failed{log.Print("device registry sync unavailable, retaining local data")}
        if failed&&e==nil{log.Print("device registry sync restored")}
        failed=e!=nil
        if changed{m.projectNow()}
        time.Sleep(10*time.Second)
    }
}
func (c *cluster) includeOffline(site *routerView){
    if !c.writable(){return}
    known:=map[string]bool{}
    for _,d:=range site.Devices{known[d.ID]=true}
    for hash,r:=range c.snapshot(){
        id:=deviceID(hash);if known[id]{continue}
        d:=adminDevice{ID:id,State:"pending",MAC:r.Bindings[otherHouse(c.house)]}
        if left:=r.PauseUntil-time.Now().Unix();left>0&&left<=3600{d.State="paused";d.Remaining=int(left)}
        site.Devices=append(site.Devices,d)
    }
}
func replicaStatus()error{
    h,e:=readTrim(ad+"/site");if e!=nil{return e}
    b,e:=os.ReadFile(base+"/roaming-v2.json");if e!=nil{return errors.New("first sync pending or database missing")}
    db,e:=readReplica(b,h);if e!=nil{return e}
    fmt.Printf("house=%s schema=2 devices=%d removed=%d digest=%s\n",h,len(db.project()),len(db)-len(db.project()),db.sum())
    return nil
}
