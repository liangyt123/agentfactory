"use strict";
const $ = id => document.getElementById(id);
const show = (el, yes) => { el.hidden = !yes; };
const put = (id, value) => { $(id).textContent = value; };
const el = (tag, cls, text) => {
  const node = document.createElement(tag);
  if (cls) node.className = cls;
  if (text) node.textContent = text;
  return node;
};
const button = (title, cls, action) => {
  const b = el("button", cls, title);
  b.type = "button"; b.onclick = action; return b;
};
const stageNames = {
  queued:"排队中",inspect:"检查视频",analyze:"分析剪辑风格",verify_template:"检查模板",
  transcribe:"转录与粗剪",direct:"安排分镜",design:"设计画面",assets:"准备素材",
  render:"合成视频",verify:"检查成片",done:"完成"
};
const reasons = {
  unchanged_revision:"返工结果与退回版本完全相同，已拦截，请检查导演决策。",
  same_reference:"口播原片与参考视频是同一份文件，请选择未剪辑的原片。",
  invalid_job:"任务信息不完整，请重新选择文件和模板。",
  engine_unavailable:"制作服务尚未配置完整，暂时无法处理。请联系工作区管理员。",
  output_conflict:"已存在同一任务的制作记录，已暂停以避免覆盖。",
  template_unavailable:"模板暂不可用，请选择已就绪的模板或重新创建。",
  source_changed:"原文件与上传记录不一致，请重新上传。",
  storage_unavailable:"暂时无法保存，请检查工作区存储或联系管理员。",
  template_summary_unavailable:"模板无法验证其适用剪法，未加入可用模板。",
  template_changed:"模板版本校验失败，未继续制作。请重新选择模板。",
  quality_not_accepted:"成片未通过质量检查，暂不提供下载。",
  decision_unavailable:"剪辑分析服务暂不可用，任务已暂停。",
  blocked_review:"独立音画审片暂不可用，未生成可下载成片。",
  waiting_assets:"等待通过校验的本地素材。素材到齐后会接着制作。",
  waiting_assets_budget_exhausted:"等待素材超时，未生成成片，已有制作记录已保留。",
  asset_approval_invalid:"本地素材或来源凭据无法验证，未放入成片。",
  interrupted_unverified:"任务中断且没有可验证的续跑点，未重复转录或交付。",
  recovery_budget_exhausted:"安全续跑次数已用完，未交付成片。",
  required_visual_needs_sourcing:"必需画面尚未获得可用素材，作品未发布。",
  workflow_blocked:"制作流程未通过检查，未发布作品。",
  workflow_failed:"处理发生错误，未发布结果。请联系管理员。",
  interrupted:"任务中断，已保留本次制作记录。请联系管理员恢复。",
  material_required:"必要素材尚未备齐，已暂停合成。",
  invalid_video:"请使用带声音的有效 MP4、MOV 或 M4V 视频，最长 60 分钟，画面不超过 4K。",
  invalid_name:"请输入 1 至 60 个字符的名称。",
  session:"工作区已断开，请刷新页面。",
  busy:"同时上传的文件过多，请稍后再试。",
  capacity:"工作区容量或并行任务已达上限，请稍后再试或联系管理员。",
  too_large:"请选择 512 MB 以内的视频。",
  conflict:"本次提交与先前内容不一致，请刷新后重试。",
  network:"连接中断，请稍后重试。重复提交同一请求不会重复制作。"
};
const message = code => reasons[code] || "工作区暂不可用，请稍后再试。";
const statusName = p => ({pending:"待审片",accepted:"人工已通过",returned:"已退回"})[p.review] || ({blocked:"需处理",failed:"未完成",ready:"已就绪",completed:"已完成"})[p.status] || stageNames[p.stage] || "处理中";
const active = p => ["queued","running"].includes(p.status);
const status = p => el("span","status "+(active(p)?"active":p.reason?"bad":"good"),statusName(p));
const project = id => state.find(p => p.id === id);
const template = selection => state.find(p => p.kind === "learn" && p.selection === selection);
const fileSize = n => (n / 1048576).toFixed(1)+" MB";
const clock = ms => Math.floor(ms/60000)+":"+String(Math.floor(ms/1000)%60).padStart(2,"0");
const date = ts => new Date(ts).toLocaleString("zh-CN",{month:"numeric",day:"numeric",hour:"2-digit",minute:"2-digit",hour12:false});
const filename = file => file.name.replace(/\.[^.]+$/,"").trim().slice(0,60);
const key = () => Array.from(crypto.getRandomValues(new Uint8Array(16)), n => n.toString(16).padStart(2,"0")).join("");
const src = (p,tail) => "/api/jobs/"+p.id+"/"+tail;
const cover = p => {const img=el("img");img.src=src(p,"cover");img.alt="";img.loading="lazy";return img;};
let state=[],chosen="",rawFile=null,refFile=null,videoURL="",timer=null,uploading=false;
let openID="",detailState="",rawKey="",refKey="",loadSeq=0,refreshTimer=0,warning="";
function note(text) {
  clearTimeout(timer);put("toast",text);show($("toast"),true);
  timer = setTimeout(()=>show($("toast"),false),3500);
}
function warn(text) {
  put("warning",text);show($("warning"),!!text);
}
function page() {
  const current=["templates","projects"].includes(location.hash.slice(1))?location.hash.slice(1):"create";
  for(const id of ["create","templates","projects"]) show($(id),id===current);
  document.querySelectorAll("nav a").forEach(a=>{
    if(a.hash==="#"+current)a.setAttribute("aria-current","page");else a.removeAttribute("aria-current");
  });
  document.title=$(current).querySelector("h1").textContent+" · AgentFactory";
  if(current!=="create")$("player").pause();
  window.scrollTo(0,0);
}
window.addEventListener("hashchange",page);
const select = p => {
  if(p.status!=="ready"||uploading)return;
  chosen=p.id;rawKey="";sync();location.hash="create";
};
function ready() {
  const t=project(chosen);
  const ok=t?.status==="ready";
  $("produce").disabled = uploading || !ok || !rawFile;
  $("start").disabled = uploading || !refFile || !$("ref-title").value.trim();
  for(const id of ["source","remove","replace","reference-drop","name","ref-title","choose","import"]) $(id).disabled=uploading;
  document.querySelectorAll("[data-learn]").forEach(b=>b.disabled=uploading);
  put("template-name",t?t.name:"尚未选择");
  put("advice",!t?(rawFile?"选择剪辑模板后即可开始":"选择模板并上传原片后即可开始"):
    !ok?(t.reason?"模板尚不可用，请查看详情或更换模板":"模板就绪后即可制作"):
    !rawFile?"还需要上传口播原片":"制作期间可在「我的作品」查看进度");
}
function sync() {
  const t=project(chosen);
  const box=$("current");
  show(box,!!t);show($("import"),!t);
  if(t){
    const row=el("div","selected"),meta=el("div");
    meta.append(el("strong","",t.name),status(t));
    row.append(cover(t),meta,button("详情","quiet",()=>details(t.id)),button("更换","quiet",()=>{location.hash="templates";}));
    box.replaceChildren(row);
  }else box.replaceChildren();
  ready();
}
function empty(learn) {
  const card=el("div","empty");
  const art=$("import").querySelector(".art").cloneNode(true);
  card.append(art,el("h2","",learn?"建立你的第一个模板":"还没有制作记录"),el("small","",learn?"上传参考成片，保存可反复使用的剪辑风格。":"从模板和一段口播开始，制作进度与成片会保存在这里。"),
    button(learn?"上传参考视频":"前往创作台","primary slim",learn?newTemplate:()=>{location.hash="create";}));
  return card;
}
const styleModes = {presenter:"口播直讲","presenter-with-graphic":"口播配图","full-graphic":"全屏解释画面"};
const stylePalette = {"dark-high-contrast":"深底高对比","light-high-contrast":"浅底高对比",custom:"自定义配色"};
const styleHandoff = {cut:"直接切换",eased:"平滑交接"};
const styleHandoffOrigin = {"reference-observation":"参考片观察","safe-default":"安全默认","editorial-override":"新片剪辑策略"};
const styleUnknown = {
  "presenter-placement":"讲述者位置", "graphic-placement":"图文位置", "text-hierarchy":"字幕与文字层级",
  continuity:"视觉连续性", "entry-exit":"画中画进退", transition:"转场", "audio-style":"声音风格",
  "visual-palette":"色彩风格", "visual-mode":"画面组织", "visual-modes":"画面组织", "handoff":"镜头衔接"
};

function templateCapabilities(p, detailed) {
  const section=el("section","style-information");
  section.setAttribute("aria-label","模板风格资料");
  const info=p.template_summary;
  if(!info) {
    section.append(el("small","",p.status==="ready"?"这一版本未附风格资料。":"通过规则检查后才会显示模板风格。"));
    return section;
  }
  const modes=Array.isArray(info.visual_modes)?info.visual_modes.flatMap(id=>styleModes[id]?[styleModes[id]]:[]):[];
  const cadence=Number.isInteger(info.median_shot_frames) && info.median_shot_frames>=12 && info.median_shot_frames<=240 ?
    "镜头中位 "+(info.median_shot_frames/30).toFixed(1)+" 秒":"";
  const handoff=styleHandoff[info.handoff]&&styleHandoffOrigin[info.handoff_origin]?
    styleHandoff[info.handoff]+"（"+styleHandoffOrigin[info.handoff_origin]+"）":"";
  const labels=[...modes,stylePalette[info.palette],handoff,cadence].filter(Boolean);
  if(detailed) section.append(el("h3","","已提取的剪法"));
  if(labels.length) {
    const tags=el("ul","style-tags");
    for(const label of (detailed?labels:labels.slice(0,3)))tags.append(el("li","",label));
    section.append(tags);
  }
  if(Array.isArray(info.unknown)&&info.unknown.length) {
    const unverified=Array.from(new Set(info.unknown.map(id=>styleUnknown[id]||"其他风格要素")));
    section.append(el("small","style-unknown",detailed?"尚未确认："+unverified.join("、"):"仍有 "+unverified.length+" 项风格待确认"));
  }
  if(detailed) section.append(el("small","","模板只描述可复用的剪法；每条新视频仍须单独通过验收。"));
  return section;
}
function tile(p) {
  const card=el("article","portrait"),pic=el("div","cover"),meta=el("div","meta"),actions=el("div","actions");
  pic.append(cover(p),status(p));
  meta.append(el("strong","",p.name),el("small","",clock(p.duration_ms)+" · "+p.width+" × "+p.height+" · "+date(p.created)));
  actions.append(button("查看详情","quiet",()=>details(p.id)));
  if(p.status==="ready")actions.append(button("使用模板","primary slim",()=>select(p)));
  if(p.status==="ready")meta.append(templateCapabilities(p,false));
  meta.append(actions);card.append(pic,meta);return card;
}
function filmRow(p) {
  const row=el("article","item"),meta=el("div"),right=el("div","row-end");
  const t=template(p.selection);
  if(t) row.append(cover(t));
  meta.append(el("strong","",p.name),el("small","",(t?.name||(p.selection==="manual"?"导入预览":"剪辑模板"))+" · "+date(p.created)));
  right.append(status(p),button(p.review==="pending"?"开始审片":p.review?"查看审片":p.status==="completed"?"查看成片":"查看进度","quiet",()=>details(p.id)));
  row.append(meta,right);return row;
}
function draw() {
  const templates=state.filter(p=>p.kind==="learn");
  const films=state.filter(p=>p.kind==="render");
  const waiting=films.filter(p=>p.review==="pending");
  const filtered=$("pending").getAttribute("aria-pressed")==="true";
  put("pending",(filtered?"显示全部":"只看待审")+" · "+waiting.length);
  const n=films.filter(p=>active(p)||p.review==="pending").length;
  show($("count"),n>0);put("count",n);
  $("library").replaceChildren(...(templates.length?templates.map(tile):[empty(true)]));
  $("films").replaceChildren(...(filtered?(waiting.length?waiting.map(filmRow):[el("p","","暂无待审片")]):films.length?films.map(filmRow):[empty(false)]));
  $("recent").replaceChildren(...films.slice(0,3).map(filmRow));
  show(document.querySelector(".recent"),films.length>0);
  sync();
  if($("detail").open)details(openID);
}
async function refresh() {
  const seq=++loadSeq;clearTimeout(refreshTimer);
  try{
    const reply=await fetch("/api/state",{cache:"no-store"});
    if(!reply.ok)throw Error();
    const data=await reply.json();
    if(seq!==loadSeq)return;
    if(warning){warning="";warn("");}
    if(JSON.stringify(data.projects)!==JSON.stringify(state)||!$("library").children.length){
      state=data.projects;draw();
    }
  }catch{
    warning="连接工作区失败，正在重新连接…";warn(warning);
  }finally{
    if(seq===loadSeq)refreshTimer=setTimeout(refresh,state.some(active)?1800:18000);
  }
}
async function details(id) {
  const p=project(id);
  if(!p)return;
  const sig=JSON.stringify(p);
  if($("detail").open && detailState===sig)return;
  openID=id;detailState=sig;
  put("detail-title",p.name);
  const body=$("detail-body");
  const steps=el("ol","timeline");
  body.replaceChildren(el("p","",(p.kind==="learn"?"剪辑模板":"视频作品")+" · "+date(p.created)),status(p),steps);
  if(p.reason)body.append(el("p","notice",message(p.reason)));
  if(p.kind==="learn" && p.status==="ready")body.append(templateCapabilities(p,true));
  if(p.status==="ready")body.append(button("使用此模板","primary",()=>{$("detail").close();select(p);}));
  if(p.review){
    steps.remove();reviewPanel(p,body);
  }
  if(p.status==="completed" && p.bytes>0 && !p.review){
    const video=el("video");video.controls=true;video.playsInline=true;video.preload="metadata";video.src=src(p,"film");
    video.addEventListener("error",()=>body.append(el("p","notice","成片暂时无法读取，请联系管理员核验存储。")),{once:true});
    const link=el("a","primary","下载成片 · "+fileSize(p.bytes));link.href=src(p,"film?download=1");link.download="";
    body.append(video,link);
  }
  if(!$("detail").open)$("detail").showModal();
  try{
    const r=await fetch(src(p,"events"));
    if(!r.ok)throw Error();
    for(const e of await r.json()){
      const li=el("li","",statusName(e));li.append(el("time","",new Date(e.at).toLocaleTimeString("zh-CN",{hour12:false})));
      steps.append(li);
    }
  }catch{steps.append(el("li","","暂时无法读取制作记录"));}
}
$("detail").addEventListener("close",()=>{openID="";detailState="";$("detail-body").replaceChildren();});
function newTemplate() {
  if(uploading)return;
  show($("ref-error"),false);$("learn").showModal();
}
document.querySelectorAll("[data-learn]").forEach(b=>b.onclick=newTemplate);
document.querySelectorAll("[data-close]").forEach(b=>b.onclick=()=>{if(b.closest("dialog").id!=="learn"||!uploading)b.closest("dialog").close();});
$("learn").addEventListener("cancel",e=>{if(uploading)e.preventDefault();});
$("help").onclick=()=>$("guide").showModal();$("choose").onclick=()=>{location.hash="templates";};
function valid(file) {
  if(!file||!file.size||!/\.(mp4|mov|m4v)$/i.test(file.name))return message("invalid_video");
  if(file.size>512*1024*1024)return message("too_large");
  return "";
}
function selectFile(file,reference) {
  if(uploading||!file)return;
  const err=valid(file);
  if(reference){
    put("ref-error",err);show($("ref-error"),!!err);
    if(err)return;
    refFile=file;refKey="";put("ref-name",file.name);put("ref-size",fileSize(file.size)+" · 点击更换");
    $("ref-title").value=filename(file);
  }else{
    warn(err);if(err)return;
    rawFile=file;rawKey="";
    if(videoURL)URL.revokeObjectURL(videoURL);
    videoURL=URL.createObjectURL(file);
    $("player").src=videoURL;show($("player"),true);show($("poster"),false);
    show($("source"),false);show($("selected-file"),true);
    put("file-name",file.name);put("file-size",fileSize(file.size));
    $("name").value=filename(file);
  }
  ready();
}
function input(drop,input,reference){
  const zone=$(drop), picker=$(input);
  zone.onclick=()=>picker.click();
  picker.onchange=()=>{selectFile(picker.files[0],reference);picker.value="";};
  zone.ondragover=e=>{e.preventDefault();zone.classList.add("drag");};
  zone.ondragleave=()=>zone.classList.remove("drag");
  zone.ondrop=e=>{e.preventDefault();zone.classList.remove("drag");selectFile(e.dataTransfer.files[0],reference);};
}
input("source","raw",false);input("reference-drop","reference",true);
$("replace").onclick=()=>$("raw").click();
$("remove").onclick=()=>{
  rawFile=null;rawKey="";$("player").removeAttribute("src");$("player").load();URL.revokeObjectURL(videoURL);videoURL="";
  show($("source"),true);show($("selected-file"),false);show($("player"),false);show($("poster"),true);
  $("name").value="";ready();
};
$("ref-title").oninput=()=>{refKey="";ready();};
$("name").oninput=()=>{rawKey="";};
function send(kind,file,title,nonce,selection,progress) {
  return new Promise((resolve,reject)=>{
    const x=new XMLHttpRequest();x.open("POST","/api/jobs");x.responseType="json";
    x.setRequestHeader("X-Studio-Request","1");x.setRequestHeader("X-Intent",kind);x.setRequestHeader("Idempotency-Key",nonce);
    x.setRequestHeader("X-Project-Name",encodeURIComponent(title));
    if(selection)x.setRequestHeader("X-Template",selection);
    x.upload.onprogress=e=>{if(e.lengthComputable)progress(Math.round(e.loaded/e.total*100));};
    x.onload=()=>x.status===202&&x.response?.id?resolve(x.response.id):reject(Error(x.response?.error||"network"));
    x.onerror=x.ontimeout=x.onabort=()=>reject(Error("network"));
    x.send(file);
  });
}
async function launch(learn){
  if(uploading)return;
  const file=learn?refFile:rawFile,t=project(chosen);
  if(!file||!learn&&t?.status!=="ready")return;
  const title=$(learn?"ref-title":"name").value.trim()||filename(file);
  const prefix=learn?"ref":"upload",bar=$(prefix+"-progress");
  const progress=value=>{bar.value=value;put(prefix+"-copy",value<100?"正在上传 "+value+"%":"正在检查视频…");};
  uploading=true;ready();warn("");show($("ref-error"),false);
  progress(0);show($(prefix+"-status"),true);
  try{
    const id=await send(learn?"learn":"render",file,title,learn?(refKey||=key()):(rawKey||=key()),learn?"":t.selection,progress);
    if(learn){
      chosen=id;rawKey="";refKey="";refFile=null;$("ref-title").value="";
      put("ref-name","选择参考视频");put("ref-size","MP4、MOV、M4V · 512 MB 以内");
      $("learn").close();location.hash="create";
    }else{
      $("remove").onclick();location.hash="projects";
    }
    note(learn?"参考视频已上传，可继续准备口播原片":"已提交制作，请在「我的作品」查看进度");
    await refresh();
    if(!learn)details(id);
  }catch(e){
    if(learn){put("ref-error",message(e.message));show($("ref-error"),true);}
    else{warn(message(e.message));window.scrollTo(0,0);}
  }finally{
    uploading=false;show($(prefix+"-status"),false);ready();
  }
}
$("learn-form").onsubmit=e=>{e.preventDefault();launch(true);};
$("produce").onclick=()=>launch(false);
window.addEventListener("beforeunload",e=>{if(uploading){e.preventDefault();e.returnValue=true;}});
page();refresh();

$("pending").onclick=()=>{
  $("pending").setAttribute("aria-pressed",String($("pending").getAttribute("aria-pressed")!=="true"));draw();
};
$("add-preview").onclick=()=>$("preview-file").click();
$("preview-file").onchange=async e=>{
  const file=e.target.files[0];if(!file)return;
  e.target.value="";$("add-preview").disabled=true;
  try{
    const id=await send("preview",file,file.name.slice(0,60),key(),"",v=>put("preview-state","导入待审片 "+v+"%"));
    put("preview-state","已导入，仅用于人工审片。");await refresh();await details(id);
  }catch(err){put("preview-state",message(err.message));}
  finally{$("add-preview").disabled=false;}
};
async function reviewPanel(p,body){
  const box=el("section","review-panel"),video=el("video"),notice=el("p","review-message");
  const manual=p.selection==="manual";
  video.controls=true;video.playsInline=true;video.preload="metadata";video.src=src(p,"preview");
  video.onerror=()=>notice.textContent="视频读取失败，请检查文件或浏览器格式支持。";
  box.append(video,notice);body.append(box);
  const url=src(p,"review");
  const stamp=ms=>clock(ms)+"."+String(ms%1000).padStart(3,"0");
  if(manual)box.append(el("small","","独立导入的预览片没有原口播和模板绑定。退回会记录修改意见，不会自动重剪或正式发布。"));
  const list=el("div","review-notes");box.append(list);
  let data,busy=false;
  async function load(){
    const res=await fetch(url);if(!res.ok)throw Error();
    data=await res.json();list.replaceChildren();
    const points=data.points||[];
    if(points.length){
      list.append(el("small","", "声音复听 · 剩余 "+points.filter(x=>!x.clear).length+" / "+points.length+"。音量突变可能来自音乐。请原速听前后两句。"));
    }
    for(const point of points){
      const row=el("div","actions");
      const replay=button(stamp(point.ms)+"　"+point.reason,"quiet",async()=>{
        video.currentTime=Math.max(0,point.ms/1000-2.5);
        video.playbackRate=1;
        video.muted=false;
        try{await video.play();}catch{notice.textContent="请手动播放后复听。";}
      });
      row.append(replay);
      if(point.clear)row.append(el("small","","已复听"));
      else if(data.verdict==="pending"){
        row.append(button("已听清","quiet",()=>post("clear_speech",{ms:point.ms})),
          button("标记问题","quiet",()=>{
            video.pause();from.value=(point.ms/1000).toFixed(3);
            to.value="";cat.value="声音";note.focus();
          }));
      }
      list.append(row);
    }
    for(const n of data.notes){
      const label=stamp(n.ms)+(n.end_ms?" – "+stamp(n.end_ms):"")+" · "+n.category+"　"+n.note;
      list.append(button(label,"quiet",()=>{video.pause();video.currentTime=Math.max(0,n.ms/1000-(n.category==="声音"?2:0));}));
    }
  }
  try{await load();}catch{notice.textContent="批注读取失败，请重新打开。";return;}
  if(data.verdict!=="pending"){
    if(data.revision)box.append(button("查看返工进度","quiet",()=>details(data.revision)));
    if(!manual&&data.verdict==="accepted"){
      const a=el("a","primary","下载成片 · "+fileSize(p.bytes));a.href=src(p,"film?download=1");a.download="";box.append(a);
    }
    return;
  }
  const fields=el("div","review-fields");
  function number(title){
    const l=el("label","",title),i=el("input");i.type="number";i.min="0";i.step="0.001";
    l.append(i);fields.append(l);return i;
  }
  const from=number("起点（秒）"),to=number("终点（可选）");
  from.value="0";
  for(const [input,text] of [[from,"标记起点"],[to,"标记终点"]]){
    fields.append(button(text,"quiet",()=>{video.pause();input.value=video.currentTime.toFixed(3);if(input===from)to.value="";}));
  }
  const cat=el("select"),note=el("textarea");
  cat.setAttribute("aria-label","问题分类");
  for(const k of ["画面","字幕","节奏","声音","母版","其他"])cat.append(el("option","",k));
  note.maxLength=500;note.placeholder="描述你看到或听到的问题";note.onfocus=()=>video.pause();
  async function post(action,extra){
    if(busy)return;
    busy=true;notice.textContent="";
    try{
      const res=await fetch(url,{method:"POST",headers:{"X-Studio-Request":"1","Content-Type":"application/json"},
        body:JSON.stringify({action,digest:data.digest,count:data.notes.length,...extra})});
      if(!res.ok)throw Error();
      if(action==="clear_speech"){await load();notice.textContent="已保存本版复听结果。";}
      else if(action==="note"){await load();note.value="";notice.textContent="已保存批注，点击批注可回到对应画面。";}
      else {video.pause();await refresh();}
    }catch{notice.textContent="提交失败，请检查时间、重复批注或重新打开最新版本。";}
    finally{busy=false;}
  }
  box.append(fields,cat,note,button("保存批注","quiet",()=>{
    if(!note.value.trim()||!from.value||+from.value<0||(to.value&&+to.value<=+from.value)){
      notice.textContent="请填写批注，终点须晚于起点。";return;
    }
    post("note",{ms:Math.round(+from.value*1000),end_ms:Math.round(+to.value*1000),category:cat.value,note:note.value});
  }));
  function check(text){
    const l=el("label"),i=el("input");i.type="checkbox";l.append(i,document.createTextNode(text));box.append(l);return i;
  }
  box.append(el("small","","整片看完后，回听图表切回人物和口播拼接处的前后两句话。先不看字幕，注意半个字、重复起句和被切断的气口。发现问题请标记时间并选择「声音」。"));
  const speech=check("我已原速听完全片，确认没有断字、重复起句或突兀的拼接");
  const template=check("我已对照母版，确认风格和构图通过"),viewer=check("我已完整观看，确认音画和叙事连贯");
  const actions=el("div","actions");
  actions.append(button(manual?"退回并记录":"打回重做","quiet",()=>{
    if(note.value.trim()||!data.notes.length){notice.textContent="请先保存具体的修改意见。";return;}
    if(confirm(manual?"确认退回并保留批注？":"按批注新建返工任务，保留原版本？"))post("return",{});
  }),button("确认通过","primary",()=>{
    if(data.notes.some(n=>n.category==="声音")){notice.textContent="本版有声音问题，请退回并在新版复听。";return;}
    if(data.points.some(x=>!x.clear)){notice.textContent="还有声音疑点未复听。";return;}
    if(note.value.trim()||!template.checked||!viewer.checked||!speech.checked){notice.textContent="请先保存批注并完成口播、母版和整片审核。";return;}
    if(confirm("确认本版本已通过人工审核？"))post("accept",{template:true,viewer:true,speech:true});
  }));
  box.append(actions);
}
