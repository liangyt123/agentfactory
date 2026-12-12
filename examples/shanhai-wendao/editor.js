import { loadSceneAssets } from "./scene-assets.mjs";
import { EDITOR_FLOW_TRANSITIONS, EDITOR_INTERACTION_TRANSITIONS, transitionState } from "./runtime-state.mjs";
const sceneAssets = await loadSceneAssets();

import {
  WORLD_CONFIG_KEY, WORLD_CONFIG_SCHEMA, TILE_TYPES,
  validateWorldConfig, paintTile, updateCollision, moveObject, getObjectPosition, cloneWorldConfig, resizeWorld, summarizeConfig
} from "./editor-model.mjs";

const world=window.ShGameWorld;
if(!world)throw new Error("World configuration failed to initialize");
const DRAFT_KEY=WORLD_CONFIG_KEY+"-draft";
const $=id=>document.getElementById(id);
const clone=value=>JSON.parse(JSON.stringify(value));
const palette=new Map(TILE_TYPES.map(tile=>[tile.id,tile]));
let config=world.exportConfig(),mode="map",interactionState="idle",selectedTile="G",selectedPolicy="rock-west-1",zoom=1,dirty=false;
const canvas=$("worldCanvas"),ctx=canvas.getContext("2d");
const residentPortraits=new Image();residentPortraits.src="./assets/valley-residents.png";
const residentFigures=new Image();residentFigures.src="./assets/valley-residents-full.png";
const colors={G:"#496b4d",P:"#897d62",W:"#376f79",T:"#253d32"};
const tileLabels={G:"草地",P:"石径",W:"水域",T:"边界 / 密林"};
const policyLabel=id=>{
  const labels={shrine:"山神祠",chest:"旧木匣",spring:"灵泉",npc:"玄清道人","resident-liuqing":"柳青 · 灵草医师","resident-shenlie":"沈猎户 · 巡山猎户","resident-guxingzhou":"顾行舟 · 传信弟子","herb-1":"灵息草 · 一","herb-2":"灵息草 · 二","herb-3":"灵息草 · 三","mist-fox":"雾尾灵狐","stone-wolf":"山魈","qingluan-warden":"镇脉妖王"};
  if(id.startsWith("rock-"))return "苔石 · "+id;
  if(id.startsWith("tree-trunk-"))return ["青岚古松","秋金银杏","雾岭雪杉"][Number(id.slice("tree-trunk-".length))%3]+" · "+id;
  return labels[id]||id;
};
const safeDraft=c=>c&&c.schema_version===WORLD_CONFIG_SCHEMA&&Number.isInteger(c.width)&&c.width>=320&&c.width<=4096&&Number.isInteger(c.height)&&c.height>=240&&c.height<=4096&&Number.isInteger(c.tileSize)&&c.tileSize>=8&&c.tileSize<=128&&Array.isArray(c.map)&&c.map.every(row=>typeof row==="string")&&Array.isArray(c.rocks)&&c.rocks.every(o=>o&&Number.isFinite(o.x)&&Number.isFinite(o.y))&&Array.isArray(c.trees)&&c.trees.every(o=>Array.isArray(o)&&o.length>=3)&&c.locations&&c.locations.spawn&&c.locations.shrine&&c.locations.npc&&c.locations.chest&&c.locations.spring&&Array.isArray(c.locations.herbs)&&Array.isArray(c.locations.enemies)&&Array.isArray(c.locations.residents)&&Array.isArray(c.collisionPolicies)&&c.collisionPolicies.every(p=>p&&p.id&&p.position&&p.anchorPoint&&p.offset&&Number.isFinite(p.position.x)&&Number.isFinite(p.position.y)&&Number.isFinite(p.anchorPoint.x)&&Number.isFinite(p.anchorPoint.y)&&Number.isFinite(p.offset.x)&&Number.isFinite(p.offset.y)&&world.validDisplayAnchor(p.display_anchor)&&world.validShadow(p.shadow));

function transitionInteraction(event){
  const result=transitionState(interactionState,event,EDITOR_INTERACTION_TRANSITIONS);
  if(result.accepted)interactionState=result.state;
  return result.accepted;
}
function restoreDraft(){
  try{
    const raw=localStorage.getItem(DRAFT_KEY);
    if(!raw)return;
    const parsed=JSON.parse(raw);
    if(parsed.locations){
      const defaults=world.defaultConfig();if(!Array.isArray(parsed.locations.residents))parsed.locations.residents=[];
      for(const authored of defaults.locations.residents)if(!parsed.locations.residents.some(person=>person.id===authored.id))parsed.locations.residents.push({...authored});
      for(const person of parsed.locations.residents)if(!parsed.collisionPolicies.some(item=>item.id===person.id)){const authored=defaults.collisionPolicies.find(item=>item.id===person.id);if(authored)parsed.collisionPolicies.push({...authored,position:{x:person.x,y:person.y}});}
    }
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
  if(next===mode)return true;
  if(interactionState==="painting"||interactionState==="selecting")transitionInteraction("CANCEL");
  const event=next==="collision"?"OPEN_COLLISION":next==="map"?"OPEN_MAP":null;
  const transition=event?transitionState(mode,event,EDITOR_FLOW_TRANSITIONS):{accepted:false};
  if(!transition.accepted)return false;
  mode=transition.state;
  $("runGame").href=mode==="collision"?"./index.html?collision=1":"./index.html";
  $("mapMode").classList.toggle("active",mode==="map");
  $("collisionMode").classList.toggle("active",mode==="collision");
  $("tileTools").classList.toggle("hidden",mode!=="map");
  $("collisionTools").classList.toggle("hidden",mode!=="collision");
  $("mapInspector").classList.toggle("hidden",mode!=="map");
  $("collisionInspector").classList.toggle("hidden",mode!=="collision");
  $("canvasHint").textContent=mode==="map"?"地图模式：选择地形后点击或拖动绘制":"碰撞模式：选择对象查看形状、锚点与偏移";
  render();
  return true;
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
    const shape=document.createElement("small");shape.textContent=p.shape==="none"?"无碰撞":p.shape==="circle"?"圆形":p.shape==="mask"?"图片轮廓":"矩形";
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
  const items = config.collisionPolicies.flatMap(policy => {
    const asset = assetFor(policy.id);
    if (!asset) return [];
    const rock = config.rocks.find(item => item.id === policy.id);
    const tree = config.trees[Number(policy.id.slice("tree-trunk-".length))];
    const scale = rock ? rock.r*2.45/112 : (policy.id.startsWith("tree-trunk-") ? tree?.[2] ?? 1 : 1);
    const {x,y} = policy.position;
    return [{depth:sceneAssets.depthY(asset,y,scale,policy), asset, x, y, scale, policy}];
  });
  items.sort((a,b)=>a.depth-b.depth);
  for (const {asset,x,y,scale,policy} of items){
    const resident=config.locations.residents.find(person=>person.id===policy.id);
    if(resident){const figure=residentFigures;if(figure.complete&&figure.naturalWidth)ctx.drawImage(figure,resident.portrait*figure.naturalWidth/3,0,figure.naturalWidth/3,figure.naturalHeight,x-32,y-102,64,105);}
    else sceneAssets.draw(ctx,asset,x,y,scale,"default",policy);
  }
  dot(config.locations.spawn.x,config.locations.spawn.y,"#e9e3d4","出生",6);
}
function drawCollisionOverlay(){
  for(const p of config.collisionPolicies){
    const {x,y}=world.collisionOrigin(p),selected=p.id===selectedPolicy;
    ctx.save();ctx.lineWidth=selected?3:1.5;ctx.strokeStyle=selected?"#ffe29a":"#f0a96e";ctx.fillStyle=selected?"#f4d17c33":"#f0a96e20";
    if(p.shape==="circle"){ctx.beginPath();ctx.arc(x,y,p.radius,0,Math.PI*2);ctx.fill();ctx.stroke();}
    else if(p.shape==="rect"){ctx.fillRect(x,y,p.width,p.height);ctx.strokeRect(x,y,p.width,p.height);}
    else if(p.shape==="mask")for(const contour of world.maskContours(p.id,p)){ctx.beginPath();contour.points.forEach((point,index)=>index?ctx.lineTo(point.x,point.y):ctx.moveTo(point.x,point.y));ctx.closePath();ctx.fill();ctx.stroke();}
    else{ctx.setLineDash([4,4]);ctx.beginPath();ctx.arc(x,y,9,0,Math.PI*2);ctx.stroke();ctx.setLineDash([]);}
    ctx.beginPath();ctx.moveTo(x-6,y);ctx.lineTo(x+6,y);ctx.moveTo(x,y-6);ctx.lineTo(x,y+6);ctx.stroke();
    if(selected){ctx.fillStyle="#ffe6a9";ctx.font="12px sans-serif";ctx.textAlign="left";ctx.fillText(policyLabel(p.id),x+9,y-10);}
    ctx.restore();
  }
}
function assetFor(id){
 if(id.startsWith("tree-trunk-"))return ["ancient-pine","golden-ginkgo","blue-cedar"][Number(id.slice("tree-trunk-".length))%3];
 if(config.rocks.some(item=>item.id===id))return "moss-rock";
 if(config.locations.herbs.some(item=>item.id===id))return "spirit-herb";
 if(config.locations.residents.some(item=>item.id===id))return "npc";
 const enemy = config.locations.enemies.find(item=>item.id===id);
 if(enemy)return enemy.id==="mist-fox"?"mist-fox":"stone-wolf";
 return ({shrine:"mountain-shrine",chest:"old-wood-chest",spring:"spirit-spring",npc:"npc"})[id];
}
function renderAssetPreview(id){
 const assetId=assetFor(id);
 const sprites={
  npc:{name:"玄清道人",src:"./assets/sprites/npc-xuanqing-8way.svg",meta:"八方向 · 待机 / 行走 · 独立锚点与阴影"},
  "mist-fox":{name:"雾尾灵狐",src:"./assets/sprites/monster-mist-fox-8way.svg",meta:"八方向 · 待机 / 追击 · 独立锚点与阴影"},
  "stone-wolf":{name:"山魈",src:"./assets/sprites/monster-stone-wolf-8way.svg",meta:"八方向 · 待机 / 追击 · 独立锚点与阴影"}
 };
 const item=assetId&&sceneAssets.objects.get(assetId);
 let asset=item&&!item.sheet?{name:({"ancient-pine":"青岚古松","golden-ginkgo":"秋金银杏","blue-cedar":"雾岭雪杉","moss-rock":"苔石","mountain-shrine":"山神祠","spirit-spring":"灵泉","old-wood-chest":"旧木匣","spirit-herb":"灵息草"})[assetId],src:"./assets/"+item.image,meta:"水墨淡彩素材 · "+item.scale.x+"×"+item.scale.y+" · 锚点 "+item.anchor.x+","+item.anchor.y}:sprites[assetId];
 if(id==="qingluan-warden"&&asset)asset={...asset,name:"镇脉妖王",meta:"首领形态 · 三段式攻击预警 · 二阶段狂暴"};
 const img=$("assetPreviewImage"),meta=$("assetPreviewMeta");
 if(!asset){img.hidden=true;img.removeAttribute("src");meta.textContent="该对象没有关联的素材定义。";return;}
 img.hidden=false;img.src=asset.src;img.alt=asset.name+" 素材预览";meta.textContent=asset.name+" · "+asset.meta;
}
const anchorInputs = ["displayAnchorX","displayAnchorY"];
const shadowInputs = ["shadowX","shadowY","shadowScaleX","shadowScaleY","shadowOpacity","shadowBlur"];
const appearanceInputs = [...anchorInputs,...shadowInputs];
function invalidAppearanceInput(ids=appearanceInputs){
  return ids.map($).find(input=>!input.validity.valid ||
    ((input.id==="shadowScaleX"||input.id==="shadowScaleY")&&input.valueAsNumber===0));
}
function checkAppearance(focus=false){
  const inUse=!$("appearanceFields").classList.contains("hidden");
  const invalid=inUse&&invalidAppearanceInput();
  const feedback=$("appearanceError");
  feedback.hidden=!invalid;
  feedback.textContent=invalid?"请修正外观数值。阴影宽高比例必须大于 0。":"";
  if(invalid&&focus){
    $("saveState").textContent="外观数值无效，未应用";
    invalid.focus();
  }
  return !invalid;
}
function renderInspector(){
  const p=config.collisionPolicies.find(policy=>policy.id===selectedPolicy);
  $("collisionForm").classList.toggle("hidden",!p);
  const asset=p&&assetFor(p.id);
  $("appearanceFields").classList.toggle("hidden",!asset);
  $("appearanceError").hidden=true;
  renderAssetPreview(p?.id ?? "");
  $("selectedObjectTitle").textContent=p?policyLabel(p.id):"选择一个场景对象";
  if(!p)return;
  $("selectedObjectBody").textContent="碰撞、显示锚点和阴影可独立调整。";
  const fields={collisionShape:p.shape,collisionAnchor:p.anchor,anchorPointX:p.anchorPoint.x,anchorPointY:p.anchorPoint.y,
    offsetX:p.offset.x,offsetY:p.offset.y,collisionRadius:p.radius??12,collisionWidth:p.width??24,
    collisionHeight:p.height??24,collisionReason:p.reason??"",objectX:p.position.x,objectY:p.position.y};
  for(const [id,value] of Object.entries(fields))$(id).value=value;
  $("referenceStatusLabel").textContent=({unverified:"未验证",verified_by_frames:"已通过画面验证",verified_by_runtime:"已通过运行验证"})[p.referenceStatus];
  $("collisionShape").dispatchEvent(new Event("change"));
  if(!asset)return;
  const {display_anchor:a,shadow:s}=sceneAssets.appearance(asset,p);
  $("shadowEnabled").checked=s.enabled;
  const values=[a.x,a.y,s.offset.x,s.offset.y,s.scale.x,s.scale.y,s.opacity,s.blur];
  appearanceInputs.forEach((id,i)=>$(id).value=values[i]);
}
function updateAppearance(event){
  const editingAnchor=anchorInputs.includes(event.target.id);
  const ids=editingAnchor?anchorInputs:shadowInputs;
  if(!invalidAppearanceInput(ids)){
    const p=config.collisionPolicies.find(policy=>policy.id===selectedPolicy);
    const values=ids.map(id=>$(id).valueAsNumber);
    if(editingAnchor){
      const [x,y]=values;
      p.display_anchor={x,y};
    }else{
      const [x,y,sx,sy,opacity,blur]=values;
      p.shadow={enabled:$("shadowEnabled").checked,offset:{x,y},scale:{x:sx,y:sy},opacity,blur};
    }
    markDirty();drawMap();validate(false);
  }
  checkAppearance();
}
$("appearanceFields").addEventListener("input",updateAppearance);
function render(){
  $("spawnX").max=config.width;
  $("spawnY").max=config.height;
  $("spawnX").value=config.locations.spawn.x;
  $("spawnY").value=config.locations.spawn.y;
  renderPalette();renderObjectList();renderInspector();drawMap();validate(false);
}
function selectPolicy(id){selectedPolicy=id;renderObjectList();renderInspector();drawMap();}
function saveDraft(){
  if(interactionState!=="idle"&&!transitionInteraction("END_POINTER"))return false;
  if(!checkAppearance(true))return false;
  const errors=validate();
  if(errors.length){alert("配置未应用。请先修复校验错误。");return false;}
  if(!transitionInteraction("BEGIN_SAVE"))return false;
  try{
    localStorage.setItem(WORLD_CONFIG_KEY,JSON.stringify(config));
    localStorage.removeItem(DRAFT_KEY);dirty=false;$("saveState").textContent="已保存并应用到本地游戏";
    transitionInteraction("SAVE_SUCCESS");
    return true;
  }catch(error){
    transitionInteraction("SAVE_FAILURE");
    alert("无法保存到浏览器本地存储："+error.message);return false;
  }
}
function downloadJSON(){
  if(!checkAppearance(true))return;
  const blob=new Blob([JSON.stringify(config,null,2)],{type:"application/json"});
  const url=URL.createObjectURL(blob),a=document.createElement("a");
  a.href=url;a.download="qinglan-valley-world.json";a.click();URL.revokeObjectURL(url);
}
function resizeMap(){
  const width=Number($("worldWidth").value),height=Number($("worldHeight").value),tileSize=Number($("tileSize").value);
  try{config=resizeWorld(config,width,height,tileSize);}
  catch(error){alert(error.message);return;}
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
    const {x,y}=world.collisionOrigin(p);
    const distance=Math.hypot(point.x-x,point.y-y);
    const contours=p.shape==="mask"?world.maskContours(p.id,p):[];
    const xs=contours.flatMap(c=>c.points.map(item=>item.x)),ys=contours.flatMap(c=>c.points.map(item=>item.y));
    const hit=p.shape==="circle"?distance<=Math.max(p.radius,14):p.shape==="rect"?point.x>=x-8&&point.x<=x+p.width+8&&point.y>=y-8&&point.y<=y+p.height+8:p.shape==="mask"?xs.length>0&&point.x>=Math.min(...xs)-8&&point.x<=Math.max(...xs)+8&&point.y>=Math.min(...ys)-8&&point.y<=Math.max(...ys)+8:distance<=18;
    if(hit&&distance<best){nearest=p;best=distance;}
  }
  if(nearest)selectPolicy(nearest.id);
}
$("mapMode").addEventListener("click",()=>setMode("map"));
$("collisionMode").addEventListener("click",()=>setMode("collision"));
$("applyDimensions").addEventListener("click",resizeMap);
$("applySpawn").addEventListener("click",()=>{
  const x=$("spawnX"),y=$("spawnY");
  if(!x.reportValidity()||!y.reportValidity())return;
  config.locations.spawn={x:x.valueAsNumber,y:y.valueAsNumber};
  markDirty();drawMap();validate();
});
$("applyObjectPosition").addEventListener("click",applyObjectPosition);
$("collisionForm").addEventListener("submit",applyCollision);
$("collisionShape").addEventListener("change",()=>{
  const shape=$("collisionShape").value;
  $("circleFields").classList.toggle("hidden",shape!=="circle");
  $("rectFields").classList.toggle("hidden",shape!=="rect");
  $("noneFields").classList.toggle("hidden",shape!=="none");
  $("maskFields").classList.toggle("hidden",shape!=="mask");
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
  if(mode==="map"){
    if(!transitionInteraction("BEGIN_PAINT"))return;
    canvas.setPointerCapture(event.pointerId);paintAt(event);
  }else{
    if(transitionInteraction("SELECT_OBJECT"))selectAtPoint(canvasPoint(event));
  }
});
$("worldCanvas").addEventListener("pointermove",event=>{
  const p=canvasPoint(event);$("cursorPosition").textContent="X "+Math.round(p.x)+" · Y "+Math.round(p.y);
  if(mode==="map"&&interactionState==="painting")paintAt(event);
});
$("worldCanvas").addEventListener("pointerup",()=>{if(transitionInteraction("END_POINTER"))validate();});
$("worldCanvas").addEventListener("pointercancel",()=>{if(transitionInteraction("CANCEL"))validate();});
$("worldCanvas").addEventListener("contextmenu",event=>event.preventDefault());
$("runGame")?.addEventListener("click",event=>{if(!(dirty?saveDraft():checkAppearance(true))||!transitionInteraction("BEGIN_PREVIEW"))event.preventDefault();});
$("worldWidth").value=config.width;$("worldHeight").value=config.height;$("tileSize").value=config.tileSize;
restoreDraft();
$("worldWidth").value=config.width;$("worldHeight").value=config.height;$("tileSize").value=config.tileSize;
render();
if(dirty)validate();
