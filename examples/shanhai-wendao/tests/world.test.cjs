const test = require("node:test");
const assert = require("node:assert/strict");
require("../assets/collision-data.js");
const world = require("../world.js");

test("map is rectangular, uses known tiles, and has closed borders", () => {
  assert.deepEqual(world.validateMap(), []);
  assert.equal(world.map.length * world.tileSize, world.height);
  assert.equal(world.map[0].length * world.tileSize, world.width);
});

test("image-alpha masks respect visible silhouettes for rocks, trunks, shrine, chest and spring", () => {
  assert.equal(world.isBlocked(550, 180, world.playerRadius), true, "water blocks the player's full radius");
  assert.equal(world.isBlocked(550, 205, world.playerRadius), false, "path immediately south of water remains walkable");
  assert.equal(world.isBlocked(125, 210, 0), true, "opaque rock pixels block");
  assert.equal(world.isBlocked(125, 225, 0), false, "transparent rock pixels remain walkable");
  assert.equal(world.isBlocked(300, 99, 0), true, "tree trunk pixels block movement");
  assert.equal(world.isBlocked(300, 110, 0), false, "tree canopy and transparent trunk pixels remain walkable");
  assert.equal(world.isBlocked(180, 155, 0), true, "shrine image silhouette blocks");
  assert.equal(world.isBlocked(180, 190, 0), false, "transparent shrine pixels remain walkable");
  assert.equal(world.isBlocked(260, 222, 0), true, "chest image silhouette blocks");
  assert.equal(world.isBlocked(260, 235, 0), false, "transparent pixels below chest remain walkable");
  assert.equal(world.isBlocked(795, 171, world.playerRadius), true, "spring basin blocks movement");
  assert.equal(world.isBlocked(300, 391, world.playerRadius), true, "NPC blocks direct overlap");
});

test("generated silhouettes are mapped to every authored static image object", () => {
  assert.equal(world.activeObjectMasks().length,50);
  for(const id of ["rock-west-1","tree-trunk-2","shrine","chest","spring"]){
    assert.ok(world.maskContours(id).length>0,id+" should expose the same contour used for collision preview");
  }
});

test("movement slides along obstacles and cannot tunnel through water", () => {
  const water = world.moveCircle(550, 220, 0, -100, world.playerRadius);
  assert.ok(water.y >= 202, "player radius must remain outside the water tile");
  assert.ok(water.y < 220, "player should still move up to the shoreline");
  const startY=130;
  assert.equal(world.isBlocked(300,startY,world.playerRadius),false);
  const tree=world.moveCircle(300,startY,0,-45,world.playerRadius);
  assert.ok(tree.y>100,"player should stop before opaque trunk pixels");
  assert.ok(tree.y<startY,"player should approach the tree");
  assert.equal(world.isBlocked(tree.x,tree.y,world.playerRadius),false);
  const slide = world.moveCircle(510, 220, 90, -80, world.playerRadius);
  assert.ok(slide.x > 510 || slide.y < 220, "movement should preserve a free axis when sliding");
});

test("every world object has an explicit per-object collider or no-collision policy",()=>{
  assert.deepEqual(world.validateCollisionPolicies(),[]);
  const policies=new Map(world.collisionPolicies.map(policy=>[policy.id,policy]));
  assert.equal(policies.get("herb-1").shape,"none");
  assert.equal(policies.get("mist-fox").shape,"none");
  assert.equal(policies.get("npc").shape,"circle");
  assert.equal(policies.get("shrine").shape,"mask");
  for(const policy of world.collisionPolicies){
    assert.ok(policy.anchor,policy.id+" must declare its anchor");
    assert.ok(policy.anchorPoint&&Number.isFinite(policy.anchorPoint.x)&&Number.isFinite(policy.anchorPoint.y),policy.id+" must declare a local anchor point");
    assert.ok(policy.offset&&Number.isFinite(policy.offset.x)&&Number.isFinite(policy.offset.y),policy.id+" must declare an offset");
    if(policy.shape==="none")assert.ok(policy.reason,policy.id+" must explain why it is non-blocking");
  }
});

test("all first-quest locations are reachable through collision-safe paths", () => {
  const start=world.locations.spawn;
  const targets=[
    [world.locations.npc,world.locations.npc.interactionRadius,"mentor"],
    ...world.locations.herbs.map((p,i)=>[p,24,"herb-"+(i+1)]),
    [world.locations.chest,world.locations.chest.interactionRadius,"chest"],
    [world.locations.spring,world.locations.spring.interactionRadius,"spring"],
    ...world.locations.enemies.map((p,i)=>[p,p.interactionRadius,"enemy-"+(i+1)])
  ];
  for(const [target,radius,name] of targets) {
    const path=world.findPath(start,target,radius,world.playerRadius);
    assert.ok(path && path.length>0,name+" must be reachable from the player spawn");
    for(const point of path)assert.equal(world.isBlocked(point.x,point.y,world.playerRadius),false,name+" path must not cross a collider");
  }
});

 test("pathfinding remains available beside a tree image-mask boundary",()=>{
  const start={x:300,y:130};
  assert.equal(world.isBlocked(start.x,start.y,world.playerRadius),false,"test must start outside the actual trunk footprint");
  const pathAroundTree=world.findPath(start,{x:550,y:210},8,world.playerRadius);
  assert.ok(pathAroundTree&&pathAroundTree.length>0,"a valid position next to a tree must still be routable");
 });

test("invalid coordinates and map boundaries are blocked", () => {
  assert.equal(world.isBlocked(NaN,100,world.playerRadius),true);
  assert.equal(world.isBlocked(-1,100,world.playerRadius),true);
  assert.equal(world.isBlocked(world.width,300,world.playerRadius),true);
  assert.equal(world.isBlocked(550,160,0),true,"solid water tile blocks even a point");
});

test("generated image alpha masks are authoritative runtime colliders",()=>{
  const config=world.defaultConfig();
  const rock=config.rocks.find(item=>item.id==="rock-west-1"),policy=config.collisionPolicies.find(item=>item.id==="rock-west-1");
  Object.assign(rock,{x:400,y:300});Object.assign(policy,{shape:"mask",position:{x:400,y:300},anchorPoint:{x:0,y:0},offset:{x:0,y:0}});
  const collisionData={
    schema_version:1,
    generator_version:"test",
    assets:{
      "sprite-test":{
        id:"sprite-test",width:2,height:2,collision_mode:"mask",
        anchor:{x:0,y:0},offset:{x:0,y:0},mask_bits:Buffer.from([1]).toString("base64")
      }
    },
    instances:[{id:"rock-west-1",asset_id:"sprite-test",x:400,y:300,scale:1}]
  };
  const withSprite=world.createWorld(config,collisionData);
  assert.deepEqual(withSprite.validateAssetCollisionData(),[]);
  assert.equal(withSprite.isBlocked(400.5,300.5,0.1),true,"opaque source pixel must block");
  assert.equal(withSprite.isBlocked(401.5,300.5,0.1),false,"transparent neighboring pixel must remain walkable");
  assert.equal(withSprite.isBlocked(401.5,301.5,0.1),false,"transparent concave area must remain walkable");
});

test("generated alpha mask with an invalid byte length is rejected before runtime",()=>{
  const collisionData={
    schema_version:1,
    assets:{"broken":{width:4,height:4,collision_mode:"mask",anchor:{x:0,y:0},offset:{x:0,y:0},mask_bits:Buffer.from([1]).toString("base64")}},
    instances:[{id:"broken-instance",asset_id:"broken",x:400,y:300,scale:1}]
  };
  const withBrokenMask=world.createWorld(world.defaultConfig(),collisionData);
  assert.match(withBrokenMask.validateAssetCollisionData().join("\n"),/truncated or oversized alpha mask/);
  assert.equal(withBrokenMask.isBlocked(400.5,300.5,0.1),false,"invalid generated data must not be treated as a valid collider");
});


test("every returned path edge is traversable by the exact runtime movement resolver", () => {
  const targets = [
    [world.locations.npc, world.locations.npc.interactionRadius, "mentor"],
    ...world.locations.herbs.map((p,i)=>[p,p.interactionRadius,"herb-"+(i+1)]),
    [world.locations.chest,world.locations.chest.interactionRadius,"chest"],
    [world.locations.spring,world.locations.spring.interactionRadius,"spring"],
    ...world.locations.enemies.map(p=>[p,p.interactionRadius,p.id])
  ];
  for (const [target,range,label] of targets) {
    const path=world.findPath(world.locations.spawn,target,range,world.playerRadius);
    assert.ok(path&&path.length>0,label+" should have a path");
    assert.deepEqual(path[0],world.locations.spawn,label+" path must begin at the exact player position");
    for(let i=1;i<path.length;i++){
      assert.equal(world.canTraverse(path[i-1],path[i],world.playerRadius),true,
        label+" edge "+(i-1)+" -> "+i+" must be executable by runtime movement");
      const moved=world.moveCircle(path[i-1].x,path[i-1].y,
        path[i].x-path[i-1].x,path[i].y-path[i-1].y,world.playerRadius);
      assert.ok(Math.hypot(moved.x-path[i].x,moved.y-path[i].y)<=1.5,
        label+" runtime movement must reach each waypoint");
    }
  }
});

test("pathfinder rejects invalid movement parameters instead of creating invalid grids", () => {
  const start=world.locations.spawn,target=world.locations.npc;
  assert.equal(world.findPath(start,target,10,world.playerRadius,0),null);
  assert.equal(world.findPath(start,target,-1,world.playerRadius,12),null);
  assert.equal(world.findPath(start,target,10,-1,12),null);
});

test("runtime rectangle uses the live enemy origin while scene geometry keeps the authored position",()=>{
  const config=world.defaultConfig();
  const enemy=config.locations.enemies[0],policy=config.collisionPolicies.find(p=>p.id===enemy.id);
  Object.assign(enemy,{x:235,y:315});
  Object.assign(policy,{shape:"rect",position:{x:235,y:315},anchorPoint:{x:-6,y:3},offset:{x:0,y:2},width:12,height:10});
  const runtime=world.createWorld(config);
  const live={id:enemy.id,x:235,y:345,alive:true};
  const options={objects:new Map([[enemy.id,live]])};
  assert.equal(runtime.isBlocked(235,322,1),true);
  assert.equal(runtime.isBlocked(235,322,1,options),false);
  assert.equal(runtime.isBlocked(235,352,1,options),true);
  assert.equal(runtime.isBlocked(235,352,1,{...options,ignoreId:enemy.id}),false);
  assert.equal(runtime.objectBlocksCircle(enemy.id,235,352,1,live),true);
  live.alive=false;
  assert.equal(runtime.isBlocked(235,352,1,options),false);
  assert.equal(runtime.isBlocked(235,322,1),true);
});


test("pathfinding uses the same live moving-object colliders as runtime movement",()=>{
  const config=world.defaultConfig();
  const columns=config.width/config.tileSize,rows=config.height/config.tileSize;
  config.map=Array.from({length:rows},(_,row)=>row===0||row===rows-1
    ?"T".repeat(columns)
    :"T"+"G".repeat(columns-2)+"T");
  config.rocks=[];
  config.trees=[];
  config.locations.spawn={x:120,y:288};
  config.locations.shrine={x:850,y:500};
  config.locations.chest={x:800,y:500};
  config.locations.spring={x:750,y:500};
  config.locations.npc={x:700,y:500};
  config.locations.herbs=[
    {id:"herb-1",x:650,y:500,interactionRadius:24},
    {id:"herb-2",x:620,y:500,interactionRadius:24},
    {id:"herb-3",x:590,y:500,interactionRadius:24}
  ];
  config.locations.enemies=[
    {id:"mist-fox",x:480,y:450,interactionRadius:88},
    {id:"stone-wolf",x:560,y:450,interactionRadius:88}
  ];
  const positions=new Map([
    ["shrine",config.locations.shrine],["chest",config.locations.chest],
    ["spring",config.locations.spring],["npc",config.locations.npc],
    ...config.locations.herbs.map(item=>[item.id,item]),
    ...config.locations.enemies.map(item=>[item.id,item]),
    ...config.locations.residents.map(item=>[item.id,item])
  ]);
  config.collisionPolicies=config.collisionPolicies.filter(policy=>positions.has(policy.id)).map(policy=>({
    ...policy,shape:"none",anchor:"center",position:{x:positions.get(policy.id).x,y:positions.get(policy.id).y},
    anchorPoint:{x:0,y:0},offset:{x:0,y:0},reason:"Open-world pathfinding fixture."
  }));
  const fox=config.collisionPolicies.find(policy=>policy.id==="mist-fox");
  Object.assign(fox,{shape:"rect",anchorPoint:{x:-20,y:-108},width:40,height:216});
  const runtime=world.createWorld(config);
  assert.deepEqual(runtime.validateMap(),[]);
  const start=config.locations.spawn,target={x:840,y:288};
  const movingFox={id:"mist-fox",x:480,y:288,alive:true};
  const collision={objects:new Map([["mist-fox",movingFox]])};

  const stalePath=runtime.findPath(start,target,10,runtime.playerRadius);
  assert.ok(stalePath&&stalePath.length>0,"static-only path should expose the regression fixture");
  assert.ok(stalePath.slice(1).some((point,index)=>
    !runtime.canTraverse(stalePath[index],point,runtime.playerRadius,1.5,collision)),
    "static-only planning must be shown to disagree with the live runtime collider");

  const livePath=runtime.findPath(start,target,10,runtime.playerRadius,12,collision);
  assert.ok(livePath&&livePath.length>0,"the live collider should be routable around");
  assert.ok(livePath.some(point=>point.y<=168||point.y>=408),
    "the route must detour around the currently moved rectangle, not its authored origin");
  for(let i=1;i<livePath.length;i++){
    assert.equal(runtime.canTraverse(livePath[i-1],livePath[i],runtime.playerRadius,1.5,collision),true,
      "every planned edge must be executable with the exact live object positions");
    const moved=runtime.moveCircle(livePath[i-1].x,livePath[i-1].y,
      livePath[i].x-livePath[i-1].x,livePath[i].y-livePath[i-1].y,
      runtime.playerRadius,collision);
    assert.ok(Math.hypot(moved.x-livePath[i].x,moved.y-livePath[i].y)<=1.5,
      "runtime movement must reach each live-collision waypoint");
  }
});


test("candidate worlds isolate edited dimensions and collision policies from the active world",()=>{
  const config=world.defaultConfig();
  config.width=1920;
  config.map=config.map.map((row,index)=>index===0||index===config.map.length-1?"T".repeat(40):row.slice(0,-1)+"G".repeat(10)+"T");
  const candidate=world.createWorld(config);
  assert.equal(candidate.width,1920);
  assert.equal(candidate.height,world.height);
  assert.equal(world.width,1440,"creating a candidate must not mutate the active game world");
  assert.notStrictEqual(candidate.map,world.map);
  assert.deepEqual(candidate.validateMap(),[]);
  assert.throws(()=>world.createWorld({...config,width:0}),/invalid world configuration/);
});


test("expanded eastern forest is reachable through a bridge and every route edge is executable",()=>{
  assert.equal(world.width,1440);
  assert.equal(world.height,864);
  const target={x:1320,y:760};
  const path=world.findPath(world.locations.spawn,target,28,world.playerRadius);
  assert.ok(path&&path.length>1,"eastern forest clearing must be reachable");
  assert.ok(path.some(point=>point.x>=1056&&point.x<=1152&&
    ((point.y>=336&&point.y<=432)||(point.y>=624&&point.y<=720))),
    "the route must cross one of the two authored river bridges");
  for(let i=1;i<path.length;i++){
    assert.equal(world.canTraverse(path[i-1],path[i],world.playerRadius),true);
    const moved=world.moveCircle(path[i-1].x,path[i-1].y,
      path[i].x-path[i-1].x,path[i].y-path[i-1].y,world.playerRadius);
    assert.ok(Math.hypot(moved.x-path[i].x,moved.y-path[i].y)<=1.5);
  }
});


test("the sealed eastern guardian is reachable through the two-bridge forest route",()=>{
  const target=world.locations.enemies.find(enemy=>enemy.id==="qingluan-warden");
  assert.ok(target,"the first chapter must include its eastern guardian encounter");
  const path=world.findPath(world.locations.spawn,target,target.interactionRadius,world.playerRadius);
  assert.ok(path&&path.length>1,"the boss clearing must be reachable from the starting valley");
  for(let i=1;i<path.length;i++){
    assert.equal(world.canTraverse(path[i-1],path[i],world.playerRadius),true);
    const moved=world.moveCircle(path[i-1].x,path[i-1].y,path[i].x-path[i-1].x,path[i].y-path[i-1].y,world.playerRadius);
    assert.ok(Math.hypot(moved.x-path[i].x,moved.y-path[i].y)<=1.5);
  }
});


test("older persisted editor worlds gain the new guardian without losing authored layout",()=>{
  const legacy=world.defaultConfig();
  legacy.locations.enemies=legacy.locations.enemies.filter(enemy=>enemy.id!=="qingluan-warden");
  legacy.collisionPolicies=legacy.collisionPolicies.filter(policy=>policy.id!=="qingluan-warden");
  legacy.map[5]=legacy.map[5].slice(0,8)+"P"+legacy.map[5].slice(9);
  const migrated=world.createWorld(legacy);
  const guardian=migrated.locations.enemies.find(enemy=>enemy.id==="qingluan-warden");
  const policy=migrated.collisionPolicies.find(item=>item.id==="qingluan-warden");
  assert.ok(guardian&&policy,"legacy scene migration must add both the enemy and its explicit policy");
  assert.deepEqual(policy.position,{x:guardian.x,y:guardian.y});
  assert.equal(migrated.map[5][8],"P","existing authored terrain must survive migration");
  assert.deepEqual(migrated.validateMap(),[]);
  assert.equal(legacy.locations.enemies.some(enemy=>enemy.id==="qingluan-warden"),false,
    "candidate migration must not mutate the source editor document");
});


test("spawn supports all eight runtime keyboard movement directions", () => {
  const spawn = world.locations.spawn;
  assert.equal(world.isBlocked(spawn.x, spawn.y, world.playerRadius), false, "spawn must be clear");
  for (const [dx, dy] of [[-1,0],[1,0],[0,-1],[0,1],[-1,-1],[1,-1],[-1,1],[1,1]]) {
    const stride = 168 * 0.016 / Math.hypot(dx, dy);
    const moved = world.moveCircle(spawn.x, spawn.y, dx * stride * 4, dy * stride * 4, world.playerRadius);
    assert.ok(Math.hypot(moved.x - spawn.x, moved.y - spawn.y) > 1,
      "spawn should permit direction " + dx + "," + dy + "; got " + JSON.stringify(moved));
    assert.equal(world.isBlocked(moved.x, moved.y, world.playerRadius), false,
      "runtime movement must end outside collision geometry");
  }
});
