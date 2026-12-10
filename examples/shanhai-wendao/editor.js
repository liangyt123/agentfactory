import {
  WORLD_CONFIG_KEY, WORLD_CONFIG_SCHEMA, TILE_TYPES,
  validateWorldConfig, paintTile, updateCollision, moveObject, getObjectPosition, cloneWorldConfig, summarizeConfig
} from "./editor-model.mjs";

const world=window.ShGameWorld;
if(!world)throw new Error("world.js must load before editor.js");
const DRAFT_KEY=WORLD_CONFIG_KEY+"-draft";
const $=id=>document.getElementById(id);
const clone=value=>JSON.parse(JSON.stringify(value));
const palette=new Map(TILE_TYPES.map(tile=>[tile.id,tile]));
let config=world.exportConfig(),mode="map",selectedTile="G",selectedPolicy="rock-west-1",zoom=1,dirty=false,painting=false;
const canvas=$("worldCanvas"),ctx=canvas.getContext("2d");
const colors={G:"#496b4d",P:"#897d62",W:"#376f79",T:"#253d32"};
const tileLabels={G:"草地",P:"石径",W:"水域",T:"边界 / 密林"};
const policyLabel=id=>{
  const labels={shrine:"山神祠",chest:"旧木匣",spring:"灵泉",npc:"玄清道人","herb-1":"灵息草 · 一","herb-2":"灵息草 · 二","herb-3":"灵息草 · 三","mist-fox":"雾尾灵狐","stone-wolf":"山魈"};
  if(id.startsWith("rock-"))return "苔石 · "+id;
  if(id.startsWith("tree-trunk-"))return "古松 · "+id.slice("tree-trunk-".length);
  return labels[id]||id;
};
const safeDraft=c=>c&&c.schema_version===WORLD_CONFIG_SCHEMA&&Number.isInteger(c.width)&&c.width>=320&&c.width<=4096&&Number.isInteger(c.height)&&c.height>=240&&c.height<=4096&&Number.isInteger(c.tileSize)&&c.tileSize>=8&&c.tileSize<=128&&Array.isArray(c.map)&&c.map.every(row=>typeof row==="string")&&Array.isArray(c.rocks)&&c.rocks.every(o=>o&&Number.isFinite(o.x)&&Number.isFinite(o.y))&&Array.isArray(c.trees)&&c.trees.every(o=>Array.isArray(o)&&o.length>=3)&&c.locations&&c.locations.spawn&&c.locations.shrine&&c.locations.npc&&c.locations.chest&&c.locations.spring&&Array.isArray(c.locations.herbs)&&Array.isArray(c.locations.enemies)&&Array.isArray(c.collisionPolicies)&&c.collisionPolicies.every(p=>p&&p.id&&p.position&&p.anchorPoint&&p.offset&&Number.isFinite(p.position.x)&&Number.isFinite(p.position.y)&&Number.isFinite(p.anchorPoint.x)&&Number.isFinite(p.anchorPoint.y)&&Number.isFinite(p.offset.x)&&Number.isFinite(p.offset.y));

function restoreDraft(){
  try{
    const raw=localStorage.getItem(DRAFT_KEY);
    if(!raw)return;
    const parsed=JSON.parse(raw);
    if(safeDraft(parsed)){config=parsed;dirty=true;$("saveState").textContent="已恢复未应用草稿";}
  }catch(_){$("saveState").textContent="草稿读取失败，使用已应用配置";}
}
function markDirty(){
  dirty=true;$("saveState").textContent="有未应用修改";
  try{localStorage.setItem(DRAFT_KEY,JSON.stringify(config));}catch(_){$("saveState").textContent="草稿无法写入本地存储";}
}
function validate(show=true){
  const errors=validateWorldConfig(config);
  $("validationCount").textContent=errors.length?errors.length+" 项问题":"通过 · 可应用";
  $("validationMessages").className="validation-messages "+(errors.length?"fail":"pass");
  $("validationMessages").textContent=errors.length?errors.map((e,i)=>(i+1)+". "+e).join("\n"):"地图边界、出生点、任务目标可达性和逐对象碰撞配置均通过结构检查。";
  if(show&&errors.length)$("saveState").textContent="校验未通过";
  return errors;
}
function setMode(next){
  mode=next;
  $("mapMode").classList.toggle("active",mode==="map");
  $("collisionMode").classList.toggle("active",mode==="collision");
  $("tileTools").classList.toggle("hidden",mode!=="map");
  $("collisionTools").classList.toggle("hidden",mode!=="collision");
  $("mapInspector").classList.toggle("hidden",mode!=="map");
  $("collisionInspector").classList.toggle("hidden",mode!=="collision");
  $("canvasHint").textContent=mode==="map"?"地图模式：选择地形后点击或拖动绘制":"碰撞模式：选择对象查看形状、锚点与偏移";
  render();
}
function renderPalette(){
  const root=$("tilePalette");root.replaceChildren();
  for(const tile of TILE_TYPES){
    const b=document.createElement("button");b.type="button";b.className="tile-button"+(selectedTile===tile.id?" active":"");
    const swatch=document.createElement("i");swatch.className="tile-swatch";swatch.style.background=tile.color;
    const label=document.createElement("span");label.textContent=tile.id+" · "+tile.name;
    b.append(swatch,label);b.addEventListener("click",()=>{selectedTile=tile.id;renderPalette();$("selectedTileInfo").textContent=tile.name+" · "+(tile.walkable?"可通行":"阻挡玩家移动");});
    root.append(b);
  }
  const tile=palette.get(selectedTile);$("selectedTileInfo").textContent=tile.name+" · "+(tile.walkable?"可通行":"阻挡玩家移动");
}
function renderObjectList(){
  const root=$("objectList");root.replaceChildren();
  for(const p of config.collisionPolicies){
    const b=document.createElement("button");b.type="button";b.className="object-button"+(p.id===selectedPolicy?" active":"");
    const label=document.createElement("span");label.textContent=policyLabel(p.id);
    const shape=document.createElement("small");shape.textContent=p.shape==="none"?"无碰撞":p.shape==="circle"?"圆形":"矩形";
    b.append(label,shape);b.addEventListener("click",()=>selectPolicy(p.id));root.append(b);
  }
}
function drawMap(){
  if(canvas.width!==config.width)canvas.width=config.width;
  if(canvas.height!==config.height)canvas.height=config.height;
  ctx.clearRect(0,0,canvas.width,canvas.height);
  config.map.forEach((row,y)=>Array.from(row).forEach((tile,x)=>{
    ctx.fillStyle=colors[tile]||"#8a3d3d";ctx.fillRect(x*config.tileSize,y*config.tileSize,config.tileSize,config.tileSize);
    if(tile==="G"){
      ctx.fillStyle="#d0d7a011";ctx.fillRect(x*config.tileSize+8,y*config.tileSize+8,2,2);
      ctx.fillRect(x*config.tileSize+config.tileSize-13,y*config.tileSize+config.tileSize-12,2,2);
    }else if(tile==="W"){
      ctx.strokeStyle="#c2e4d333";ctx.beginPath();ctx.moveTo(x*config.tileSize+8,y*config.tileSize+config.tileSize/2);ctx.quadraticCurveTo(x*config.tileSize+config.tileSize/2,y*config.tileSize+config.tileSize/2-5,x*config.tileSize+config.tileSize-8,y*config.tileSize+config.tileSize/2);ctx.stroke();
    }
    ctx.strokeStyle="#e5ddbd20";ctx.lineWidth=1;ctx.strokeRect(x*config.tileSize+.5,y*config.tileSize+.5,config.tileSize-1,config.tileSize-1);
  }));
  drawObjects();
  if(mode==="collision")drawCollisionOverlay();
  const s=summarizeConfig(config);
  $("stageMeta").textContent=s.mapWidth+" × "+s.mapHeight+" · "+s.columns+" × "+s.rows+" 格 · 每格 "+s.tileSize+" px";
  canvas.style.width=(config.width*zoom)+"px";
}
function drawObjects(){
  const dot=(x,y,color,label,r=6)=>{
    ctx.fillStyle=color;ctx.beginPath();ctx.arc(x,y,r,0,Math.PI*2);ctx.fill();
    ctx.strokeStyle="#081411";ctx.lineWidth=2;ctx.stroke();
    ctx.fillStyle="#fff1c9";ctx.font="11px sans-serif";ctx.textAlign="left";ctx.fillText(label,x+r+3,y-3);
  };
  for(const rock of config.rocks)dot(rock.x,rock.y,"#9b9b86","岩",5);
  for(const [x,y] of config.trees)dot(x,y-10,"#70a16c","松",6);
  dot(config.locations.shrine.x,config.locations.shrine.y,"#c7b47e","祠",8);
  dot(config.locations.chest.x,config.locations.chest.y,"#c28d4d","匣",6);
  dot(config.locations.spring.x,config.locations.spring.y,"#73c1c0","泉",7);
  dot(config.locations.npc.x,config.locations.npc.y,"#e0c58b","NPC",7);
  for(const p of config.locations.herbs)dot(p.x,p.y,"#a8d18a","草",4);
  for(const p of config.locations.enemies)dot(p.x,p.y,"#d48a83","妖",7);
  dot(config.locations.spawn.x,config.locations.spawn.y,"#e9e3d4","出生",6);
}
function drawCollisionOverlay(){
  for(const p of config.collisionPolicies){
    const x=p.position.x+p.offset.x,y=p.position.y+p.offset.y,selected=p.id===selectedPolicy;
    ctx.save();ctx.lineWidth=selected?3:1.5;ctx.strokeStyle=selected?"#ffe29a":"#f0a96e";ctx.fillStyle=selected?"#f4d17c33":"#f0a96e20";
    if(p.shape==="circle"){ctx.beginPath();ctx.arc(x,y,p.radius,0,Math.PI*2);ctx.fill();ctx.stroke();}
    else if(p.shape==="rect"){ctx.fillRect(x,y,p.width,p.height);ctx.strokeRect(x,y,p.width,p.height);}
    else{ctx.setLineDash([4,4]);ctx.beginPath();ctx.arc(x,y,9,0,Math.PI*2);ctx.stroke();ctx.setLineDash([]);}
    ctx.beginPath();ctx.moveTo(x-6,y);ctx.lineTo(x+6,y);ctx.moveTo(x,y-6);ctx.lineTo(x,y+6);ctx.stroke();
    if(selected){ctx.fillStyle="#ffe6a9";ctx.font="12px sans-serif";ctx.textAlign="left";ctx.fillText(policyLabel(p.id),x+9,y-10);}
    ctx.restore();
  }
}
function renderAssetPreview(id){
 const assets={
  npc:{name:"玄清道人",src:"./assets/sprites/npc-xuanqing-8way.svg",meta:"八方向 · 待机 / 行走 · 独立锚点与阴影"},
  "mist-fox":{name:"雾尾灵狐",src:"./assets/sprites/monster-mist-fox-8way.svg",meta:"八方向 · 待机 / 追击 · 独立锚点与阴影"},
  "stone-wolf":{name:"山魈",src:"./assets/sprites/monster-stone-wolf-8way.svg",meta:"八方向 · 待机 / 追击 · 独立锚点与阴影"},
  "shrine":{name:"山神祠",src:"./assets/objects/mountain-shrine.svg",meta:"独立场景物件 · 200×160 · 底部中心锚点"},
  "chest":{name:"旧木匣",src:"./assets/objects/old-wood-chest.svg",meta:"独立场景物件 · 96×80 · 开启状态另有专用素材"},
  "spring":{name:"灵泉",src:"./assets/objects/spirit-spring.svg",meta:"独立场景物件 · 160×112 · 中心水面锚点"}
 };
 let asset=assets[id];
 if(!asset&&id.startsWith("rock-"))asset={name:"苔石",src:"./assets/objects/moss-rock.svg",meta:"共享原创岩石素材 · 每块岩石保留独立碰撞半径"};
 if(!asset&&id.startsWith("tree-trunk-"))asset={name:"古松",src:"./assets/objects/ancient-pine.svg",meta:"共享原创树木素材 · 树干底部锚点 · 树冠不参与阻挡"};
 if(!asset&&id.startsWith("herb-"))asset={name:"灵息草",src:"./assets/objects/spirit-herb.svg",meta:"独立采集物素材 · 72×88 · 无阻挡，拾取范围独立"};
 const img=$("assetPreviewImage"),meta=$("assetPreviewMeta");
 if(!asset){img.hidden=true;img.removeAttribute("src");meta.textContent="该对象当前使用场景绘制素材；独立素材仍在制作中。";return;}
 img.hidden=false;img.src=asset.src;img.alt=asset.name+" 素材预览";meta.textContent=asset.name+" · 原创素材 · "+asset.meta;
}
function renderInspector(){
  const p=config.collisionPolicies.find(x=>x.id===selectedPolicy);
  if(!p){$("collisionForm").classList.add("hidden");$("selectedObjectTitle").textContent="选择一个场景对象";renderAssetPreview(null);return;}
  $("selectedObjectTitle").textContent=policyLabel(p.id);
  renderAssetPreview(p.id);
  $("selectedObjectBody").textContent="对象 ID："+p.id+"。碰撞数据独立于视觉素材；形状与偏移只影响运行时阻挡。";
  $("collisionForm").classList.remove("hidden");
  $("collisionShape").value=p.shape;$("collisionAnchor").value=p.anchor;
  $("anchorPointX").value=p.anchorPoint.x;$("anchorPointY").value=p.anchorPoint.y;$("offsetX").value=p.offset.x;$("offsetY").value=p.offset.y;
  $("collisionRadius").value=p.radius??12;$("collisionWidth").value=p.width??24;$("collisionHeight").value=p.height??24;
  $("collisionReason").value=p.reason||"";$("referenceStatusLabel").textContent=p.referenceStatus==="verified_by_frames"?"视频帧已验证":p.referenceStatus==="verified_by_runtime"?"运行时已验证":"未验证";
  const objectPosition=getObjectPosition(config,p.id);$("objectX").value=objectPosition?.x??p.position.x;$("objectY").value=objectPosition?.y??p.position.y;
  const shape=p.shape;
  $("circleFields").classList.toggle("hidden",shape!=="circle");
  $("rectFields").classList.toggle("hidden",shape!=="rect");
  $("noneFields").classList.toggle("hidden",shape!=="none");
}
function render(){
  renderPalette();renderObjectList();renderInspector();drawMap();validate(false);
}
function selectPolicy(id){selectedPolicy=id;renderObjectList();renderInspector();drawMap();}
function saveDraft(){
  const errors=validate();
  if(errors.length){alert("配置未应用。请先修复地图和碰撞错误。");return false;}
  try{
    localStorage.setItem(WORLD_CONFIG_KEY,JSON.stringify(config));
    localStorage.removeItem(DRAFT_KEY);dirty=false;$("saveState").textContent="已保存并应用到本地游戏";
    return true;
  }catch(error){alert("无法保存到浏览器本地存储："+error.message);return false;}
}
function downloadJSON(){
  const blob=new Blob([JSON.stringify(config,null,2)],{type:"application/json"});
  const url=URL.createObjectURL(blob),a=document.createElement("a");
  a.href=url;a.download="qinglan-valley-world.json";a.click();URL.revokeObjectURL(url);
}
function resizeMap(){
  const width=Number($("worldWidth").value),height=Number($("worldHeight").value),tileSize=Number($("tileSize").value);
  if(!Number.isInteger(width)||!Number.isInteger(height)||!Number.isInteger(tileSize)||tileSize<8||width<320||height<240||width%tileSize||height%tileSize){
    alert("宽高必须是图块尺寸的整数倍；宽度至少 320，高度至少 240。");return;
  }
  const old=clone(config),cols=width/tileSize,rows=height/tileSize;
  const map=Array.from({length:rows},(_,y)=>Array.from({length:cols},(_,x)=>{
    if(y===0||y===rows-1||x===0||x===cols-1)return "T";
    const oldY=Math.floor(y*tileSize/old.tileSize),oldX=Math.floor(x*tileSize/old.tileSize);
    const tile=old.map[oldY]?.[oldX];return tile&&tile!=="T"?tile:"G";
  }).join(""));
  config.width=width;config.height=height;config.tileSize=tileSize;config.map=map;
  markDirty();render();
}
function applyObjectPosition(){
  const x=Number($("objectX").value),y=Number($("objectY").value);
  try{
    moveObject(config,selectedPolicy,x,y);
    markDirty();renderObjectList();renderInspector();drawMap();validate();
  }catch(error){alert("对象位置未应用："+error.message);}
}
function applyCollision(event){
  event.preventDefault();
  const shape=$("collisionShape").value;
  const patch={shape,anchor:$("collisionAnchor").value.trim(),anchorPoint:{x:Number($("anchorPointX").value),y:Number($("anchorPointY").value)},offset:{x:Number($("offsetX").value),y:Number($("offsetY").value)}};
  if(shape==="circle")patch.radius=Number($("collisionRadius").value);
  if(shape==="rect"){patch.width=Number($("collisionWidth").value);patch.height=Number($("collisionHeight").value);}
  if(shape==="none")patch.reason=$("collisionReason").value.trim();
  try{
    updateCollision(config,selectedPolicy,patch);
    markDirty();renderInspector();drawMap();validate();
  }catch(error){alert("碰撞配置未应用："+error.message);}
}
function loadImported(text){
  const parsed=JSON.parse(text);
  if(!safeDraft(parsed))throw new Error("文件不是青岚谷 world/v3 配置");
  config=parsed;dirty=true;markDirty();$("worldWidth").value=config.width;$("worldHeight").value=config.height;$("tileSize").value=config.tileSize;render();
}
function setCanvasZoom(next){zoom=Math.max(.5,Math.min(2,next));$("zoomValue").textContent=Math.round(zoom*100)+"%";drawMap();}
function canvasPoint(event){
  const rect=canvas.getBoundingClientRect();
  return {x:(event.clientX-rect.left)*canvas.width/rect.width,y:(event.clientY-rect.top)*canvas.height/rect.height};
}
function paintAt(event){
  const p=canvasPoint(event),col=Math.floor(p.x/config.tileSize),row=Math.floor(p.y/config.tileSize);
  try{
    if(config.map[row]?.[col]===selectedTile)return;
    paintTile(config,row,col,selectedTile);markDirty();drawMap();
  }catch(error){$("canvasHint").textContent=error.message;}
}
function selectAtPoint(point){
  let nearest=null,best=Infinity;
  for(const p of config.collisionPolicies){
    const x=p.position.x+p.offset.x,y=p.position.y+p.offset.y;
    const distance=Math.hypot(point.x-x,point.y-y);
    const hit=p.shape==="circle"?distance<=Math.max(p.radius,14):p.shape==="rect"?point.x>=x-8&&point.x<=x+p.width+8&&point.y>=y-8&&point.y<=y+p.height+8:distance<=18;
    if(hit&&distance<best){nearest=p;best=distance;}
  }
  if(nearest)selectPolicy(nearest.id);
}
$("mapMode").addEventListener("click",()=>setMode("map"));
$("collisionMode").addEventListener("click",()=>setMode("collision"));
$("applyDimensions").addEventListener("click",resizeMap);
$("applyObjectPosition").addEventListener("click",applyObjectPosition);
$("collisionForm").addEventListener("submit",applyCollision);
$("collisionShape").addEventListener("change",()=>{
  const shape=$("collisionShape").value;
  $("circleFields").classList.toggle("hidden",shape!=="circle");
  $("rectFields").classList.toggle("hidden",shape!=="rect");
  $("noneFields").classList.toggle("hidden",shape!=="none");
});
$("saveEditor").addEventListener("click",saveDraft);
$("exportEditor").addEventListener("click",downloadJSON);
$("importEditor").addEventListener("click",()=>$("configFile").click());
$("configFile").addEventListener("change",async event=>{
  const file=event.target.files?.[0];if(!file)return;
  try{loadImported(await file.text());}catch(error){alert("导入失败："+error.message);}finally{event.target.value="";}
});
$("resetEditor").addEventListener("click",()=>{
  if(!confirm("恢复青岚谷默认地图与碰撞参数？已应用的本地配置也会被清除。"))return;
  config=world.defaultConfig();localStorage.removeItem(WORLD_CONFIG_KEY);localStorage.removeItem(DRAFT_KEY);dirty=false;$("saveState").textContent="已恢复默认";$("worldWidth").value=config.width;$("worldHeight").value=config.height;$("tileSize").value=config.tileSize;render();
});
$("zoomIn").addEventListener("click",()=>setCanvasZoom(zoom+.1));
$("zoomOut").addEventListener("click",()=>setCanvasZoom(zoom-.1));
$("worldCanvas").addEventListener("pointerdown",event=>{
  if(mode==="map"){painting=true;canvas.setPointerCapture(event.pointerId);paintAt(event);}
  else selectAtPoint(canvasPoint(event));
});
$("worldCanvas").addEventListener("pointermove",event=>{
  const p=canvasPoint(event);$("cursorPosition").textContent="X "+Math.round(p.x)+" · Y "+Math.round(p.y);
  if(mode==="map"&&painting)paintAt(event);
});
$("worldCanvas").addEventListener("pointerup",()=>{if(painting){painting=false;validate();}});
$("worldCanvas").addEventListener("pointercancel",()=>{painting=false;validate();});
$("worldCanvas").addEventListener("contextmenu",event=>event.preventDefault());
$("runGame")?.addEventListener("click",event=>{if(dirty&&!saveDraft()){event.preventDefault();return;}});
$("worldWidth").value=config.width;$("worldHeight").value=config.height;$("tileSize").value=config.tileSize;
restoreDraft();
$("worldWidth").value=config.width;$("worldHeight").value=config.height;$("tileSize").value=config.tileSize;
render();
if(dirty)validate();
