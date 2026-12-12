"use strict";
const $ = id => document.getElementById(id);
const video = $("video");
let active = null, stopAt = null;
const decisions = new Map();
function node(tag,text,cls){const e=document.createElement(tag);if(text!==undefined)e.textContent=text;if(cls)e.className=cls;return e;}
function save(name,value){const a=node("a");const url=URL.createObjectURL(new Blob([JSON.stringify(value,null,2)],{type:"application/json"}));a.href=url;a.download=name;a.click();setTimeout(()=>URL.revokeObjectURL(url),1000);}
function seek(a,b){video.currentTime=Math.max(0,a/1000);stopAt=b/1000;video.play().catch(e=>{$("message").textContent=e.message;});}
video.addEventListener("timeupdate",()=>{if(stopAt!==null&&video.currentTime>=stopAt){video.pause();stopAt=null;}});
video.addEventListener("seeking",()=>{if(stopAt!==null&&video.currentTime>stopAt)stopAt=null;});
async function boot(){
 const response=await fetch("plan.json");if(!response.ok)throw Error("无法读取计划");
 const {ref,plan,suggest_kinds=[]}=await response.json();
 const tokens=plan.tokens;const candidates=plan.candidates;
 const textFor=ids=>(ids||[]).map(i=>tokens[i].text).join("");
 const elements=new Map();
 const transcript=$("transcript");
 function paint(){
   const approved=new Set();for(const c of candidates)if(decisions.get(c.id)?.decision==="delete")for(const i of c.delete_tokens||[])approved.add(i);
   for(const [i,e] of elements){e.className="token";if(approved.has(i))e.classList.add("deleted");if(active?.delete_tokens?.includes(i))e.classList.add("target");if(active?.compare_tokens?.includes(i))e.classList.add("compare");}
   $("progress").textContent="已审核 "+decisions.size+" / "+candidates.length+"；删除 "+[...decisions.values()].filter(x=>x.decision==="delete").length;
   $("export").disabled=decisions.size!==candidates.length;
 }
 for(const t of tokens){const e=node("button",t.text,"token");e.title=(t.start_ms/1000).toFixed(2)+"s";e.onclick=()=>{video.currentTime=t.start_ms/1000;stopAt=null;};elements.set(t.index,e);transcript.append(e);}
 function select(c){
   active=c;$("detail").textContent=c.id+" · "+c.kind+" · "+(c.proposed_range.start_ms/1000).toFixed(2)+"–"+(c.proposed_range.end_ms/1000).toFixed(2)+"s";
   const first=c.delete_tokens?.[0];if(first!==undefined)elements.get(first)?.scrollIntoView({block:"nearest"});paint();
 }
 for(const c of candidates){
   const row=node("div",undefined,"item");const title=node("button",c.id+" · "+c.kind);title.onclick=()=>select(c);row.append(title,node("div",c.reason,"muted"));if(suggest_kinds.includes(c.kind))row.append(node("div","历史偏好：建议重点审核删除（尚未批准）","muted"));
   if(c.delete_tokens?.length)row.append(node("div","候选："+textFor(c.delete_tokens)));
   if(c.compare_tokens?.length){row.append(node("div","对照："+textFor(c.compare_tokens)));const compare=node("button","播放对照");compare.onclick=()=>{select(c);const ids=c.compare_tokens;seek(tokens[ids[0]].start_ms,tokens[ids[ids.length-1]].end_ms);};row.append(compare);}
   const reason=node("textarea");reason.placeholder="可选：人工修正原因";const status=node("span"," 未审核","muted");
   for(const [label,decision] of [["保留","keep"],["删除","delete"]]){const b=node("button",label);b.onclick=()=>{select(c);decisions.set(c.id,{id:c.id,decision,reason:reason.value.trim().slice(0,512)});status.textContent=" "+label;paint();};row.append(b);}
   reason.oninput=()=>{if(decisions.has(c.id))decisions.get(c.id).reason=reason.value.trim().slice(0,512);};
   row.append(status,reason);$("candidates").append(row);
 }
 $("play").onclick=()=>{if(active)seek(active.proposed_range.start_ms,active.proposed_range.end_ms);};
 $("seam").onclick=()=>{if(active)seek(active.proposed_range.start_ms-1500,Math.min(plan.source.duration_ms,active.proposed_range.end_ms+1500));};
 $("export").onclick=()=>{if(decisions.size!==candidates.length)return;const rows=candidates.map(c=>decisions.get(c.id));const ids=rows.filter(x=>x.decision==="delete").map(x=>x.id);if(ids.length>128){$("message").textContent="超过128个删除候选，需分批审核。";return;}save("approval.json",{plan:ref,approved_candidate_ids:ids});save("feedback.json",{plan:ref,decisions:rows});$("message").textContent="已请求导出两个文件；浏览器可能询问是否允许多个下载。渲染仍会重新验证词边界及删除比例。";};
 paint();
}
boot().catch(e=>{$("message").textContent=e.message;});
