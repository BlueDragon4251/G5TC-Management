"use strict";
const $=id=>document.getElementById(id);
const buttons=Array.from(document.querySelectorAll("button[data-seconds]"));
const actions=[$("enroll"),$("resume"),$("remove"),...buttons];
let snapshot=null,reading=null,writing=false,stale=true,feedback="",deadline=0;
function text(id,value){if($(id).textContent!==value)$(id).textContent=value}
function render(){
 const s=snapshot;
 const state=s?.State;
 const allowed=!!s&&s.Authorized===true&&!s.Legacy&&state!=="sync_pending"&&!stale;
 text("connection",stale?"STATUS NICHT BESTÄTIGT":writing?"ÄNDERUNG WIRD VERARBEITET":"LOKALER ROUTER VERBUNDEN");
 text("location",s?.House?"Haus "+s.House+(s.Sync==="connected"?" · beide Häuser gekoppelt":""):"Lokalen Router erkennen …");
 let title="Schutzstatus nicht bestätigt",detail="Status aktualisieren, sobald du im Heimnetz bist.";
 if(s){
  if(s.Legacy){title="Bereits manuell verwaltet";detail="Der Administrator muss den bisherigen manuellen Eintrag entfernen, bevor du dieses Gerät selbst registrieren kannst."}
  else if(state==="sync_pending"){title="Standort wird abgeglichen";detail="Die gemeinsame Registrierung ist noch nicht bestätigt."}
  else if(!s.Authorized){title="Andere Registrierung vorhanden";detail="Dieses Gerät ist bereits mit einer anderen App oder Browsersitzung gekoppelt. Der Administrator kann den alten Eintrag entfernen."}
  else if(!s.Registered){title="Schutz ausgeschaltet";detail="Du kannst die DNS-Filterung für dieses Gerät freiwillig aktivieren."}
  else if(state==="paused"){title="Werbepause aktiv";detail="Der Router setzt den Schutz automatisch wieder fort."}
  else if(state==="active"){title="Schutz aktiv";detail="Die DNS-Anfragen dieses Geräts werden gefiltert."}
  else if(state==="fallback"){title="DNS-Ersatzbetrieb";detail="AdGuard ist aktuell nicht gesund. DNS bleibt erreichbar."}
  else{title="Schutz wird vorbereitet";detail="Die Registrierung ist vorhanden; der Filterstatus wird geprüft."}
 }
 if(stale&&s){detail+=" · Letzter bekannter Stand, derzeit nicht bestätigt."}
 text("state",title);text("detail",detail);
 $("state").dataset.tone=!stale&&state==="active"&&allowed?"active":stale||state==="paused"||state==="fallback"?"warning":"normal";
 $("enrollGroup").hidden=!(s&&!s.Registered&&s.Authorized&&!s.Legacy&&state!=="sync_pending");
 $("pauseGroup").hidden=!(s&&s.Registered&&s.Authorized&&!s.Legacy&&state!=="paused"&&state!=="sync_pending");
 $("resume").hidden=!(s&&s.Registered&&s.Authorized&&!s.Legacy&&state==="paused");
 $("remove").hidden=!(s&&s.Registered&&s.Authorized&&!s.Legacy&&state!=="sync_pending");
 $("countdown").hidden=!(s&&state==="paused"&&!stale);
 for(const b of actions)b.disabled=writing||!allowed;
 $("refresh").disabled=writing;
 $("feedback").hidden=!feedback;text("feedback",feedback);
 timer();
}
function timer(){
 if($("countdown").hidden)return;
 const n=Math.max(0,Math.ceil((deadline-Date.now())/1000));
 text("countdown",Math.floor(n/60)+":"+String(n%60).padStart(2,"0"));
}
async function request(path,body,timeout){
 const controller=new AbortController();const t=setTimeout(()=>controller.abort(),timeout);
 try{
  const init={method:body===undefined?"GET":"POST",credentials:"same-origin",cache:"no-store",redirect:"error",signal:controller.signal,headers:{"X-Home-Protect-Web":"1","Accept":"application/json"}};
  if(body!==undefined){init.headers["Content-Type"]="application/json";init.body=JSON.stringify(body)}
  const r=await fetch(path,init);const data=await r.json();
  if(!r.ok)throw new Error(typeof data.Error==="string"?data.Error:"Router-Fehler "+r.status);
  if(!["1","2"].includes(data.House)||typeof data.Registered!=="boolean"||typeof data.Authorized!=="boolean")throw new Error("Ungültige Router-Antwort");
  return data;
 }finally{clearTimeout(t)}
}
function apply(data){
 snapshot=data;stale=false;deadline=Date.now()+Math.max(0,Number(data.Remaining)||0)*1000;
}
function refresh(){
 if(writing)return Promise.resolve();
 if(reading)return reading;
 reading=(async()=>{
  try{apply(await request("/api/self",undefined,25000))}
  catch(e){stale=true;feedback=feedback||"Keine bestätigte Verbindung zum lokalen Router."}
  finally{reading=null;render()}
 })();
 return reading;
}
async function mutate(action,body={}){
 if(writing||stale||!snapshot?.Authorized||snapshot.Legacy)return;
 writing=true;feedback="";render();
 if(reading)await reading;
 try{
  if(stale||!snapshot?.Authorized||snapshot.Legacy)throw new Error("Status nicht aktuell");
  // One explicit write, never automatically repeated.
  apply(await request("/api/self/"+action,body,90000));
  feedback="Router hat die Änderung bestätigt.";
 }catch(e){stale=true;feedback="Änderung nicht sicher bestätigt: "+(e.message||"Verbindung unterbrochen")+". Status wird neu geprüft."}
 finally{writing=false;render();await refresh()}
}
$("enroll").addEventListener("click",()=>mutate("enroll"));
for(const b of buttons)b.addEventListener("click",()=>mutate("pause",{Seconds:Number(b.dataset.seconds)}));
$("resume").addEventListener("click",()=>mutate("resume"));
$("remove").addEventListener("click",()=>{if(confirm("Dieses Gerät aus Home Protect abmelden?"))mutate("remove")});
$("refresh").addEventListener("click",()=>{feedback="";refresh()});
document.addEventListener("visibilitychange",()=>{if(!document.hidden)refresh()});
window.addEventListener("pageshow",()=>refresh());
window.addEventListener("online",()=>refresh());
setInterval(()=>{if(!document.hidden)refresh()},8000);
setInterval(timer,1000);
render();refresh();
