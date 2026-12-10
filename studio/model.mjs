export const SCHEMA = "agentfactory.game-project/v1";
export const SECTIONS = [
  ["scenes","地图 / 场景"],["assets","素材 / 碰撞"],["entities","角色 / NPC / 妖兽"],
  ["dialogues","对话"],["quests","任务"],["items","物品 / 背包"],
  ["equipment","装备 / 法宝"],["skills","技能 / 法术"],["acceptance","验收流程"]
];
export const clone = value => JSON.parse(JSON.stringify(value));

export function createStarterProject(id="new-game", title="新游戏") {
  const rows = Array.from({length:12},(_,y)=>Array.from({length:20},(_,x)=>(x===0||y===0||x===19||y===11)?"W":"G").join(""));
  return {
    schema_version:SCHEMA,id,title,platform:"browser",perspective:"top_down_2d",
    viewport:{width:960,height:576},assets:[],
    scenes:[{id:"first-scene",width:960,height:576,tile_size:48,
      tiles:{G:{walkable:true,asset_id:""},W:{walkable:false,asset_id:""}},
      layers:[{id:"ground",kind:"tilemap",visible:true,collision:true,rows}]}],
    entities:[],dialogues:[],quests:[],items:[],equipment:[],skills:[],acceptance:[]
  };
}
export function recordTemplate(section,id) {
  const common={id};
  const templates={
    scenes:{...common,width:960,height:576,tile_size:48,tiles:{G:{walkable:true},W:{walkable:false}},layers:[{id:"ground",kind:"tilemap",visible:true,collision:true,rows:Array.from({length:12},()=> "G".repeat(20))}]},
    assets:{...common,path:"assets/replace-me.png",kind:"character",width:64,height:64,sha256:"",collision:{mode:"alpha_mask",alpha_threshold:96,anchor:{x:.5,y:.9},offset:{x:0,y:0}}},
    entities:{...common,scene_id:"first-scene",kind:"npc",asset_id:"",x:100,y:100,dialogue_id:"",quest_id:""},
    dialogues:{...common,start:"start-node",nodes:[{id:"start-node",text:"输入对话内容",options:[]}]},
    quests:{...common,npc_id:"",prerequisites:[],objectives:[{kind:"collect",target_id:"",count:1}],rewards:[]},
    items:{...common,name:"新物品",kind:"material",stack_limit:99},
    equipment:{...common,item_id:"",slot:"weapon",stats:{attack:1},skill_id:""},
    skills:{...common,name:"新技能",qi_cost:0,mana_cost:0,cooldown:1,range:48},
    acceptance:{...common,steps:[{action:"interact",target_id:""}],assertions:[{path:"state.quest.example.completed",equals:true}]}
  };
  if(!templates[section]) throw new Error("unsupported section");
  return clone(templates[section]);
}
const idOK = value => typeof value==="string" && /^[a-z][a-z0-9-]{1,63}$/.test(value);
const finite = value => typeof value==="number" && Number.isFinite(value);
const unique = (items, errors, label) => {
  const ids=new Set();
  for(const item of items||[]) {
    if(!idOK(item.id)||ids.has(item.id)) errors.push(label+": id 无效或重复 ("+(item.id||"空")+")");
    ids.add(item.id);
  }
  return ids;
};
export function validateProject(p) {
  const errors=[];
  if(!p||p.schema_version!==SCHEMA) return ["schema_version 不正确"];
  if(!idOK(p.id)||!p.title?.trim()||p.platform!=="browser"||p.perspective!=="top_down_2d") errors.push("项目标识、标题、平台或视角不完整");
  if(!p.viewport||!Number.isInteger(p.viewport.width)||!Number.isInteger(p.viewport.height)||p.viewport.width<320||p.viewport.height<240) errors.push("视口尺寸无效");
  const assetIDs=unique(p.assets,errors,"素材"), sceneIDs=unique(p.scenes,errors,"场景");
  const entityIDs=unique(p.entities,errors,"实体"), dialogueIDs=unique(p.dialogues,errors,"对话");
  const questIDs=unique(p.quests,errors,"任务"), itemIDs=unique(p.items,errors,"物品");
  const equipmentIDs=unique(p.equipment,errors,"装备"), skillIDs=unique(p.skills,errors,"技能");
  const assetPaths=new Set();
  for(const a of p.assets||[]) {
    if(!a.path||a.path.startsWith("/")||a.path.includes("\\\\")||/[\\:?#]/.test(a.path)||a.path.split("/").includes("..")||assetPaths.has(a.path)) errors.push("素材 "+a.id+" 路径不安全或重复");
    assetPaths.add(a.path);
    if(!Number.isInteger(a.width)||a.width<1||!Number.isInteger(a.height)||a.height<1||!/^[a-f0-9]{64}$/i.test(a.sha256||"")) errors.push("素材 "+a.id+" 缺少尺寸或 SHA-256");
    const c=a.collision||{};
    const anchor=c.anchor||{},offset=c.offset||{};
    if(!["none","alpha_mask","polygon","circle","rect"].includes(c.mode)||!finite(anchor.x)||!finite(anchor.y)||anchor.x<0||anchor.x>1||anchor.y<0||anchor.y>1||!finite(offset.x)||!finite(offset.y)) errors.push("素材 "+a.id+" 碰撞模式或锚点无效");
    if(c.mode==="alpha_mask"&&(!Number.isInteger(c.alpha_threshold)||c.alpha_threshold<1||c.alpha_threshold>255)) errors.push("素材 "+a.id+" Alpha 阈值必须为 1..255");
    if(c.mode==="polygon"&&(!Array.isArray(c.polygon)||c.polygon.length<3||c.polygon.some(pt=>!finite(pt.x)||!finite(pt.y)||pt.x<0||pt.x>1||pt.y<0||pt.y>1))) errors.push("素材 "+a.id+" 多边形轮廓无效");
    if(c.mode==="circle"&&(!finite(c.radius)||c.radius<=0)) errors.push("素材 "+a.id+" 圆形半径无效");
    if(c.mode==="rect"&&(!finite(c.width)||!finite(c.height)||c.width<=0||c.height<=0)) errors.push("素材 "+a.id+" 矩形尺寸无效");
  }
  for(const s of p.scenes||[]) {
    if(!Number.isInteger(s.width)||!Number.isInteger(s.height)||!Number.isInteger(s.tile_size)||s.tile_size<1||s.width%s.tile_size||s.height%s.tile_size) errors.push("场景 "+s.id+" 尺寸必须能被 tile_size 整除");
    if(!s.tiles||!Array.isArray(s.layers)||!s.layers.length) { errors.push("场景 "+s.id+" 缺少图块或图层"); continue; }
    const layerIDs=new Set();
    for(const l of s.layers) {
      if(!idOK(l.id)||layerIDs.has(l.id)) errors.push("场景 "+s.id+" 图层 ID 无效或重复");
      layerIDs.add(l.id);
      if(!["tilemap","objects","foreground","background"].includes(l.kind)) errors.push("图层 "+l.id+" 类型无效");
      if(l.kind==="tilemap") {
        if(!Array.isArray(l.rows)||l.rows.length!==s.height/s.tile_size) errors.push("图层 "+l.id+" 行数不匹配");
        for(const row of l.rows||[]) {
          const cells=Array.from(row);
          if(cells.length!==s.width/s.tile_size) errors.push("图层 "+l.id+" 列数不匹配");
          for(const cell of cells) if(!Object.hasOwn(s.tiles,cell)) errors.push("图层 "+l.id+" 使用未定义图块 "+cell);
        }
      }
    }
    for(const [symbol,tile] of Object.entries(s.tiles)) if(Array.from(symbol).length!==1||(tile.asset_id&&!assetIDs.has(tile.asset_id))) errors.push("场景 "+s.id+" 图块 "+symbol+" 的素材引用无效");
  }
  const dialogueByID=new Map((p.dialogues||[]).map(d=>[d.id,d]));
  for(const d of p.dialogues||[]) {
    const nodes=new Set((d.nodes||[]).map(n=>n.id));
    if(!nodes.has(d.start)||!nodes.size) errors.push("对话 "+d.id+" 起始节点无效");
    for(const n of d.nodes||[]) for(const o of n.options||[]) if(!o.text?.trim()||(o.next&&!nodes.has(o.next))) errors.push("对话 "+d.id+" 存在无效选项");
  }
  const entities=new Map((p.entities||[]).map(e=>[e.id,e]));
  const inRange=(n,min,max)=>Number.isFinite(n)&&n>=min&&n<=max;
  for(const e of p.entities||[]) {
    const a=e.display_anchor, s=e.shadow;
    if(a!=null&&(!inRange(a.x,0,1)||!inRange(a.y,0,1))) errors.push("显示锚点无效："+e.id);
    if(s!=null&&(typeof s.enabled!=="boolean"||!inRange(s.offset?.x,-4096,4096)||!inRange(s.offset?.y,-4096,4096)||
      !inRange(s.scale?.x,Number.MIN_VALUE,4)||!inRange(s.scale?.y,Number.MIN_VALUE,4)||
      !inRange(s.opacity,0,1)||!inRange(s.blur,0,64))) errors.push("阴影参数无效："+e.id);
    if(!sceneIDs.has(e.scene_id)||!assetIDs.has(e.asset_id)||!finite(e.x)||!finite(e.y)) errors.push("实体 "+e.id+" 场景、素材或坐标无效");
    if(!["player","npc","enemy","prop","pickup"].includes(e.kind)) errors.push("实体 "+e.id+" 类型无效");
    if(e.dialogue_id&&!dialogueIDs.has(e.dialogue_id)) errors.push("实体 "+e.id+" 对话引用不存在");
    if(e.kind==="npc"&&!e.dialogue_id) errors.push("NPC "+e.id+" 必须绑定对话");
  }
  for(const it of p.items||[]) if(!it.name?.trim()||!["material","consumable","equipment","quest"].includes(it.kind)||!Number.isInteger(it.stack_limit)||it.stack_limit<1) errors.push("物品 "+it.id+" 定义无效");
  const quests=new Map((p.quests||[]).map(q=>[q.id,q]));
  for(const q of p.quests||[]) {
    if(entities.get(q.npc_id)?.kind!=="npc"||!q.objectives?.length) errors.push("任务 "+q.id+" 必须关联 NPC 和目标");
    for(const o of q.objectives||[]) {
      if(!["defeat","collect","interact","talk"].includes(o.kind)||!Number.isInteger(o.count)||o.count<1) errors.push("任务 "+q.id+" 目标定义无效");
      if(o.kind==="collect"?!itemIDs.has(o.target_id):!entityIDs.has(o.target_id)) errors.push("任务 "+q.id+" 目标引用不存在");
    }
    for(const r of q.rewards||[]) if(!itemIDs.has(r.item_id)||!Number.isInteger(r.count)||r.count<1) errors.push("任务 "+q.id+" 奖励引用无效");
  }
  const visit=(id,stack=new Set(),done=new Set())=>{
    if(stack.has(id)) return false; if(done.has(id)) return true;
    stack.add(id); for(const dep of quests.get(id)?.prerequisites||[]) { if(!quests.has(dep)||!visit(dep,stack,done)) return false; }
    stack.delete(id); done.add(id); return true;
  };
  for(const id of quests.keys()) if(!visit(id)) { errors.push("任务前置条件存在环或未知引用"); break; }
  const skills=new Set((p.skills||[]).map(s=>s.id));
  for(const s of p.skills||[]) if(!s.name?.trim()||![s.qi_cost,s.mana_cost,s.cooldown,s.range].every(v=>finite(v)&&v>=0)) errors.push("技能 "+s.id+" 数值无效");
  for(const e of p.equipment||[]) if(!itemIDs.has(e.item_id)||p.items.find(it=>it.id===e.item_id)?.kind!=="equipment"||!e.slot|| (e.skill_id&&!skills.has(e.skill_id))) errors.push("装备 "+e.id+" 物品、槽位或技能引用无效");
  for(const e of p.entities||[]) if(e.quest_id&&!questIDs.has(e.quest_id)) errors.push("实体 "+e.id+" 任务引用不存在");
  for(const a of p.acceptance||[]) {
    if(!a.steps?.length||!a.assertions?.length) errors.push("验收场景 "+a.id+" 必须有操作步骤和断言");
    for(const step of a.steps||[]) if(!["move","interact","attack","cast","collect","equip","buy","save","load","wait"].includes(step.action)) errors.push("验收场景 "+a.id+" 有未知操作 "+step.action);
    for(const assertion of a.assertions||[]) if(!assertion.path?.startsWith("state.")) errors.push("验收场景 "+a.id+" 断言只能读取 state.*");
  }
  if(!p.scenes?.length||!p.entities?.length||!p.acceptance?.length) errors.push("至少需要一个场景、一个实体和一个端到端验收场景");
  return [...new Set(errors)];
}
export function paintTile(project,sceneID,layerID,row,col,symbol) {
  const scene=project.scenes.find(s=>s.id===sceneID), layer=scene?.layers.find(l=>l.id===layerID);
  if(!scene||!layer||layer.kind!=="tilemap"||!Object.hasOwn(scene.tiles,symbol)) throw new Error("invalid tile paint target");
  const rows=layer.rows.map(row=>Array.from(row));
  if(row<0||row>=rows.length||col<0||col>=rows[row].length) throw new Error("tile coordinate out of bounds");
  rows[row][col]=symbol; layer.rows=rows.map(cells=>cells.join(""));
  return project;
}
