import test from "node:test";
import assert from "node:assert/strict";
import {createRequire} from "node:module";
import {cloneWorldConfig,paintTile,updateCollision,moveObject,getObjectPosition,resizeWorld,validateWorldConfig,WORLD_CONFIG_SCHEMA} from "./editor-model.mjs";

const require=createRequire(import.meta.url);
const world=require("./world.js");
const defaults=()=>world.defaultConfig();

test("the shipped Qinglan Valley world is a valid editable scene",()=>{
  const config=defaults();
  assert.equal(config.schema_version,WORLD_CONFIG_SCHEMA);
  assert.deepEqual(validateWorldConfig(config),[]);
});

test("tile painting edits exactly one cell and rejects invalid coordinates or symbols",()=>{
  const config=defaults(),before=config.map[3][4];
  paintTile(config,3,4,"P");
  assert.equal(config.map[3][4],"P");
  assert.equal(config.map[3].length,30);
  assert.throws(()=>paintTile(config,-1,0,"G"),RangeError);
  assert.throws(()=>paintTile(config,0,0,"X"),/未知图块/);
  assert.equal(before,"G");
});

test("per-object collision profiles support circle, rectangle and explicit no-collision",()=>{
  const config=defaults();
  updateCollision(config,"rock-west-1",{shape:"circle",radius:31,anchor:"center",offset:{x:1,y:-2}});
  updateCollision(config,"shrine",{shape:"rect",width:104,height:52,anchor:"top-left",offset:{x:0,y:0}});
  updateCollision(config,"herb-1",{shape:"none",anchor:"center",offset:{x:0,y:0},reason:"采集物不阻挡角色，交互使用独立距离"});
  assert.deepEqual(validateWorldConfig(config),[]);
  assert.equal(config.collisionPolicies.find(x=>x.id==="rock-west-1").radius,31);
  assert.equal(config.collisionPolicies.find(x=>x.id==="shrine").width,104);
  assert.equal(config.collisionPolicies.find(x=>x.id==="herb-1").reason,"采集物不阻挡角色，交互使用独立距离");
});

test("resident dialogue markers share editable scene positions and explicit no-block policies",()=>{
  const config=defaults(),resident=config.locations.residents.find(item=>item.id==="resident-liuqing");
  assert.ok(resident,"the scene includes the herbalist resident");
  const moved=moveObject(config,resident.id,540,330);
  assert.deepEqual({x:resident.x,y:resident.y},{x:540,y:330});
  assert.deepEqual(moved.position,{x:540,y:330});
  assert.equal(config.collisionPolicies.find(item=>item.id===resident.id).shape,"none");
  assert.deepEqual(validateWorldConfig(config),[]);
});

test("validation catches open boundaries, unknown tiles and malformed collision values",()=>{
  const open=defaults();open.map[0]="T"+"G".repeat(open.map[0].length-2)+"T";
  assert.ok(validateWorldConfig(open).some(x=>x.includes("顶部")));
  const unknown=defaults();unknown.map[5]=unknown.map[5].slice(0,4)+"X"+unknown.map[5].slice(5);
  assert.ok(validateWorldConfig(unknown).some(x=>x.includes("未知图块")));
  const bad=defaults();bad.collisionPolicies.find(x=>x.id==="npc").radius=0;
  assert.ok(validateWorldConfig(bad).some(x=>x.includes("半径")));
});

test("validation catches missing policies and object/collider drift",()=>{
  const missing=defaults();missing.collisionPolicies=missing.collisionPolicies.filter(x=>x.id!=="npc");
  assert.ok(validateWorldConfig(missing).some(x=>x.includes("npc 缺少独立碰撞策略")));
  const drift=defaults();drift.collisionPolicies.find(x=>x.id==="rock-west-1").position.x+=10;
  assert.ok(validateWorldConfig(drift).some(x=>x.includes("位置与可见对象位置不一致")));
});

test("invalid edits cannot bypass reachability checks",()=>{
  const config=defaults();
  config.map=config.map.map((row,index)=>index===5?"T".repeat(config.map[0].length):row);
  const errors=validateWorldConfig(config);
  assert.ok(errors.some(x=>x.includes("无法到达")||x.includes("出生点")));
});

test("draft cloning prevents mutations from leaking into the runtime snapshot",()=>{
  const source=defaults(),draft=cloneWorldConfig(source);
  draft.map[1]="T"+"P".repeat(18)+"T";
  assert.notEqual(source.map[1],draft.map[1]);
});

test("moving a world object synchronizes its visible source and collider anchor",()=>{
  const config=defaults();
  moveObject(config,"npc",310,386);
  assert.deepEqual(getObjectPosition(config,"npc"),{x:310,y:386});
  assert.deepEqual(config.collisionPolicies.find(x=>x.id==="npc").position,{x:310,y:386});
  moveObject(config,"shrine",185,155);
  assert.deepEqual(getObjectPosition(config,"shrine"),{x:185,y:155});
  assert.deepEqual(config.collisionPolicies.find(x=>x.id==="shrine").position,{x:185,y:155});
  moveObject(config,"tree-trunk-0",80,100);
  assert.deepEqual(getObjectPosition(config,"tree-trunk-0"),{x:80,y:100});
  assert.deepEqual(config.collisionPolicies.find(x=>x.id==="tree-trunk-0").position,{x:80,y:100});
  assert.deepEqual(validateWorldConfig(config),[]);
});

test("object placement rejects unknown IDs and coordinates outside the world",()=>{
  const config=defaults();
  assert.throws(()=>moveObject(config,"missing-object",100,100),/找不到场景对象/);
  assert.throws(()=>moveObject(config,"npc",5000,100),RangeError);
});


test("local collision anchor point and offset both affect the collision footprint",()=>{
  const config=defaults(),policy=config.collisionPolicies.find(x=>x.id==="npc");
  assert.deepEqual(policy.anchorPoint,{x:0,y:0});
  updateCollision(config,"npc",{anchorPoint:{x:20,y:0},offset:{x:10,y:0}});
  assert.deepEqual(policy.anchorPoint,{x:20,y:0});
  assert.deepEqual(policy.offset,{x:10,y:0});
  assert.deepEqual(validateWorldConfig(config),[]);
});


test("resizing is immutable, preserves interior terrain and creates a closed larger boundary",()=>{
  const source=defaults();
  paintTile(source,5,5,"T");
  const expanded=resizeWorld(source,1920,1152);
  assert.equal(expanded.width,1920);
  assert.equal(expanded.height,1152);
  assert.equal(expanded.map.length,24);
  assert.equal(expanded.map[0].length,40);
  assert.ok(expanded.map.every(row=>row[0]==="T"&&row.at(-1)==="T"));
  assert.ok(/^T+$/.test(expanded.map[0])&&/^T+$/.test(expanded.map.at(-1)));
  assert.equal(expanded.map[5][5],"T","interior dense-forest tiles must survive resizing");
  assert.equal(expanded.map[5][35],"G","new interior space must be walkable grass");
  assert.equal(source.width,1440,"resizing must not mutate the source draft");
  assert.equal(source.height,864);
  assert.deepEqual(getObjectPosition(expanded,"npc"),getObjectPosition(source,"npc"),
    "resizing must not silently teleport scene objects");
  assert.deepEqual(validateWorldConfig(expanded),[]);
});

test("shrinking never teleports objects; out-of-bounds objects remain visible as validation errors",()=>{
  const source=defaults(),position=getObjectPosition(source,"rock-east-lake");
  const smaller=resizeWorld(source,960,576);
  assert.deepEqual(getObjectPosition(smaller,"rock-east-lake"),position);
  assert.ok(validateWorldConfig(smaller).some(error=>error.includes("超出地图")));
});

test("invalid map resize dimensions are rejected before allocating a map",()=>{
  const source=defaults();
  assert.throws(()=>resizeWorld(source,959,576),RangeError);
  assert.throws(()=>resizeWorld(source,1920,1152,7),RangeError);
  assert.throws(()=>resizeWorld(source,5000,576),RangeError);
});


test("resizing rejects malformed source map dimensions",()=>{
  const source=defaults();
  source.map.pop();
  assert.throws(()=>resizeWorld(source,1920,1152),/源地图行列/);
});
