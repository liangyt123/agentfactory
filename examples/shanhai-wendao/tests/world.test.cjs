const test = require("node:test");
const assert = require("node:assert/strict");
const world = require("../world.js");

test("map is rectangular, uses known tiles, and has closed borders", () => {
  assert.deepEqual(world.validateMap(), []);
  assert.equal(world.map.length * world.tileSize, world.height);
  assert.equal(world.map[0].length * world.tileSize, world.width);
});

test("circle collision respects water, rocks, trees, shrine, chest, spring and NPC", () => {
  assert.equal(world.isBlocked(550, 180, world.playerRadius), true, "water blocks the player's full radius");
  assert.equal(world.isBlocked(550, 205, world.playerRadius), false, "path immediately south of water remains walkable");
  assert.equal(world.isBlocked(125, 210, world.playerRadius), true, "rock blocks its full collision radius");
  assert.equal(world.isBlocked(300, 106, world.playerRadius), true, "tree trunk blocks movement");
  assert.equal(world.isBlocked(180, 160, world.playerRadius), true, "shrine footprint blocks movement");
  assert.equal(world.isBlocked(260, 237, world.playerRadius), true, "chest blocks movement");
  assert.equal(world.isBlocked(795, 171, world.playerRadius), true, "spring basin blocks movement");
  assert.equal(world.isBlocked(300, 391, world.playerRadius), true, "NPC blocks direct overlap");
});

test("movement slides along obstacles and cannot tunnel through water", () => {
  const water = world.moveCircle(550, 220, 0, -100, world.playerRadius);
  assert.ok(water.y >= 202, "player radius must remain outside the water tile");
  assert.ok(water.y < 220, "player should still move up to the shoreline");
  const trunk=world.colliders.find(c=>c.id==="tree-trunk-2");
  const edge=trunk.y+trunk.r+world.playerRadius;
  const startY=edge+18;
  assert.equal(world.isBlocked(trunk.x,startY,world.playerRadius),false);
  const tree=world.moveCircle(trunk.x,startY,0,-80,world.playerRadius);
  assert.ok(tree.y>=edge-1e-6,"player should stop before the tree trunk");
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
  assert.equal(policies.get("shrine").shape,"rect");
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

 test("pathfinding remains available beside a tree collision boundary",()=>{
  const trunk=world.colliders.find(c=>c.id==="tree-trunk-2");
  const start={x:trunk.x,y:trunk.y+trunk.r+world.playerRadius+0.5};
  assert.equal(world.isBlocked(start.x,start.y,world.playerRadius),false,"test must start outside the actual trunk footprint");
  const pathAroundTree=world.findPath(start,{x:550,y:210},8,world.playerRadius);
  assert.ok(pathAroundTree&&pathAroundTree.length>0,"a valid position next to a tree must still be routable");
 });

test("invalid coordinates and map boundaries are blocked", () => {
  assert.equal(world.isBlocked(NaN,100,world.playerRadius),true);
  assert.equal(world.isBlocked(-1,100,world.playerRadius),true);
  assert.equal(world.isBlocked(960,300,world.playerRadius),true);
  assert.equal(world.isBlocked(550,160,0),true,"solid water tile blocks even a point");
});

test("generated image alpha masks are authoritative runtime colliders",()=>{
  const previous=globalThis.ShGameCollisionData;
  const modulePath=require.resolve("../world.js");
  try{
    globalThis.ShGameCollisionData={
      schema_version:1,
      generator_version:"test",
      assets:{
        "sprite-test":{
          id:"sprite-test",width:2,height:2,collision_mode:"mask",
          anchor:{x:0,y:0},offset:{x:0,y:0},mask_bits:Buffer.from([1]).toString("base64")
        }
      },
      instances:[{id:"sprite-at-400-300",asset_id:"sprite-test",x:400,y:300,scale:1}]
    };
    delete require.cache[modulePath];
    const withSprite=require("../world.js");
    assert.deepEqual(withSprite.validateAssetCollisionData(),[]);
    assert.equal(withSprite.isBlocked(400.5,300.5,0.1),true,"opaque source pixel must block");
    assert.equal(withSprite.isBlocked(401.5,300.5,0.1),false,"transparent neighboring pixel must remain walkable");
    assert.equal(withSprite.isBlocked(401.5,301.5,0.1),false,"transparent concave area must remain walkable");
  }finally{
    if(previous===undefined)delete globalThis.ShGameCollisionData;
    else globalThis.ShGameCollisionData=previous;
    delete require.cache[modulePath];
    require("../world.js");
  }
});

test("generated alpha mask with an invalid byte length is rejected before runtime",()=>{
  const previous=globalThis.ShGameCollisionData;
  const modulePath=require.resolve("../world.js");
  try{
    globalThis.ShGameCollisionData={
      schema_version:1,assets:{"broken":{width:4,height:4,collision_mode:"mask",anchor:{x:0,y:0},offset:{x:0,y:0},mask_bits:Buffer.from([1]).toString("base64")}},
      instances:[{id:"broken-instance",asset_id:"broken",x:400,y:300,scale:1}]
    };
    delete require.cache[modulePath];
    const withBrokenMask=require("../world.js");
    assert.match(withBrokenMask.validateAssetCollisionData().join("\n"),/truncated or oversized alpha mask/);
    assert.equal(withBrokenMask.isBlocked(400.5,300.5,0.1),false,"invalid generated data must not be treated as a valid collider");
  }finally{
    if(previous===undefined)delete globalThis.ShGameCollisionData;
    else globalThis.ShGameCollisionData=previous;
    delete require.cache[modulePath];
    require("../world.js");
  }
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
  const {readFileSync}=require("node:fs"),{runInNewContext}=require("node:vm");
  const sandbox={localStorage:{getItem:()=>JSON.stringify(config)}};
  runInNewContext(readFileSync(require.resolve("../world.js"),"utf8"),sandbox);
  const runtime=sandbox.ShGameWorld;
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
