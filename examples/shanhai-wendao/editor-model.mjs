import "./assets/collision-data.js";
import "./world.js";

export const WORLD_CONFIG_KEY = "shanhai-wendao-world-config-v3";
export const WORLD_CONFIG_SCHEMA = "shanhai-wendao.world/v3";
export const TILE_TYPES = [
  {id:"G",name:"草地",walkable:true,color:"#496b4d"},
  {id:"P",name:"石径",walkable:true,color:"#897d62"},
  {id:"W",name:"水域",walkable:false,color:"#376f79"},
  {id:"T",name:"边界 / 密林",walkable:false,color:"#253d32"}
];
const finite = Number.isFinite;
const clone = value => JSON.parse(JSON.stringify(value));
const expectedPolicyIDs = c => [
  ...(Array.isArray(c.rocks)?c.rocks:[]).map(x=>x.id),
  ...(Array.isArray(c.trees)?c.trees:[]).map((_,i)=>"tree-trunk-"+i),
  "shrine","chest","spring","npc",
  ...(Array.isArray(c.locations?.herbs)?c.locations.herbs:[]).map(x=>x.id),
  ...(Array.isArray(c.locations?.enemies)?c.locations.enemies:[]).map(x=>x.id),
  ...(Array.isArray(c.locations?.residents)?c.locations.residents:[]).map(x=>x.id)
];
export function validateWorldConfig(c,{checkReachability=true}={}){
  const errors=[];
  const world=globalThis.ShGameWorld;
  if(!c||c.schema_version!==WORLD_CONFIG_SCHEMA)return ["世界配置版本不受支持"];
  if(!Number.isInteger(c.width)||!Number.isInteger(c.height)||!Number.isInteger(c.tileSize)||c.tileSize<8||c.tileSize>128||c.width<320||c.height<240||c.width>4096||c.height>4096||c.width%c.tileSize||c.height%c.tileSize)errors.push("地图尺寸必须为正整数，且宽高能被图块尺寸整除");
  const cols=c.width/c.tileSize,rows=c.height/c.tileSize;
  if(!Array.isArray(c.map)||c.map.length!==rows)errors.push("地图行数与高度不匹配");
  else c.map.forEach((row,i)=>{
    if(typeof row!=="string"||row.length!==cols)errors.push("第 "+(i+1)+" 行宽度不匹配");
    else if(/[^TGWP]/.test(row))errors.push("第 "+(i+1)+" 行含有未知图块");
    else if(row[0]!=="T"||row[row.length-1]!=="T")errors.push("第 "+(i+1)+" 行缺少左右边界");
  });
  if(Array.isArray(c.map)&&c.map.length){
    if(typeof c.map[0]==="string"&&c.map[0].length===cols&&!/^T+$/.test(c.map[0]))errors.push("地图顶部必须保持封闭边界");
    if(typeof c.map.at(-1)==="string"&&c.map.at(-1).length===cols&&!/^T+$/.test(c.map.at(-1)))errors.push("地图底部必须保持封闭边界");
  }
  const locations=c.locations||{};
  for(const key of ["spawn","shrine","npc","chest","spring"]){
    const p=locations[key];if(!p||!finite(p.x)||!finite(p.y))errors.push("缺少有效坐标："+key);
    else if(p.x<0||p.y<0||p.x>c.width||p.y>c.height)errors.push(key+" 超出地图范围");
  }
  for(const key of ["herbs","enemies","residents"])if(!Array.isArray(locations[key]))errors.push("位置集合无效："+key);
  for(const key of ["herbs","enemies","residents"])for(const p of locations[key]||[])if(!p.id||!finite(p.x)||!finite(p.y)||p.x<0||p.y<0||p.x>c.width||p.y>c.height)errors.push(key+" 存在无效对象坐标");
  if(!Array.isArray(c.rocks)||!c.rocks.every(o=>o&&o.id&&finite(o.x)&&finite(o.y)&&o.x>=0&&o.y>=0&&o.x<=c.width&&o.y<=c.height&&finite(o.r)&&o.r>0))errors.push("岩石对象数据无效或超出地图");
  if(!Array.isArray(c.trees)||!c.trees.every(o=>Array.isArray(o)&&o.length>=3&&o.every(finite)&&o[0]>=0&&o[1]>=0&&o[0]<=c.width&&o[1]<=c.height&&o[2]>0))errors.push("树木对象数据无效或超出地图");
  const expected=expectedPolicyIDs(c),policies=Array.isArray(c.collisionPolicies)?c.collisionPolicies:[];
  const ids=new Set();
  for(const p of policies){
    if(!p||!p.id||ids.has(p.id)){errors.push("碰撞策略 ID 为空或重复："+(p?.id||""));continue;}
    ids.add(p.id);
    if(!["circle","rect","mask","none"].includes(p.shape))errors.push(p.id+" 的碰撞形状无效");
    if(!world.validDisplayAnchor(p.display_anchor)||!world.validShadow(p.shadow))errors.push(p.id+" 的显示锚点或阴影无效");
    if(!p.position||!p.anchorPoint||!p.offset||!finite(p.position.x)||!finite(p.position.y)||!finite(p.anchorPoint.x)||!finite(p.anchorPoint.y)||!finite(p.offset.x)||!finite(p.offset.y)||p.position.x<0||p.position.y<0||p.position.x>c.width||p.position.y>c.height||typeof p.anchor!=="string"||!p.anchor||p.anchor.length>64)errors.push(p.id+" 的锚点、位置或偏移无效");
    if(p.shape==="circle"&&(!finite(p.radius)||p.radius<=0))errors.push(p.id+" 的圆形半径必须大于 0");
    if(p.shape==="rect"&&(!finite(p.width)||!finite(p.height)||p.width<=0||p.height<=0))errors.push(p.id+" 的矩形宽高必须大于 0");
    if(p.shape==="circle"&&finite(p.radius)&&p.position&&p.anchorPoint&&p.offset&&(p.position.x+p.anchorPoint.x+p.offset.x-p.radius<0||p.position.y+p.anchorPoint.y+p.offset.y-p.radius<0||p.position.x+p.anchorPoint.x+p.offset.x+p.radius>c.width||p.position.y+p.anchorPoint.y+p.offset.y+p.radius>c.height))errors.push(p.id+" 的圆形碰撞体超出地图");
    if(p.shape==="rect"&&finite(p.width)&&finite(p.height)&&p.position&&p.anchorPoint&&p.offset&&(p.position.x+p.anchorPoint.x+p.offset.x<0||p.position.y+p.anchorPoint.y+p.offset.y<0||p.position.x+p.anchorPoint.x+p.offset.x+p.width>c.width||p.position.y+p.anchorPoint.y+p.offset.y+p.height>c.height))errors.push(p.id+" 的矩形碰撞体超出地图");
    if(p.shape==="mask"&&!world.hasMaskCollider(p.id))errors.push(p.id+" 缺少图片透明轮廓碰撞素材");
    if(p.shape==="none"&&(!p.reason||!p.reason.trim()))errors.push(p.id+" 选择无碰撞时必须填写原因");
    if(!["unverified","verified_by_frames","verified_by_runtime"].includes(p.referenceStatus))errors.push(p.id+" 的参考验证状态无效");
  }
  for(const id of expected)if(!ids.has(id))errors.push(id+" 缺少独立碰撞策略");
  for(const id of ids)if(!expected.includes(id))errors.push(id+" 的碰撞策略没有对应游戏对象");
  const rocks=Array.isArray(c.rocks)?c.rocks:[],trees=Array.isArray(c.trees)?c.trees:[];
  const herbs=Array.isArray(locations.herbs)?locations.herbs:[],enemies=Array.isArray(locations.enemies)?locations.enemies:[],residents=Array.isArray(locations.residents)?locations.residents:[];
  const positions=new Map([
    ...rocks.filter(o=>o&&o.id&&finite(o.x)&&finite(o.y)).map(o=>[o.id,{x:o.x,y:o.y}]),
    ...trees.filter(o=>Array.isArray(o)&&o.length>=2&&finite(o[0])&&finite(o[1])).map((o,i)=>["tree-trunk-"+i,{x:o[0],y:o[1]}]),
    ...[["shrine",locations.shrine],["chest",locations.chest],["spring",locations.spring],["npc",locations.npc]].filter(([,o])=>o&&finite(o.x)&&finite(o.y)),
    ...herbs.filter(o=>o&&o.id&&finite(o.x)&&finite(o.y)).map(o=>[o.id,{x:o.x,y:o.y}]),
    ...enemies.filter(o=>o&&o.id&&finite(o.x)&&finite(o.y)).map(o=>[o.id,{x:o.x,y:o.y}]),
    ...residents.filter(o=>o&&o.id&&finite(o.x)&&finite(o.y)).map(o=>[o.id,{x:o.x,y:o.y}])
  ]);
  for(const p of policies){
    const source=positions.get(p.id);
    if(source&&p.position&&(Math.abs(source.x-p.position.x)>1e-6||Math.abs(source.y-p.position.y)>1e-6))errors.push(p.id+" 的碰撞位置与可见对象位置不一致");
  }
  if(!errors.length){
    let candidateWorld;
    try{candidateWorld=world.createWorld(c);}
    catch(error){errors.push("无法构建游戏运行时场景："+error.message);}
    if(candidateWorld){
      for(const error of candidateWorld.validateMap())errors.push("运行时场景校验失败："+error);
      if(checkReachability){
        const targets=[
          [locations.npc,locations.npc.interactionRadius||76,"玄清道人"],
          ...(locations.herbs||[]).map(x=>[x,x.interactionRadius||24,x.id]),
          [locations.chest,locations.chest.interactionRadius||58,"旧木匣"],
          [locations.spring,locations.spring.interactionRadius||78,"灵泉"],
          ...(locations.enemies||[]).map(x=>[x,x.interactionRadius||88,x.id]),
          ...residents.map(x=>[x,x.interactionRadius||58,x.name||x.id])
        ];
        for(const [target,range,label] of targets){
          if(!candidateWorld.findPath(locations.spawn,target,range,candidateWorld.playerRadius))
            errors.push("从出生点无法通过游戏运行时碰撞规则到达："+label);
        }
      }
    }
  }
  return [...new Set(errors)];
}
export function paintTile(c,row,col,tile){
  if(!Number.isInteger(row)||!Number.isInteger(col)||row<0||row>=c.map.length||col<0||col>=c.map[row].length)throw new RangeError("图块坐标越界");
  if(!TILE_TYPES.some(t=>t.id===tile))throw new Error("未知图块类型");
  const cells=Array.from(c.map[row]);cells[col]=tile;c.map[row]=cells.join("");return c;
}
export function updateCollision(c,id,patch){
  const p=c.collisionPolicies.find(x=>x.id===id);if(!p)throw new Error("找不到碰撞对象："+id);
  if("position" in patch)throw new Error("对象位置由游戏实体控制，请在对象布局中调整");
  Object.assign(p,clone(patch));
  if(p.shape==="none"){delete p.radius;delete p.width;delete p.height;p.reason=p.reason||"该对象不阻挡玩家移动";}
  if(p.shape==="circle"){delete p.width;delete p.height;p.radius=p.radius||12;delete p.reason;}
  if(p.shape==="rect"){delete p.radius;p.width=p.width||24;p.height=p.height||24;delete p.reason;}
  if(p.shape==="mask"){delete p.radius;delete p.width;delete p.height;delete p.reason;}
  return p;
}

export function getObjectPosition(c,id){
  if(id==="shrine")return clone(c.locations.shrine);
  const rock=c.rocks.find(o=>o.id===id);if(rock)return {x:rock.x,y:rock.y};
  const tree=id.match(/^tree-trunk-(\d+)$/);if(tree){const item=c.trees[Number(tree[1])];if(item)return {x:item[0],y:item[1]};}
  for(const key of ["npc","chest","spring"])if(id===key)return {x:c.locations[key].x,y:c.locations[key].y};
  for(const key of ["herbs","enemies","residents"]){const item=c.locations[key].find(o=>o.id===id);if(item)return {x:item.x,y:item.y};}
  return null;
}
export function moveObject(c,id,x,y){
  if(!finite(x)||!finite(y)||x<0||y<0||x>c.width||y>c.height)throw new RangeError("对象坐标必须位于地图范围内");
  const policy=c.collisionPolicies.find(p=>p.id===id);if(!policy)throw new Error("找不到场景对象："+id);
  if(id==="shrine"){c.locations.shrine.x=x;c.locations.shrine.y=y;policy.position={x,y};}
  else{
    const rock=c.rocks.find(o=>o.id===id);
    if(rock){rock.x=x;rock.y=y;}
    else{
      const tree=id.match(/^tree-trunk-(\d+)$/);
      if(tree&&c.trees[Number(tree[1])]){c.trees[Number(tree[1])][0]=x;c.trees[Number(tree[1])][1]=y;}
      else if(["npc","chest","spring"].includes(id)){c.locations[id].x=x;c.locations[id].y=y;}
      else{
        const item=[...c.locations.herbs,...c.locations.enemies,...c.locations.residents].find(o=>o.id===id);
        if(!item)throw new Error("对象位置不支持编辑："+id);
        item.x=x;item.y=y;
      }
      policy.position={x,y};
    }
  }
  return policy;
}
export function cloneWorldConfig(c){return clone(c);}
export function summarizeConfig(c){
  return {mapWidth:c.width,mapHeight:c.height,tileSize:c.tileSize,rows:c.map.length,columns:c.map[0]?.length||0,objects:c.collisionPolicies.length,blocked:c.collisionPolicies.filter(p=>p.shape!=="none").length};
}

export function resizeWorld(c,width,height,tileSize=c?.tileSize){
  if(!c||!Array.isArray(c.map)||!Number.isInteger(c.width)||!Number.isInteger(c.height)||
     !Number.isInteger(c.tileSize)||c.tileSize<8||c.tileSize>128||c.width<320||c.height<240||
     c.width>4096||c.height>4096||c.width%c.tileSize||c.height%c.tileSize||
     !Number.isInteger(width)||!Number.isInteger(height)||!Number.isInteger(tileSize)||
     tileSize<8||tileSize>128||width<320||height<240||width>4096||height>4096||
     width%tileSize||height%tileSize){
    throw new RangeError("地图宽高必须在有效范围内，且能被图块尺寸整除");
  }
  const sourceColumns=c.width/c.tileSize,sourceRows=c.height/c.tileSize;
  if(c.map.length!==sourceRows||c.map.some(row=>typeof row!=="string"||row.length!==sourceColumns))
    throw new RangeError("源地图行列与当前尺寸不匹配");
  const old=clone(c),oldColumns=old.width/old.tileSize,oldRows=old.height/old.tileSize;
  const columns=width/tileSize,rows=height/tileSize;
  const map=Array.from({length:rows},(_,y)=>Array.from({length:columns},(_,x)=>{
    if(y===0||y===rows-1||x===0||x===columns-1)return "T";
    const oldY=Math.floor(y*tileSize/old.tileSize),oldX=Math.floor(x*tileSize/old.tileSize);
    const tile=old.map[oldY]?.[oldX];
    const wasOldBoundary=oldY===0||oldY===oldRows-1||oldX===0||oldX===oldColumns-1;
    return tile==="T"&&wasOldBoundary?"G":tile||"G";
  }).join(""));
  return {...old,width,height,tileSize,map};
}
