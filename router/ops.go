package main

import (
 "encoding/json"
 "errors"
 "net/http"
 "time"
)

type opsRequest struct {
 Net *netCommand `json:",omitempty"`
 House,Action,Channel,Version,SHA256 string
 Policy *backupPolicy `json:",omitempty"`
 Rules *autoRules
}
type opsResult struct {
 Network *netView `json:",omitempty"`
 House,Version,Registry string
 Healthy,Synced,Available bool
 Offer *offer
 Update updateState
 Rules autoRules
 Info *maintenance `json:",omitempty"`
 Reports []backupReport `json:",omitempty"`
 Events []autoEvent
}

func (m *manager) handleOps(w http.ResponseWriter,r *http.Request){
 var q opsRequest
 if readJSON(w,r,&q,4096)!=nil||!validHouse(q.House){problem(w,400,"Ungültiges Haus oder Format");return}
 if q.House==m.c.House{
  v,e:=m.localOps(q)
  if e!=nil{problem(w,409,e.Error());return}
  jsonOut(w,200,v);return
 }
 if m.cluster==nil{problem(w,409,"Keine Kopplung");return}
 reply,e:=m.cluster.call(peerRequest{Op:"ops-v1",Ops:&q},35*time.Second)
 if e!=nil{problem(w,409,e.Error());return}
 if reply.Ops==nil||reply.Ops.House!=q.House{problem(w,409,"Falscher Zielrouter");return}
 jsonOut(w,200,reply.Ops)
}
func (m *manager) localOps(q opsRequest)(*opsResult,error){
 if q.House!=m.c.House||!validHouse(q.House){return nil,errors.New("Falscher Zielrouter")}
 v:=&opsResult{House:q.House,Version:version}
 switch q.Action{
 case "network","network-roam","network-game","network-change":
  if q.Action=="network-change"{
   if q.Net==nil||!q.Net.Confirm{return nil,errors.New("Bestätigung fehlt")}
   if e:=m.netChange(*q.Net);e!=nil{return nil,e}
  }
  v.Network=m.networkView()
  if q.Action=="network-game"{v.Network.Game=m.gamingView()}
  if q.Action=="network-game"||q.Action=="network-roam"{v.Network.Laptops=m.laptopViews();v.Network.Traffic=trial.status()}
  return v,nil
 case "status","inspect","clock-inspect":
 case "backup-history":
  history,e:=loadHistory(backupJournal)
  if e!=nil{return nil,errors.New("Backup-Verlauf nicht lesbar")}
  v.Reports=history.Reports
 case "clock-enable","clock-disable":
  if e:=m.clockControl(q.Action=="clock-enable");e!=nil{return nil,e}
 case "backup-policy":
  if e:=setPolicy(q.House,q.Policy);e!=nil{return nil,e}
 case "backup-now":
  if e:=runBackup(q.House,false);e!=nil{return nil,e}
 case "check":
  f,e:=catalog(q.Channel);if e!=nil{return nil,e}
  v.Offer=f;v.Available=newer(f.Version,version)
 case "rules":
  if q.Rules==nil||!q.Rules.valid(){return nil,errors.New("Ungültige Grenzwerte")}
  b,_:=json.Marshal(q.Rules)
  if e:=atomic(rulesFile,b);e!=nil{return nil,e}
 case "install":
  if !m.readyForUpdate(){return nil,errors.New("DNS, Registrierung oder Listener nicht bereit")}
  if e:=startUpdate(q);e!=nil{return nil,e}
 default:return nil,errors.New("Unbekannte Aktion")
 }
 m.mu.Lock();v.Healthy=m.fresh();m.mu.Unlock()
 if c:=m.cluster;c!=nil{
  c.mu.Lock()
  if c.db!=nil{v.Registry=c.db.sum();v.Synced=time.Since(c.lastSync)<=30*time.Second}
  c.mu.Unlock()
 }
 v.Rules=loadRules()
 v.Update=loadUpdate()
 v.attachEvents(q.Action=="inspect"||q.Action=="clock-inspect")
 if q.Action=="clock-inspect"{clock:=m.clockStatus();v.Info.Clock=&clock}
 return v,nil
}
