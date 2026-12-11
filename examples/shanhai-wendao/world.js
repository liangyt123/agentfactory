(function (root, factory) {
  const api = factory(root);
  if (typeof module === "object" && module.exports) module.exports = api;
  root.ShGameWorld = api;
})(globalThis, function createWorldFactory(root) {
  "use strict";

  const WORLD_CONFIG_KEY = "shanhai-wendao-world-config-v3";
  const WORLD_CONFIG_SCHEMA = "shanhai-wendao.world/v3";
  const cloneData = value => JSON.parse(JSON.stringify(value));
  const finitePoint = p => Boolean(p && Number.isFinite(p.x) && Number.isFinite(p.y));
  const validDisplayAnchor = p => p === undefined || (finitePoint(p) && p.x >= 0 && p.x <= 1 && p.y >= 0 && p.y <= 1);
  const validShadow = s => s === undefined || Boolean(s && typeof s.enabled === "boolean" &&
    finitePoint(s.offset) && Math.abs(s.offset.x) <= 4096 && Math.abs(s.offset.y) <= 4096 &&
    finitePoint(s.scale) && s.scale.x > 0 && s.scale.x <= 4 && s.scale.y > 0 && s.scale.y <= 4 &&
    Number.isFinite(s.opacity) && s.opacity >= 0 && s.opacity <= 1 && Number.isFinite(s.blur) && s.blur >= 0 && s.blur <= 64);
  function collisionOrigin(p) {
    if(p.shape==="mask")return {x:p.position.x+p.offset.x,y:p.position.y+p.offset.y};
    return {x:p.position.x+p.anchorPoint.x+p.offset.x,y:p.position.y+p.anchorPoint.y+p.offset.y};
  }
  function usableConfig(c) {
    if (!c || c.schema_version !== WORLD_CONFIG_SCHEMA ||
      !Number.isInteger(c.width) || !Number.isInteger(c.height) ||
      !Number.isInteger(c.tileSize) || c.tileSize < 8 || c.tileSize > 128 ||
      c.width < 320 || c.height < 240 || c.width > 4096 || c.height > 4096 || c.width % c.tileSize || c.height % c.tileSize ||
      !Array.isArray(c.map) || c.map.length !== c.height / c.tileSize ||
      !c.map.every(row => typeof row === "string" && row.length === c.width / c.tileSize && !/[^TGWP]/.test(row)) ||
      !Array.isArray(c.rocks) || !Array.isArray(c.trees) ||
      !c.locations || !c.locations.spawn || !c.locations.shrine || !c.locations.npc || !c.locations.chest || !c.locations.spring ||
      !Array.isArray(c.locations.herbs) || !Array.isArray(c.locations.enemies) || !Array.isArray(c.locations.residents) ||
      !Array.isArray(c.collisionPolicies)) return false;
    const point = p => p && Number.isFinite(p.x) && Number.isFinite(p.y);
    if (![c.locations.spawn,c.locations.shrine,c.locations.npc,c.locations.chest,c.locations.spring,
      ...c.locations.herbs,...c.locations.enemies,...c.locations.residents].every(point)) return false;
    if (!c.rocks.every(o => o && typeof o.id === "string" && point(o) && o.x >= 0 && o.y >= 0 && o.x <= c.width && o.y <= c.height && Number.isFinite(o.r) && o.r > 0)) return false;
    if (!c.trees.every(o => Array.isArray(o) && o.length >= 3 && o.every(Number.isFinite) && o[0] >= 0 && o[1] >= 0 && o[0] <= c.width && o[1] <= c.height && o[2] > 0)) return false;
    const ids = new Set();
    if (!/^T+$/.test(c.map[0]) || !/^T+$/.test(c.map[c.map.length-1]) ||
      c.map.some(row => row[0] !== "T" || row[row.length-1] !== "T")) return false;
    if (![c.locations.spawn,c.locations.npc,c.locations.chest,c.locations.spring,
      ...c.locations.herbs,...c.locations.enemies,...c.locations.residents].every(p => p.x >= 0 && p.y >= 0 && p.x <= c.width && p.y <= c.height)) return false;
    for (const p of c.collisionPolicies) {
      if (!p || typeof p.id !== "string" || ids.has(p.id) || !validDisplayAnchor(p.display_anchor) || !validShadow(p.shadow) ||
        !["circle","rect","mask","none"].includes(p.shape) || !p.position || !p.offset ||
        !point(p.position) || !point(p.anchorPoint) || !point(p.offset) || p.position.x < 0 || p.position.y < 0 || p.position.x > c.width || p.position.y > c.height || typeof p.anchor !== "string" || !p.anchor || p.anchor.length > 64 ||
        !["unverified","verified_by_frames","verified_by_runtime"].includes(p.referenceStatus)) return false;
      ids.add(p.id);
      if (p.shape === "circle" && (!Number.isFinite(p.radius) || p.radius <= 0)) return false;
      if (p.shape === "rect" && (!Number.isFinite(p.width) || !Number.isFinite(p.height) || p.width <= 0 || p.height <= 0 || p.position.x+p.anchorPoint.x+p.offset.x < 0 || p.position.y+p.anchorPoint.y+p.offset.y < 0 || p.position.x+p.anchorPoint.x+p.offset.x+p.width > c.width || p.position.y+p.anchorPoint.y+p.offset.y+p.height > c.height)) return false;
      if (p.shape === "circle" && (p.position.x+p.anchorPoint.x+p.offset.x-p.radius < 0 || p.position.y+p.anchorPoint.y+p.offset.y-p.radius < 0 || p.position.x+p.anchorPoint.x+p.offset.x+p.radius > c.width || p.position.y+p.anchorPoint.y+p.offset.y+p.radius > c.height)) return false;
      if (p.shape === "none" && (typeof p.reason !== "string" || !p.reason.trim())) return false;
    }
    const expected = [
      ...c.rocks.map(o => o.id), ...c.trees.map((_,i) => "tree-trunk-"+i),
      "shrine","chest","spring","npc",...c.locations.herbs.map(o => o.id),...c.locations.enemies.map(o => o.id),...c.locations.residents.map(o=>o.id)
    ];
    if (expected.length !== ids.size || expected.some(id => !ids.has(id))) return false;
    const positions = new Map([
      ...c.rocks.map(o => [o.id,o]), ...c.trees.map((o,i) => ["tree-trunk-"+i,{x:o[0],y:o[1]}]),
      ["shrine",c.locations.shrine],["chest",c.locations.chest],["spring",c.locations.spring],["npc",c.locations.npc],
      ...c.locations.herbs.map(o => [o.id,o]), ...c.locations.enemies.map(o => [o.id,o]), ...c.locations.residents.map(o=>[o.id,o])
    ]);
    for (const p of c.collisionPolicies) {
      const source = positions.get(p.id);
      if (source && (Math.abs(source.x-p.position.x)>1e-6 || Math.abs(source.y-p.position.y)>1e-6)) return false;
    }
    return true;
  }
  function readPersistedConfig() {
    try {
      const raw = root.localStorage?.getItem(WORLD_CONFIG_KEY);
      if (!raw) return null;
      const parsed = JSON.parse(raw);
      if(parsed.locations&&!Array.isArray(parsed.locations.residents))parsed.locations.residents=cloneData(defaultLocations.residents);
      if(parsed.locations&&Array.isArray(parsed.locations.residents)&&Array.isArray(parsed.collisionPolicies))for(const person of defaultLocations.residents){
        if(!parsed.locations.residents.some(item=>item.id===person.id))parsed.locations.residents.push({...person});
        if(!parsed.collisionPolicies.some(item=>item.id===person.id)){
          const authored=defaultCollisionPolicies.find(item=>item.id===person.id),resident=parsed.locations.residents.find(item=>item.id===person.id);
          parsed.collisionPolicies.push({...authored,position:{x:resident.x,y:resident.y}});
        }
      }
      return usableConfig(parsed) ? parsed : null;
    } catch (_) { return null; }
  }

  const defaultWidth = 1440;
  const defaultHeight = 864;
  const defaultTileSize = 48;
  const playerRadius = 12;
  const generatedCollisionData = root.ShGameCollisionData || globalThis.ShGameCollisionData || { schema_version: 1, assets: {}, instances: [] };
  const collisionMaskCache = new Map();
  const legacyMap = [
    "TTTTTTTTTTTTTTTTTTTT",
    "TGGGGGGGGGGGGGGGGGGT",
    "TGGGGGGGGGGWWWWGGGGT",
    "TGGGGGGGGGGWWWWGGGGT",
    "TGGGGGGGPPPPGGGGGGGT",
    "TGGGGGGPPPPPPGGGGGGT",
    "TGGGGGGPPPPPPGGGGGGT",
    "TGGGGGGPPPPPPGGGGGGT",
    "TGGGGGGPPPPPPGGGGGGT",
    "TGGGGGGGPPPPGGGGGGGT",
    "TGGGGGGGGGGGGGGGGGGT",
    "TTTTTTTTTTTTTTTTTTTT"
  ];
  const defaultMap = Array.from({length:18},(_,row)=>{
    const cells=Array(30).fill("G");
    cells[0]="T";cells[29]="T";
    if(row===0||row===17)return "T".repeat(30);
    if(row>=1&&row<=10){
      for(let column=0;column<19;column++)cells[column]=legacyMap[row][column];
    }
    // A river divides the eastern forest. Two stone bridges keep both routes
    // usable, while the old western valley and its pond remain intact.
    if(row>=1&&row<=16){cells[22]="W";cells[23]="W";}
    if(row>=2&&row<=4){for(let column=25;column<=27;column++)cells[column]="W";}
    if(row===7){for(let column=13;column<=27;column++)cells[column]="P";}
    if(row===13){for(let column=13;column<=27;column++)cells[column]="P";}
    if(row>=7&&row<=14)cells[27]="P";
    return cells.join("");
  });

  const defaultRocks = [
    { id: "rock-west-1", x: 125, y: 210, r: 27 },
    { id: "rock-west-2", x: 125, y: 265, r: 25 },
    { id: "rock-east-1", x: 835, y: 250, r: 25 },
    { id: "rock-east-2", x: 870, y: 300, r: 27 },
    { id: "rock-south-west", x: 165, y: 490, r: 26 },
    { id: "rock-south-east", x: 820, y: 510, r: 28 },
    { id: "rock-north-1", x: 420, y: 140, r: 22 },
    { id: "rock-south-1", x: 580, y: 520, r: 22 },
    { id: "rock-east-north", x: 885, y: 175, r: 22 },
    { id: "rock-south-mid", x: 380, y: 515, r: 18 },
    { id: "rock-east-lake", x: 1380, y: 300, r: 22 },
    { id: "rock-east-grove", x: 1250, y: 520, r: 24 },
    { id: "rock-east-south", x: 1380, y: 740, r: 24 },
    { id: "rock-south-grove-1", x: 930, y: 750, r: 20 },
    { id: "rock-south-grove-2", x: 660, y: 760, r: 18 },
    { id: "rock-riverbank", x: 1180, y: 760, r: 22 }
  ];

  const defaultTrees = [
    [70,90,1.1],[180,92,.9],[300,100,.8],[430,85,.85],[550,85,.9],
    [690,90,1.1],[875,95,1],[75,300,1],[170,280,.85],[120,430,.9],
    [225,520,.8],[355,520,.9],[540,530,.85],[680,510,1],[880,420,1],
    [890,535,.8],[850,205,.72],[620,190,.7],[390,180,.7],
    [1010,110,.9],[1160,270,.85],[1380,150,.9],[1390,430,1],
    [1170,500,1.05],[1380,560,.9],[1000,780,.9],[1180,780,1],
    [1370,780,.85],[320,750,.9],[560,770,.85],[820,760,.9]
  ];

  const defaultLocations = {
    shrine: { x: 180, y: 150 },
    spawn: { x: 235, y: 390 },
    npc: { x: 300, y: 386, interactionRadius: 76 },
    residents: [
      {id:"resident-liuqing",name:"柳青",role:"灵草医师",zone:"西谷药圃",portrait:0,x:505,y:315,interactionRadius:58},
      {id:"resident-shenlie",name:"沈猎户",role:"巡山猎户",zone:"竹影溪桥",portrait:1,x:925,y:480,interactionRadius:58},
      {id:"resident-guxingzhou",name:"顾行舟",role:"传信弟子",zone:"东境古道",portrait:2,x:1180,y:620,interactionRadius:58}
    ],
    chest: { x: 260, y: 235, interactionRadius: 58 },
    spring: { x: 795, y: 168, interactionRadius: 78 },
    herbs: [
      {id:"herb-1",x:510,y:245,interactionRadius:24},
      {id:"herb-2",x:650,y:420,interactionRadius:24},
      {id:"herb-3",x:450,y:490,interactionRadius:24}
    ],
    enemies: [
      {id:"mist-fox",x:720,y:300,interactionRadius:88},
      {id:"stone-wolf",x:745,y:455,interactionRadius:88},
      {id:"qingluan-warden",x:1260,y:660,interactionRadius:92}
    ]
  };

  // Every visible/interactive object has an explicit, object-scoped policy.
  // These are current game design choices, not yet verified against tutorial frames.
  const defaultCollisionPolicies = [
    // Local footprints measured from the shipped sprites at their display scale.
    // Rocks use the lower body; the pine canopy and shrine roof are overhangs.
    ...defaultRocks.map(({id,x,y}) => ({
      id,shape:"mask",anchor:"image-alpha-rock",position:{x,y},
      anchorPoint:{x:56,y:76},offset:{x:0,y:0},
      referenceStatus:"unverified"
    })),
    ...defaultTrees.map(([x,y,s],i) => ({
      id:"tree-trunk-"+i,shape:"mask",anchor:"trunk-silhouette",position:{x,y},
      anchorPoint:{x:31,y:83},offset:{x:0,y:0},referenceStatus:"unverified"
    })),
    {id:"shrine",shape:"mask",anchor:"image-alpha-shrine",position:defaultLocations.shrine,anchorPoint:{x:100,y:118},offset:{x:0,y:0},referenceStatus:"unverified"},
    {id:"chest",shape:"mask",anchor:"image-alpha-chest",position:defaultLocations.chest,anchorPoint:{x:48,y:72},offset:{x:0,y:0},referenceStatus:"unverified"},
    {id:"spring",shape:"mask",anchor:"image-alpha-spring",position:defaultLocations.spring,anchorPoint:{x:80,y:56},offset:{x:0,y:0},referenceStatus:"unverified"},
    {id:"npc",shape:"circle",anchor:"foot",position:defaultLocations.npc,anchorPoint:{x:0,y:0},offset:{x:0,y:5},radius:11,referenceStatus:"unverified"},
    ...defaultLocations.residents.map(person=>({id:person.id,shape:"none",anchor:"portrait-marker",position:{x:person.x,y:person.y},anchorPoint:{x:0,y:0},offset:{x:0,y:0},reason:"A dialogue-only resident uses a separate interaction radius and does not block exploration movement.",referenceStatus:"unverified"})),
    ...defaultLocations.herbs.map(h=>({id:h.id,shape:"none",anchor:"center",position:{x:h.x,y:h.y},anchorPoint:{x:0,y:0},offset:{x:0,y:0},reason:"Collectibles are non-blocking; pickup uses a separate proximity radius.",referenceStatus:"unverified"})),
    ...defaultLocations.enemies.map(e=>({id:e.id,shape:"none",anchor:"center",position:{x:e.x,y:e.y},anchorPoint:{x:0,y:0},offset:{x:0,y:0},reason:e.id==="qingluan-warden"?"The sealed guardian is non-blocking; its encounter uses explicit attack ranges.":"Enemies are non-blocking; combat uses separate attack/proximity ranges.",referenceStatus:"unverified"}))
  ];

  const persistedConfig = readPersistedConfig();
  const width = persistedConfig?.width ?? defaultWidth;
  const height = persistedConfig?.height ?? defaultHeight;
  const tileSize = persistedConfig?.tileSize ?? defaultTileSize;
  const map = cloneData(persistedConfig?.map ?? defaultMap);
  const rocks = cloneData(persistedConfig?.rocks ?? defaultRocks);
  const trees = cloneData(persistedConfig?.trees ?? defaultTrees);
  const locations = cloneData(persistedConfig?.locations ?? defaultLocations);
  const collisionPolicies = cloneData(persistedConfig?.collisionPolicies ?? defaultCollisionPolicies);
  // Upgrade older local scene drafts without replacing authored terrain or placements.
  if(!Array.isArray(locations.residents))locations.residents=cloneData(defaultLocations.residents);
  for(const resident of defaultLocations.residents){
    if(!locations.residents.some(person=>person.id===resident.id))locations.residents.push({...resident});
    if(!collisionPolicies.some(policy=>policy.id===resident.id)){
      const policy=defaultCollisionPolicies.find(item=>item.id===resident.id),person=locations.residents.find(item=>item.id===resident.id);
      collisionPolicies.push({...policy,position:{x:person.x,y:person.y}});
    }
  }
  // Older world/v3 drafts used circles and rectangles for these same image
  // objects. Upgrade them to the authored alpha masks while retaining offsets.
  for(const authored of defaultCollisionPolicies){
    if(authored.shape!=="mask")continue;
    const policy=collisionPolicies.find(item=>item.id===authored.id);
    if(policy&&policy.shape!=="mask")Object.assign(policy,{shape:"mask",anchor:authored.anchor,anchorPoint:{...authored.anchorPoint},offset:policy.offset||{...authored.offset}});
  }
  // Existing browser drafts predate the final encounter. Preserve their
  // authored map and objects while adding the new chapter-owned guardian.
  const guardianId="qingluan-warden";
  let guardianLocation=locations.enemies.find(enemy=>enemy.id===guardianId);
  if(!guardianLocation){
    const authored=defaultLocations.enemies.find(enemy=>enemy.id===guardianId);
    guardianLocation={...authored,x:Math.min(authored.x,width-72),y:Math.min(authored.y,height-72)};
    locations.enemies.push(guardianLocation);
  }
  if(!collisionPolicies.some(policy=>policy.id===guardianId)){
    const authored=defaultCollisionPolicies.find(policy=>policy.id===guardianId);
    collisionPolicies.push({...authored,position:{x:guardianLocation.x,y:guardianLocation.y}});
  }

  const maskInstances=(generatedCollisionData.instances||[]).flatMap(instance=>{
    const policy=collisionPolicies.find(item=>item.id===instance.id);
    return policy?.shape==="mask"?[{...instance,x:policy.position.x,y:policy.position.y,anchor:policy.anchorPoint,offset:policy.offset}]:[];
  });
  const colliders = collisionPolicies.filter(p=>p.shape!=="none"&&p.shape!=="mask").map(p=>{
    const {x,y}=collisionOrigin(p);
    if(p.shape==="circle")return {type:"circle",id:p.id,x,y,r:p.radius};
    return {type:"rect",id:p.id,x,y,width:p.width,height:p.height};
  });

  function validateCollisionPolicies() {
    const errors=[],seen=new Set();
    const expected=[
      ...rocks.map(c=>c.id),
      ...trees.map((_,i)=>"tree-trunk-"+i),
      "shrine","chest","spring","npc",
      ...locations.herbs.map(h=>h.id),
      ...locations.enemies.map(e=>e.id),...locations.residents.map(person=>person.id)
    ];
    for(const policy of collisionPolicies){
      if(!policy.id||seen.has(policy.id))errors.push("duplicate or empty collision policy id: "+policy.id);
      seen.add(policy.id);
      if(!["circle","rect","mask","none"].includes(policy.shape))errors.push(policy.id+" has an unknown collision shape");
      if(policy.shape==="mask"&&!maskInstances.some(instance=>instance.id===policy.id))errors.push(policy.id+" has no generated image-alpha collider");
      if(!policy.anchor||!policy.position||!policy.offset||
        ![policy.position.x,policy.position.y,policy.offset.x,policy.offset.y].every(Number.isFinite))
        errors.push(policy.id+" has an invalid anchor or offset");
      if(policy.shape==="circle"&&(!Number.isFinite(policy.radius)||policy.radius<=0))errors.push(policy.id+" has an invalid circle radius");
      if(policy.shape==="rect"&&(!Number.isFinite(policy.width)||!Number.isFinite(policy.height)||policy.width<=0||policy.height<=0))errors.push(policy.id+" has invalid rectangle dimensions");
      if(policy.shape==="none"&&!policy.reason)errors.push(policy.id+" must explain why it has no collision");
      if(policy.referenceStatus!=="unverified"&&policy.referenceStatus!=="verified_by_frames"&&policy.referenceStatus!=="verified_by_runtime")
        errors.push(policy.id+" has an invalid reference verification status");
    }
    for(const id of expected)if(!seen.has(id))errors.push(id+" has no explicit collision policy");
    for(const id of seen)if(!expected.includes(id))errors.push(id+" has a policy but no declared world object");
    return errors;
  }

  const clamp = (value, min, max) => Math.max(min, Math.min(max, value));

  function circleIntersectsRect(cx, cy, radius, rect) {
    if (radius === 0) return cx >= rect.x && cx <= rect.x + rect.width && cy >= rect.y && cy <= rect.y + rect.height;
    const px = clamp(cx, rect.x, rect.x + rect.width);
    const py = clamp(cy, rect.y, rect.y + rect.height);
    const dx = cx - px, dy = cy - py;
    return dx * dx + dy * dy < radius * radius - 1e-7;
  }

  function getCollisionMaskBytes(mask) {
    const key = mask.mask_bits;
    if (collisionMaskCache.has(key)) return collisionMaskCache.get(key);
    const binary = typeof atob === "function"
      ? atob(key)
      : Buffer.from(key, "base64").toString("binary");
    const bytes = Uint8Array.from(binary, character => character.charCodeAt(0));
    collisionMaskCache.set(key, bytes);
    return bytes;
  }

  function assetMaskIntersectsCircle(mask, instance, circleX, circleY, radius) {
    if (!mask || mask.collision_mode !== "mask" || !instance ||
      ![instance.x,instance.y,instance.scale,circleX,circleY,radius].every(Number.isFinite) ||
      instance.scale <= 0 || radius < 0) return false;
    const anchor = instance.anchor || mask.anchor || {x:0,y:0}, offset = instance.offset || mask.offset || {x:0,y:0}, scale = instance.scale;
    const originX = instance.x + offset.x - anchor.x * scale;
    const originY = instance.y + offset.y - anchor.y * scale;
    const minX = Math.max(0,Math.floor((circleX-radius-originX)/scale));
    const maxX = Math.min(mask.width-1,Math.floor((circleX+radius-originX)/scale));
    const minY = Math.max(0,Math.floor((circleY-radius-originY)/scale));
    const maxY = Math.min(mask.height-1,Math.floor((circleY+radius-originY)/scale));
    if (minX>maxX || minY>maxY) return false;
    let bytes;
    try { bytes=getCollisionMaskBytes(mask); } catch (_) { return false; }
    if(bytes.length!==Math.ceil(mask.width*mask.height/8))return false;
    for(let y=minY;y<=maxY;y++)for(let x=minX;x<=maxX;x++){
      const index=y*mask.width+x;
      if((bytes[index>>3]&(1<<(index&7)))===0)continue;
      const left=originX+x*scale,top=originY+y*scale;
      const nearestX=Math.max(left,Math.min(circleX,left+scale));
      const nearestY=Math.max(top,Math.min(circleY,top+scale));
      const dx=circleX-nearestX,dy=circleY-nearestY;
      if(dx*dx+dy*dy<radius*radius-1e-7||(radius===0&&dx===0&&dy===0))return true;
    }
    return false;
  }

  function validateAssetCollisionData() {
    const errors=[],assets=generatedCollisionData.assets||{},instances=generatedCollisionData.instances||[],seen=new Set();
    if(!Array.isArray(instances))return ["generated collision instances must be an array"];
    for(const instance of instances){
      if(!instance||typeof instance.id!=="string"||!instance.id||seen.has(instance.id)){
        errors.push("asset collider instance has an empty or duplicate id");continue;
      }
      seen.add(instance.id);
      const mask=assets[instance.asset_id];
      if(!mask){errors.push(instance.id+" references missing collision asset "+instance.asset_id);continue;}
      if(mask.collision_mode!=="mask")errors.push(instance.id+" references an asset without mask collision");
      if(!Number.isInteger(mask.width)||mask.width<=0||!Number.isInteger(mask.height)||mask.height<=0||
        typeof mask.mask_bits!=="string"||!mask.anchor||!mask.offset||
        ![mask.anchor.x,mask.anchor.y,mask.offset.x,mask.offset.y].every(Number.isFinite)){
        errors.push(instance.id+" references invalid mask geometry");
      }else{
        try{
          const expectedBytes=Math.ceil(mask.width*mask.height/8);
          if(getCollisionMaskBytes(mask).length!==expectedBytes)errors.push(instance.id+" references a truncated or oversized alpha mask");
        }catch(_){errors.push(instance.id+" references an unreadable alpha mask");}
      }
      if(![instance.x,instance.y,instance.scale].every(Number.isFinite)||instance.scale<=0)
        errors.push(instance.id+" has invalid world placement or scale");
    }
    return errors;
  }

  const movingOrigins = new Map(locations.enemies.map(enemy=>[enemy.id,enemy]));

  const collidersById = new Map(colliders.map(collider=>[collider.id,collider]));

  function colliderAt(source, object) {
    if(object?.alive===false)return null;
    const origin=object&&movingOrigins.get(source.id);
    if(!origin)return source;
    return {...source,x:source.x+object.x-origin.x,y:source.y+object.y-origin.y};
  }

  function activeObjectColliders(objects) {
    return colliders.map(source=>colliderAt(source,objects?.get(source.id))).filter(Boolean);
  }

  function colliderBlocksCircle(source, x, y, radius, object) {
    const collider=colliderAt(source,object);
    if(!collider)return false;
    if(collider.type==="rect")return circleIntersectsRect(x,y,radius,collider);
    const dx=x-collider.x,dy=y-collider.y,sum=radius+collider.r;
    return dx*dx+dy*dy<sum*sum-1e-7;
  }

  function objectBlocksCircle(id, x, y, radius, object) {
    const source=collidersById.get(id);
    return !!source&&colliderBlocksCircle(source,x,y,radius,object);
  }

  function isSolidTile(row,col){
    const tile=map[row]?.[col];
    return tile==="T"||tile==="W"||tile===undefined;
  }

  function isBlocked(x, y, radius = playerRadius, {objects, ignoreId} = {}) {
    if (![x,y,radius].every(Number.isFinite) || radius < 0) return true;
    if (x - radius < 0 || y - radius < 0 || x + radius > width || y + radius > height) return true;

    const minCol = Math.floor((x-radius)/tileSize);
    const maxCol = Math.floor((x+radius)/tileSize);
    const minRow = Math.floor((y-radius)/tileSize);
    const maxRow = Math.floor((y+radius)/tileSize);
    for (let row=minRow; row<=maxRow; row++) {
      for (let col=minCol; col<=maxCol; col++) {
        if (isSolidTile(row,col)) {
          if (circleIntersectsRect(x,y,radius,{x:col*tileSize,y:row*tileSize,width:tileSize,height:tileSize})) return true;
        }
      }
    }

    for (const source of colliders) {
      if(source.id!==ignoreId&&colliderBlocksCircle(source,x,y,radius,objects?.get(source.id)))return true;
    }
    for (const instance of maskInstances) {
      const mask=generatedCollisionData.assets?.[instance.asset_id];
      if(mask&&assetMaskIntersectsCircle(mask,instance,x,y,radius))return true;
    }
    return false;
  }

  function moveCircle(x, y, dx, dy, radius = playerRadius, collision) {
    const distance = Math.max(Math.abs(dx), Math.abs(dy));
    const steps = Math.max(1, Math.ceil(distance / Math.max(2, radius / 2)));
    const sx = dx / steps, sy = dy / steps;
    for (let i=0; i<steps; i++) {
      const nx=x+sx;
      if (!isBlocked(nx,y,radius,collision)) x=nx;
      const ny=y+sy;
      if (!isBlocked(x,ny,radius,collision)) y=ny;
    }
    return {x,y};
  }

  // A path edge is valid only if the exact runtime movement resolver can
  // traverse it. Point clearance alone is insufficient around corners.
  function canTraverse(from, to, radius = playerRadius, tolerance = 1.5, collision) {
    if (!from || !to ||
      ![from.x,from.y,to.x,to.y,radius,tolerance].every(Number.isFinite) ||
      radius < 0 || tolerance < 0 ||
      isBlocked(from.x,from.y,radius,collision) || isBlocked(to.x,to.y,radius,collision)) return false;
    const moved = moveCircle(from.x,from.y,to.x-from.x,to.y-from.y,radius,collision);
    return Math.hypot(moved.x-to.x,moved.y-to.y) <= tolerance;
  }

  function findPath(start, target, targetRadius = 0, radius = playerRadius, step = 12, collision) {
    if (!start || !target ||
      ![start.x,start.y,target.x,target.y,targetRadius,radius,step].every(Number.isFinite) ||
      targetRadius < 0 || radius < 0 || step <= 0 ||
      isBlocked(start.x,start.y,radius,collision)) return null;

    const cols = Math.floor((width-2*radius)/step)+1;
    const rows = Math.floor((height-2*radius)/step)+1;
    if (cols <= 0 || rows <= 0) return null;
    const point = index => ({x:radius+(index%cols)*step,y:radius+Math.floor(index/cols)*step});
    const baseCol = clamp(Math.round((start.x-radius)/step),0,cols-1);
    const baseRow = clamp(Math.round((start.y-radius)/step),0,rows-1);
    const parent = new Int32Array(cols*rows);
    parent.fill(-2);
    const queue = new Int32Array(cols*rows);
    let head=0,tail=0,goal=-1;

    // Seed every grid node that the real movement resolver can reach from
    // the arbitrary player position. Multi-source BFS avoids selecting one
    // nearest seed that happens to belong to a disconnected component.
    const seeds=[];
    for(let dr=-2;dr<=2;dr++)for(let dc=-2;dc<=2;dc++){
      const col=baseCol+dc,row=baseRow+dr;
      if(col<0||row<0||col>=cols||row>=rows)continue;
      const index=row*cols+col,p=point(index);
      if(Math.hypot(p.x-start.x,p.y-start.y)>step*2.2)continue;
      if(canTraverse(start,p,radius,1.5,collision))seeds.push({index,distance:Math.hypot(p.x-start.x,p.y-start.y)});
    }
    seeds.sort((a,b)=>a.distance-b.distance);
    for(const seed of seeds){
      if(parent[seed.index]!==-2)continue;
      parent[seed.index]=-1;
      queue[tail++]=seed.index;
    }
    if(!tail)return null;

    const directions=[[-1,0],[1,0],[0,-1],[0,1],[-1,-1],[1,-1],[-1,1],[1,1]];
    while(head<tail) {
      const current=queue[head++], p=point(current);
      if (Math.hypot(p.x-target.x,p.y-target.y)<=targetRadius) {goal=current;break;}
      const cx=current%cols, cy=Math.floor(current/cols);
      for(const [dc,dr] of directions) {
        const nc=cx+dc,nr=cy+dr;
        if(nc<0||nr<0||nc>=cols||nr>=rows)continue;
        const next=nr*cols+nc;
        if(parent[next]!==-2)continue;
        const np=point(next);
        // This checks the entire edge with the same swept, axis-sliding
        // movement implementation used by keyboard-controlled entities.
        if(!canTraverse(p,np,radius,1.5,collision))continue;
        parent[next]=current;
        queue[tail++]=next;
      }
    }
    if(goal<0)return null;
    const path=[];
    for(let current=goal;current!==-1;current=parent[current])path.push(point(current));
    path.reverse();
    // Include the exact live position so callers can follow the route from
    // the current player coordinates rather than an implicit snapped origin.
    return [{x:start.x,y:start.y},...path];
  }

  function validateMap() {
    const errors=[];
    const widthInTiles=map[0]?.length||0;
    const heightInTiles=map.length;
    if(!widthInTiles)errors.push("map is empty");
    if(widthInTiles*tileSize!==width||heightInTiles*tileSize!==height)errors.push("map dimensions do not match world width/height");
    map.forEach((row,index)=>{
      if(row.length!==widthInTiles)errors.push("map row "+index+" has inconsistent width");
      if(/[^TGWP]/.test(row))errors.push("map row "+index+" contains an unknown tile");
      if(row[0]!=="T"||row[row.length-1]!=="T")errors.push("map row "+index+" is missing a side boundary");
    });
    if(map[0]?.includes("G")||map[0]?.includes("P")||map[0]?.includes("W"))errors.push("north boundary must be solid");
    if(map[heightInTiles-1]?.includes("G")||map[heightInTiles-1]?.includes("P")||map[heightInTiles-1]?.includes("W"))errors.push("south boundary must be solid");
    if(isBlocked(locations.spawn.x,locations.spawn.y,playerRadius))errors.push("player spawn is blocked");
    errors.push(...validateCollisionPolicies());
    errors.push(...validateAssetCollisionData());
    return errors;
  }

  function createWorld(config, collisionData = generatedCollisionData) {
    if (!usableConfig(config)) throw new TypeError("invalid world configuration");
    const persisted = JSON.stringify(config);
    return createWorldFactory({
      localStorage: { getItem: key => key === WORLD_CONFIG_KEY ? persisted : null },
      ShGameCollisionData: collisionData
    });
  }

  function snapshotConfig(source) {
    return {
      schema_version: WORLD_CONFIG_SCHEMA,
      width: source.width, height: source.height, tileSize: source.tileSize,
      map: cloneData(source.map), rocks: cloneData(source.rocks), trees: cloneData(source.trees),
      locations: cloneData(source.locations), collisionPolicies: cloneData(source.collisionPolicies)
    };
  }
  function exportConfig() {
    return snapshotConfig({width,height,tileSize,map,rocks,trees,locations,collisionPolicies});
  }
  function defaultConfig() {
    return snapshotConfig({width:defaultWidth,height:defaultHeight,tileSize:defaultTileSize,map:defaultMap,rocks:defaultRocks,trees:defaultTrees,locations:defaultLocations,collisionPolicies:defaultCollisionPolicies});
  }

  function maskContours(id,policyOverride){
    const base=maskInstances.find(item=>item.id===id);if(!base)return [];
    const policy=policyOverride||collisionPolicies.find(item=>item.id===id);
    const instance=policy?{...base,x:policy.position.x,y:policy.position.y,anchor:policy.anchorPoint,offset:policy.offset}:base;
    const mask=generatedCollisionData.assets?.[instance.asset_id];if(!mask)return [];
    const scale=instance.scale,ox=instance.x+instance.offset.x-instance.anchor.x*scale,oy=instance.y+instance.offset.y-instance.anchor.y*scale;
    return (mask.contours||[]).map(contour=>({role:contour.role,points:contour.simplified_points.map(([x,y])=>({x:ox+x*scale,y:oy+y*scale}))}));
  }
  return Object.freeze({width,height,tileSize,playerRadius,map,rocks,trees,colliders,collisionPolicies,locations,isBlocked,isSolidTile,objectBlocksCircle,activeObjectColliders,activeObjectMasks:()=>maskInstances,hasMaskCollider:id=>maskInstances.some(instance=>instance.id===id),maskContours,assetMaskIntersectsCircle,validateAssetCollisionData,moveCircle,canTraverse,findPath,validateMap,validateCollisionPolicies,collisionOrigin,validDisplayAnchor,validShadow,exportConfig,defaultConfig,createWorld,worldConfigKey:WORLD_CONFIG_KEY,worldConfigSchema:WORLD_CONFIG_SCHEMA});
});
