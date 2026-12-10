import {SCHEMA,SECTIONS,clone,createStarterProject,recordTemplate,validateProject,paintTile} from "./model.mjs";

let project=createStarterProject();
let section="scenes",selectedID=project.scenes[0].id,selectedTile="G",recordSequence=1;
const $=id=>document.getElementById(id);
const sectionMap=()=>Object.fromEntries(SECTIONS);
const currentList=()=>project[section]||[];
const currentRecord=()=>currentList().find(x=>x.id===selectedID);
const make=(tag,cls,text)=>{const el=document.createElement(tag);if(cls)el.className=cls;if(text!==undefined)el.textContent=text;return el;};

function syncHeader(){
  $("projectTitle").value=project.title;
  $("projectId").value=project.id;
}
function renderNavigation(){
  const nav=$("sectionNav");nav.replaceChildren();
  for(const [key,label] of SECTIONS){
    const b=make("button",section===key?"active":"",label+" · "+(project[key]?.length||0));
    b.type="button";b.addEventListener("click",()=>{section=key;selectedID=project[key]?.[0]?.id||null;render();});
    nav.append(b);
  }
}
function renderList(){
  const list=$("recordList");list.replaceChildren();
  const rows=currentList();
  $("recordCount").textContent=String(rows.length);
  for(const record of rows){
    const b=make("button",record.id===selectedID?"active":"");
    b.append(make("span","",record.name||record.title||record.id));
    b.append(make("small","",record.id));
    b.addEventListener("click",()=>{selectedID=record.id;renderList();renderInspector();renderMap();});
    list.append(b);
  }
  if(!rows.length) list.append(make("div","empty","暂无记录。点击“新建记录”开始配置。"));
}
function renderInspector(){
  const record=currentRecord();
  $("inspector").value=record?JSON.stringify(record,null,2):"";
  $("inspector").disabled=!record;
  $("deleteRecord").disabled=!record;
  $("applyRecord").disabled=!record;
}
function renderMap(){
  const canvas=$("mapCanvas"),ctx=canvas.getContext("2d");
  ctx.clearRect(0,0,canvas.width,canvas.height);
  const scene=section==="scenes"?currentRecord():null;
  const layer=scene?.layers?.find(x=>x.kind==="tilemap");
  const rows=layer?.rows||[];
  if(!scene||!rows.length){
    ctx.fillStyle="#8799aa";ctx.font="14px sans-serif";ctx.fillText("选择地图 / 场景记录查看网格",18,32);
    $("mapHint").textContent="仅场景记录支持网格绘制";
    $("tilePalette").replaceChildren();$("mapDimensions").textContent="";
    return;
  }
  $("mapHint").textContent="点击网格单元绘制所选图块";
  const cols=Array.from(rows[0]).length,cell=Math.min(canvas.width/cols,canvas.height/rows.length);
  const usedTiles=Object.keys(scene.tiles||{});
  if(!usedTiles.includes(selectedTile))selectedTile=usedTiles[0]||"";
  const palette=$("tilePalette");palette.replaceChildren();
  for(const symbol of usedTiles){
    const b=make("button","tile-choice"+(symbol===selectedTile?" active":""),symbol+" · "+(scene.tiles[symbol].walkable?"可走":"阻挡"));
    b.addEventListener("click",()=>{selectedTile=symbol;renderMap();});palette.append(b);
  }
  $("mapDimensions").textContent=scene.width+" × "+scene.height+" · "+cols+" × "+rows.length+" 格";
  ctx.fillStyle="#0a141b";ctx.fillRect(0,0,canvas.width,canvas.height);
  rows.forEach((row,y)=>Array.from(row).forEach((symbol,x)=>{
    const tile=scene.tiles[symbol]||{};
    ctx.fillStyle=tile.walkable?"#416b5b":"#34404a";
    ctx.fillRect(x*cell,y*cell,cell-1,cell-1);
    ctx.fillStyle="#e7eee8";ctx.font=Math.max(10,cell*.38)+"px monospace";
    ctx.textAlign="center";ctx.textBaseline="middle";ctx.fillText(symbol,x*cell+cell/2,y*cell+cell/2);
  }));
  canvas.dataset.cols=String(cols);canvas.dataset.rows=String(rows.length);
  canvas.dataset.cell=String(cell);
}
function render(){
  syncHeader();renderNavigation();$("sectionTitle").textContent=sectionMap()[section];
  $("addRecord").textContent="＋ 新建"+sectionMap()[section].split(" / ")[0]+"记录";
  renderList();renderInspector();renderMap();
}
function validate(){
  const errors=validateProject(project),summary=$("qualitySummary"),details=$("qualityErrors");
  summary.className="quality-summary "+(errors.length?"fail":"pass");
  summary.textContent=errors.length?"未通过 · "+errors.length+" 项问题":"通过 · 项目结构与跨系统引用完整";
  details.textContent=errors.length?errors.map((e,i)=>(i+1)+". "+e).join("\n"):"所有结构检查通过。还需要运行时测试和真实浏览器验收；结构通过不等于游戏已通关。";
  return errors;
}
$("projectTitle").addEventListener("change",e=>{project.title=e.target.value.trim();});
$("projectId").addEventListener("change",e=>{project.id=e.target.value.trim();});
$("addRecord").addEventListener("click",()=>{
  const id=section.replace(/s$/,"")+"-"+String(recordSequence++).padStart(2,"0");
  const record=recordTemplate(section,id);
  currentList().push(record);selectedID=id;render();validate();
});
$("deleteRecord").addEventListener("click",()=>{
  const index=currentList().findIndex(x=>x.id===selectedID);if(index<0)return;
  if(!confirm("删除记录 "+selectedID+"？其他记录对它的引用会在项目校验时显示为错误。"))return;
  currentList().splice(index,1);selectedID=currentList()[0]?.id||null;render();validate();
});
$("applyRecord").addEventListener("click",()=>{
  try{
    const edited=JSON.parse($("inspector").value);
    if(!edited||typeof edited!=="object"||Array.isArray(edited)||!edited.id)throw new Error("记录必须是带 id 的 JSON 对象");
    const list=currentList(),index=list.findIndex(x=>x.id===selectedID);
    if(index<0)throw new Error("当前记录已不存在");
    if(edited.id!==selectedID&&list.some(x=>x.id===edited.id))throw new Error("同一系统内不能重复 ID");
    list[index]=edited;selectedID=edited.id;render();validate();
  }catch(error){alert("无法应用修改："+error.message);}
});
$("validateProject").addEventListener("click",validate);
$("exportProject").addEventListener("click",()=>{
  const errors=validate();if(errors.length){alert("项目结构校验未通过，请先修复右侧问题。");return;}
  const blob=new Blob([JSON.stringify(project,null,2)],{type:"application/json"});
  const url=URL.createObjectURL(blob),a=make("a");a.href=url;a.download=project.id+".game-project.json";a.click();URL.revokeObjectURL(url);
});
$("newProject").addEventListener("click",()=>{
  const id=prompt("项目 ID（小写字母开头，可含数字和连字符）","new-game");
  if(!id)return;project=createStarterProject(id,"新游戏");section="scenes";selectedID=project.scenes[0].id;render();validate();
});
$("importProject").addEventListener("click",()=>$("fileInput").click());
$("fileInput").addEventListener("change",async e=>{
  const file=e.target.files?.[0];if(!file)return;
  try{const parsed=JSON.parse(await file.text());if(parsed.schema_version!==SCHEMA)throw new Error("不支持的项目 schema");project=parsed;section="scenes";selectedID=project.scenes?.[0]?.id||null;render();validate();}
  catch(error){alert("导入失败："+error.message);}finally{e.target.value="";}
});
$("mapCanvas").addEventListener("click",e=>{
  if(section!=="scenes"||!currentRecord())return;
  const canvas=e.currentTarget,rect=canvas.getBoundingClientRect();
  const x=(e.clientX-rect.left)*canvas.width/rect.width,y=(e.clientY-rect.top)*canvas.height/rect.height;
  const cols=Number(canvas.dataset.cols),rows=Number(canvas.dataset.rows),cell=Number(canvas.dataset.cell);
  const col=Math.floor(x/cell),row=Math.floor(y/cell);
  try{paintTile(project,selectedID,currentRecord().layers.find(l=>l.kind==="tilemap").id,row,col,selectedTile);renderInspector();renderMap();}
  catch(error){alert("绘制失败："+error.message);}
});
render();validate();
