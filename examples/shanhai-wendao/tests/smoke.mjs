import { chromium } from "playwright";
import assert from "node:assert/strict";
import fs from "node:fs";
import http from "node:http";
import path from "node:path";
import { fileURLToPath } from "node:url";
import world from "../world.js";
import { advanceSimulation, waitForSnapshot } from "./browser-harness.mjs";
import { enemyAttackProfile } from "../combat-model.mjs";

const sourceRoot=path.resolve(path.dirname(fileURLToPath(import.meta.url)),"..");
const root=path.resolve(process.env.SHANHAI_BROWSER_ROOT||sourceRoot);
const artifacts=path.join(sourceRoot,"artifacts");
const types={".html":"text/html",".js":"text/javascript",".mjs":"text/javascript",".json":"application/json",".png":"image/png",".css":"text/css",".svg":"image/svg+xml"};
const server=http.createServer((req,res)=>{
  const pathname=decodeURIComponent(new URL(req.url,"http://localhost").pathname);
  const target=path.resolve(root,pathname==="/"?"index.html":"."+pathname);
  if(!target.startsWith(root+path.sep)&&target!==root){res.writeHead(403);res.end("forbidden");return;}
  if(!fs.existsSync(target)||fs.statSync(target).isDirectory()){res.writeHead(404);res.end("not found");return;}
  res.writeHead(200,{"content-type":types[path.extname(target)]||"application/octet-stream"});
  fs.createReadStream(target).pipe(res);
});
const listen=()=>new Promise(resolve=>server.listen(0,"127.0.0.1",()=>resolve(server.address().port)));
const distance=(a,b)=>Math.hypot(a.x-b.x,a.y-b.y);
const snapshot=page=>page.evaluate(()=>window.__GAME_TEST__?.snapshot());
async function beginViaMenus(page){
  await page.getByRole("button",{name:"开始游戏"}).click();
  await page.locator('[data-hero="hanli"]').click();
  await page.getByRole("button",{name:/下一步：灵根/}).click();
  await page.locator('[data-root="fire"]').click();
  await page.getByRole("button",{name:/踏入青岚谷/}).click();
}
function findClearDiagonalTarget(state){
  const collision={objects:new Map(state.enemies.map(enemy=>[enemy.id,enemy]))};
  const candidates=[];
  for(let y=128;y<world.height-128;y+=64)for(let x=128;x<world.width-128;x+=64){
    const point={x,y};
    if(distance(point,state.player)>720||world.isBlocked(x,y,world.playerRadius,collision))continue;
    if(state.enemies.some(enemy=>enemy.alive&&!enemy.dormant&&distance(point,enemy)<232))continue;
    // Leave room for the navigation tolerance, the left/return probe and
    // the diagonal probe. A clear diagonal alone says nothing about the
    // horizontal segment, where a collider can invalidate the speed sample.
    const probeRadius=world.playerRadius+12;
    const clear=[[-72,0],[-52,-52]].every(([dx,dy])=>{
      const moved=world.moveCircle(x,y,dx,dy,probeRadius,collision);
      return distance(moved,{x:x+dx,y:y+dy})<.01;
    });
    if(clear)candidates.push({point,distance:distance(point,state.player)});
  }
  candidates.sort((a,b)=>a.distance-b.distance);
  for(const candidate of candidates){
    const path=world.findPath(state.player,candidate.point,12,world.playerRadius,12,collision);
    if(path?.length)return candidate.point;
  }
  return null;
}

async function tapToward(page,from,to,failedDirections,simulationTime,collision){
  // A continuous path edge may need a cardinal tap to clear a corner. Score
  // the actual eight keyboard directions with the runtime movement resolver.
  let best;
  for(const [dx,dy] of [[-1,0],[1,0],[0,-1],[0,1],[-1,-1],[1,-1],[-1,1],[1,1]]){
    const direction=dx+","+dy;
    if(failedDirections.has(direction))continue;
    const stride=168*.016/Math.hypot(dx,dy);
    let point=from;
    for(let frames=1;frames<=4;frames++){
      point=world.moveCircle(point.x,point.y,dx*stride,dy*stride,world.playerRadius,collision);
      if(distance(point,from)<.5)continue;
      const remaining=distance(point,to);
      if(!best||remaining<best.remaining)best={dx,dy,frames,remaining,direction};
    }
  }
  assert.ok(best,"no keyboard direction toward "+JSON.stringify(to)+" from "+JSON.stringify({x:from.x,y:from.y})+" after "+[...failedDirections].join(";"));
  const keys=[];
  if(best.dx)keys.push(best.dx>0?"d":"a");
  if(best.dy)keys.push(best.dy>0?"s":"w");
  for(const key of keys)await page.keyboard.down(key);
  const inputState=await snapshot(page);
  const expected={right:best.dx>0, left:best.dx<0, down:best.dy>0, up:best.dy<0};
  assert.ok(Object.entries(expected).every(([key,value])=>!value||inputState.input?.[key]),
    "real keydown was not reflected in game input state: "+JSON.stringify({keys,input:inputState.input,mode:inputState.mode}));
  let after=inputState;
  // Advance one browser frame at a time while the real key remains held. This
  // avoids assuming that a 16ms clock increment always crosses a RAF boundary.
  // Keep the browser's real RAF loop running during physical input. Mixing
  // runFor() with long async path planning can leave a paused page clock with
  // no pending RAF callback, even though keydown is correctly delivered.
  for(let frame=0;frame<best.frames+3;frame++){
    await page.waitForTimeout(16);
    after=await snapshot(page);
    if(distance(from,after.player)>.01)break;
  }
  for(const key of keys)await page.keyboard.up(key);
  if(distance(from,after.player)<=.01){
    const diagnostics={direction:best.direction,keys,input:after.input,mode:after.mode,
      gameTimeBefore:simulationTime,gameTimeAfter:after.gameTime,from,to,after:after.player,
      expectedFrames:best.frames};
    throw new Error("runtime did not move for a valid collision-resolved keyboard direction: "+JSON.stringify(diagnostics));
  }
  return best.direction;
}

async function walkTo(page,targetOrReader,range=20,timeout=30000){
  // Navigation is the acceptance test: use the real browser clock and real RAF
  // scheduling rather than freezing time and manually advancing callbacks.
  await page.clock.resume();
  return walkWithControlledClock(page,targetOrReader,range,timeout);
}

async function walkWithControlledClock(page,targetOrReader,range,timeout){
  const deadline=Date.now()+timeout;
  const failedDirections=new Set();
  let lastPath=[],history=[];
  while(Date.now()<deadline){
    const state=await snapshot(page);
    assert.ok(state&&state.mode==="exploration","player must be in exploration mode while walking");
    const target=typeof targetOrReader==="function"?targetOrReader(state):targetOrReader;
    const position=state.player;
    if(distance(position,target)<=range)return state;
    const liveObjects=new Map(state.enemies.map(enemy=>[enemy.id,enemy]));
    const collision={objects:liveObjects};
    const path=world.findPath(position,target,range,world.playerRadius,12,collision);
    assert.ok(path&&path.length>0,"no collision-safe map path to "+JSON.stringify(target));
    lastPath=path.slice(0,6);history.push({x:position.x,y:position.y});if(history.length>12)history.shift();
    let waypoint=path[Math.min(1,path.length-1)];
    // Skip a nearly reached grid point only when the direct next leg is clear.
    // Otherwise tiny keyboard taps can oscillate across that grid point.
    if(path.length>2&&distance(position,waypoint)<8&&
      world.canTraverse(position,path[2],world.playerRadius,1.5,collision)){
      waypoint=path[2];
    }
    const direction=await tapToward(page,position,waypoint,failedDirections,state.gameTime,collision);
    const after=await snapshot(page);
    if(distance(position,after.player)<1e-6)failedDirections.add(direction);
    else failedDirections.clear();
  }
  const finalState=await snapshot(page);throw new Error("timed out walking to "+JSON.stringify(typeof targetOrReader==="function"?"moving target":targetOrReader)+"; player="+JSON.stringify(finalState?.player)+"; failed directions="+[...failedDirections]+"; recent="+JSON.stringify(history)+"; path="+JSON.stringify(lastPath));
}

async function holdKey(page,key,duration=500){
  await page.keyboard.down(key);
  await page.waitForTimeout(duration);
  await page.keyboard.up(key);
}

fs.mkdirSync(artifacts,{recursive:true});
const browser=await chromium.launch({headless:true});
let context,page,traceStarted=false;
const errors=[];
try{
  const port=await listen();
  context=await browser.newContext({viewport:{width:1440,height:1000},hasTouch:true});
  await context.tracing.start({screenshots:true,snapshots:true,sources:true});
  traceStarted=true;
  page=await context.newPage();
  page.setDefaultTimeout(15000);
  await page.clock.install();
  await page.addInitScript(()=>{
    const proto=CanvasRenderingContext2D.prototype;
    const {clearRect,fill,drawImage}=proto;
    const pose=window.playerPose={sword:null,body:null,bodyFrames:[],monsters:{},effects:{}};
    proto.clearRect=function(...args){
      if(this.canvas.id==="game"){pose.sword=null;pose.body=null;}
      return clearRect.apply(this,args);
    };
    proto.fill=function(...args){
      if(this.canvas.id==="game"&&this.fillStyle==="#e6ead9"){
        const transform=this.getTransform?.();
        if(transform)pose.sword=Math.atan2(transform.b,transform.a);
      }
      return fill.apply(this,args);
    };
    proto.drawImage=function(image,...args){
      if(this.canvas.id==="game"&&image.src?.endsWith("/player-8way-2frame.png")){
        const transform=this.getTransform?.();
        pose.body={c:transform?.c??1,d:transform?.d??0,frame:[args[0],args[1]]};
        pose.bodyFrames.push([args[0],args[1]]);
        if(pose.bodyFrames.length>160)pose.bodyFrames.shift();
      }
      if(this.canvas.id==="game"&&(image.src?.endsWith("/monster-mist-fox-8way.svg")||image.src?.endsWith("/monster-stone-wolf-8way.svg"))){
        const id=image.src.split("/").pop();
        const frames=pose.monsters[id]||(pose.monsters[id]=[]);
        frames.push([args[0],args[1]]);
        if(frames.length>160)frames.shift();
      }
      if(this.canvas.id==="game"&&image.src?.includes("/assets/vfx/")){
        const effect=image.src.split("/").pop();
        pose.effects[effect]=(pose.effects[effect]||0)+1;
      }
      return drawImage.call(this,image,...args);
    };
  });
  page.on("pageerror",error=>errors.push(error.message));
  page.on("console",message=>{if(message.type()==="error")errors.push(message.text());});
  await page.goto("http://127.0.0.1:"+port+"/?test=1");
  await page.getByRole("button",{name:"开始游戏"}).waitFor({state:"visible"});
  await page.waitForFunction(()=>window.__GAME_TEST__?.snapshot().sceneAssetsReady);
  let state=await snapshot(page);
  assert.equal(state.mode,"title","game must start in title mode");
  assert.deepEqual(state.techniques,{learned:["fire-talisman"],active:"fire-talisman"},"new characters must start with the basic fire technique");
  assert.deepEqual(state.techniqueStats,{defense:0,maxMp:0},"unlearned passive techniques must not affect derived stats");
  assert.deepEqual(state.meditation,{cooldown:0,sessions:0},"new characters must start with a ready cultivation practice");
  assert.deepEqual(state.guardianQuest,{accepted:false,completed:false,objectives:{"guardian-defeated":false}},"the final guardian quest must start locked");
  for(const enemy of state.enemies)assert.equal(typeof enemy.dormant,"boolean",enemy.id+" must expose an explicit dormant state");
  assert.equal(state.enemies.find(enemy=>enemy.id==="mist-fox").dormant,false,"ordinary enemies must start active");
  assert.equal(state.enemies.find(enemy=>enemy.id==="stone-wolf").dormant,false,"ordinary enemies must start active");
  const sealedGuardian=state.enemies.find(enemy=>enemy.id==="qingluan-warden");
  assert.equal(sealedGuardian.alive,true);
  assert.equal(sealedGuardian.dormant,true,"the guardian must remain sealed until the quest chain is completed");
  await page.screenshot({path:path.join(artifacts,"01-title-desktop.png"),fullPage:true});

  await beginViaMenus(page);
  await page.waitForFunction(()=>window.__GAME_TEST__?.snapshot().mode==="exploration");
  const initialSpawn=await snapshot(page);
  assert.equal(state.enemyTelegraphs.find(enemy=>enemy.id==="stone-wolf")?.pattern,"strike",
    "Stone Wolf must begin with its close-range strike pattern before combat advances");
  assert.equal(initialSpawn.player.x,world.locations.spawn.x,"new game must begin at the configured spawn x coordinate");
  assert.equal(initialSpawn.player.y,world.locations.spawn.y,"new game must begin at the configured spawn y coordinate");
  await page.waitForFunction(()=>{const s=window.__GAME_TEST__?.snapshot();return s?.playerSpriteReady===true&&s?.npcSpriteReady===true&&s?.foxSpriteReady===true&&s?.wolfSpriteReady===true&&s?.slashVfxReady===true&&s?.fireVfxReady===true&&s?.treeObjectReady===true&&s?.rockObjectReady===true&&s?.shrineObjectReady===true&&s?.springObjectReady===true&&s?.chestObjectReady===true&&s?.chestOpenObjectReady===true&&s?.herbObjectReady===true;},{timeout:5000});
  state=await snapshot(page);
  assert.equal(state.playerSpriteReady,true,"original player sprite must load before gameplay");
  assert.equal(state.npcSpriteReady,true,"original Xuanqing NPC sprite must load before gameplay");
  assert.equal(state.foxSpriteReady,true,"original Mist Fox sprite must load before gameplay");
  assert.equal(state.wolfSpriteReady,true,"original Stone Wolf sprite must load before gameplay");
  assert.equal(state.slashVfxReady,true,"original sword VFX must load before gameplay");
  assert.equal(state.fireVfxReady,true,"original fire VFX must load before gameplay");
  for(const key of ["treeObjectReady","rockObjectReady","shrineObjectReady","springObjectReady","chestObjectReady","chestOpenObjectReady","herbObjectReady"])assert.equal(state[key],true,`original environment object ${key} must load before gameplay`);
  assert.equal(state.mode,"exploration");
  assert.deepEqual(state.inventory.equipment,{weapon:"bamboo-sword",armor:"training-robe",accessory:null});
  assert.equal(state.combatStats.attack,46,"the equipped starter sword must affect physical damage");
  assert.equal(state.combatStats.defense,2,"the equipped starter robe must reduce incoming damage");
  assert.equal(state.inventory.items.find(item=>item.id==="recovery-pill").count,1);

  // Inventory filters and sort controls must change the visible list without
  // changing saved stacks or equipped items.
  const inventorySnapshot=structuredClone(state.inventory);
  const hud=page.getByRole("navigation",{name:"修行功能"});
  const character=page.getByRole("region",{name:"人物信息"});
  assert.match(await character.textContent(),/林砚.*炼气一层/s);
  assert.equal(await character.locator("#hpText").textContent(),"100 / 100");
  assert.equal(await character.locator("#xpText").textContent(),"0 / 100");
  assert.equal(await page.locator("#minimap").isVisible(),true);
  assert.equal(await page.locator("#calendarText").textContent(),"1 年 1 月 1 日");
  assert.equal(await page.locator("#lifespanText").textContent(),"16 / 100 岁");
  assert.equal(await page.locator("#inventoryPanel").isVisible(),false);
  for(const [label,selector,content] of [
    ["法术","#spellPanel",/火符术.*灵力 18 · 灵气 8/s],
    ["功法","#techniquePanel",/灵盾诀/],
    ["法宝","#equipmentPanel",/青竹剑/],
    ["设置","#settingsPanel",/显示碰撞轮廓/]
  ]){
    await hud.getByRole("button",{name:label,exact:true}).click();
    const panel=page.locator(selector);
    assert.equal(await panel.isVisible(),true);
    assert.match(await panel.textContent(),content);
    await panel.getByRole("button",{name:"关闭"+label,exact:true}).click();
  }
  const bag=page.locator("#inventoryPanel");
  const openBag=()=>hud.getByRole("button",{name:"储物袋",exact:true}).click();
  const closeBag=()=>bag.getByRole("button",{name:"关闭储物袋"}).click();
  async function equip(id){
    await openBag();
    await bag.locator('[data-item-action=equip][data-item-id="'+id+'"]').click();
    await closeBag();
  }
  await openBag();
  const inventoryRows=()=>page.locator("#inventoryItems .inventory-entry");
  assert.equal(await page.locator("#inventoryCount").textContent(),"3 / 3 件");
  await page.locator('[data-inventory-filter="equipment"]').click();
  assert.equal(await inventoryRows().count(),2);
  assert.equal(await page.locator('[data-inventory-filter="equipment"]').getAttribute("aria-pressed"),"true");
  await page.locator("#inventorySort").selectOption("name");
  const namedEquipment=await inventoryRows().evaluateAll(rows=>rows.map(row=>row.dataset.itemId));
  assert.deepEqual(namedEquipment,["training-robe","bamboo-sword"]);
  await page.locator('[data-inventory-filter="consumable"]').click();
  assert.deepEqual(await inventoryRows().evaluateAll(rows=>rows.map(row=>row.dataset.itemId)),["recovery-pill"]);
  await page.locator('[data-inventory-filter="material"]').click();
  assert.equal(await inventoryRows().count(),0);
  assert.match(await page.locator("#inventoryItems").textContent(),/没有符合筛选条件/);
  assert.deepEqual((await snapshot(page)).inventory,inventorySnapshot,"view controls must not mutate inventory state");
  await page.locator('[data-inventory-filter="all"]').click();
  await page.locator("#inventorySort").selectOption("default");
  assert.deepEqual(await inventoryRows().evaluateAll(rows=>rows.map(row=>row.dataset.itemId)),["recovery-pill","bamboo-sword","training-robe"]);
  assert.match(await page.locator('#inventoryItems .inventory-entry[data-item-id="bamboo-sword"]').textContent(),/攻击 \+8/,"equipment details must show derived stat bonuses");

  await closeBag();

  // The test hook is strictly observational: no teleport, setters or direct
  // state mutation helpers may be exposed to manufacture a passing playthrough.
  assert.deepEqual(await page.evaluate(()=>Object.keys(window.__GAME_TEST__||{}).sort()),["snapshot"],
    "test hook must expose read-only snapshots only");
  await page.locator("#game").focus();
  assert.equal(await page.evaluate(()=>document.activeElement?.id),"game","game canvas must receive keyboard focus");
  await page.clock.pauseAt(new Date(await page.evaluate(()=>Date.now()+1000)));
  await advanceSimulation(page,1000);
  state=await snapshot(page);
  assert.equal(state.player.moving,false,"an idle player must not retain a walking animation state");
  const idleMonsterFrames=await page.evaluate(()=>{
    return Object.fromEntries(Object.entries(window.playerPose.monsters).map(([id,frames])=>{
      return [id,Array.from(new Set(frames.map(frame=>frame.join(","))))];
    }));
  });
  // A creature may be walking while pursuing the player. Validate actual
  // canvas samples against the sheet, then validate each actor's selected
  // frame against its authoritative movement state.
  const validSheetCells=new Set(Array.from({length:16},(_,index)=>[(index%4)*64,Math.floor(index/4)*64].join(",")));
  for(const id of ["monster-mist-fox-8way.svg","monster-stone-wolf-8way.svg"]){
    const observed=idleMonsterFrames[id]||[];
    assert.ok(observed.length>0,id+" must render at least one observable sprite frame");
    assert.ok(observed.every(frame=>validSheetCells.has(frame)),id+" must render only valid 4x4 sprite-sheet cells; observed "+observed.join(" | "));
  }
  for(const enemy of state.enemies){
    assert.ok(Number.isInteger(enemy.spriteFrame)&&enemy.spriteFrame>=0&&enemy.spriteFrame<16,enemy.id+" must select a valid sprite-sheet frame");
    if(!enemy.moving)assert.equal(enemy.spriteFrame%2,0,enemy.id+" must select an idle frame while stationary");
    // A moving creature alternates between its idle and walk cells; the
    // current animation phase may legitimately be either parity.
  }
  // Move by normal keyboard/path navigation to a roomy patch of ground.
  // The spring interaction point sits beside decorative collision geometry;
  // an animation test must not accidentally start with its diagonal vector
  // pressed into that collider.
  const diagonalTarget=findClearDiagonalTarget(await snapshot(page));
  assert.ok(diagonalTarget,"the map must contain reachable terrain with an unobstructed up-left movement segment");
  await walkTo(page,diagonalTarget,12,45000);
  // walkTo owns and resumes its controlled clock; restore the paused clock
  // before measuring fixed-duration keyboard input below.
  await page.clock.pauseAt(new Date(await page.evaluate(()=>Date.now()+1000)));
  const diagonalStartState=await snapshot(page);
  const diagonalStart=diagonalStartState.player;
  // Move left into clear space, then return right. The NPC stands to the
  // player's east, so testing eastward travel first would mix movement speed
  // with a legitimate NPC collider.
  await page.keyboard.down("ArrowLeft");
  await advanceSimulation(page,350);
  const cardinalEndState=await snapshot(page);
  const cardinalEnd=cardinalEndState.player;
  await page.keyboard.up("ArrowLeft");
  const cardinalDistance=diagonalStart.x-cardinalEnd.x;
  const cardinalElapsed=cardinalEndState.gameTime-diagonalStartState.gameTime;
  const cardinalSpeed=cardinalDistance/cardinalElapsed;
  assert.ok(cardinalDistance>30&&cardinalDistance<80,"cardinal keyboard movement must advance at the configured speed; distance="+cardinalDistance+"; elapsed="+cardinalElapsed+"; start="+JSON.stringify(diagonalStart)+"; end="+JSON.stringify(cardinalEnd));
  await page.keyboard.down("ArrowRight");
  await advanceSimulation(page,350);
  await page.keyboard.up("ArrowRight");
  const returned=await snapshot(page);
  assert.ok(Math.abs(returned.player.x-diagonalStart.x)<12,"opposite cardinal input must return near the original position");
  await page.evaluate(()=>{window.playerPose.bodyFrames.length=0;});
  const animationFrameStart=0;
  await page.keyboard.down("ArrowLeft");
  await page.keyboard.down("ArrowUp");
  await advanceSimulation(page,350);
  const diagonalDuring=await snapshot(page);
  await page.keyboard.up("ArrowLeft");await page.keyboard.up("ArrowUp");
  assert.deepEqual(diagonalDuring.input,{right:false,down:false,left:true,up:true},"both real diagonal keyboard inputs must reach the game");
  const diagonalEnd=diagonalDuring.player;
  assert.equal(diagonalEnd.facing,"up-left","diagonal input must select its own eight-way facing");
  assert.equal(diagonalEnd.moving,true,"a moving player must expose an active movement animation state");
  assert.equal(diagonalEnd.motionState,"moving","the player motion FSM must reflect collision-resolved displacement");
  const walkingFrames=await page.evaluate(start=>window.playerPose.bodyFrames.slice(start).map(frame=>frame.join(",")),animationFrameStart);
  assert.ok(walkingFrames.includes("128,128")&&walkingFrames.includes("192,128"),
    "the up-left walking cycle must alternate both directional sprite frames; samples="+JSON.stringify(walkingFrames)+"; start="+JSON.stringify(diagonalStart)+"; end="+JSON.stringify(diagonalEnd)+"; gameTime="+diagonalStartState.gameTime+"→"+diagonalDuring.gameTime);
  await advanceSimulation(page,32);
  const stopped=await snapshot(page);
  assert.equal(stopped.player.moving,false,"releasing movement must return the player to idle");
  let idleBody=await page.evaluate(()=>window.playerPose.body);
  for(let frame=0;frame<8&&!idleBody;frame++){
    await advanceSimulation(page,16);
    idleBody=await page.evaluate(()=>window.playerPose.body);
  }
  assert.ok(idleBody,"idle player sprite must be visible within one invulnerability blink cycle");
  assert.deepEqual(idleBody.frame,[128,128],
    "the idle pose must always use the idle frame, independent of the last walk-cycle phase");
  assert.ok(diagonalEnd.x<returned.player.x&&diagonalEnd.y<returned.player.y,"diagonal input must move on both world axes");
  const diagonalDistance=distance(diagonalEnd,returned.player);
  const diagonalElapsed=diagonalDuring.gameTime-returned.gameTime;
  const diagonalSpeed=diagonalDistance/diagonalElapsed;
  assert.ok(Math.abs(diagonalSpeed-cardinalSpeed)<cardinalSpeed*.12,
    `diagonal and cardinal world speed must match (cardinal=${cardinalSpeed.toFixed(2)}, diagonal=${diagonalSpeed.toFixed(2)}, elapsed=${cardinalElapsed.toFixed(3)}/${diagonalElapsed.toFixed(3)} game seconds)`);

  const readPose=()=>page.evaluate(()=>window.playerPose);
  const readVisiblePose=async()=>{
    let pose=await readPose();
    // Damage invulnerability intentionally skips alternate actor paints. A
    // pose assertion must inspect a visible complete frame, not the blink gap.
    for(let frame=0;frame<8&&!pose.body;frame++){
      await advanceSimulation(page,16);
      pose=await readPose();
    }
    assert.ok(pose.body,"player pose must be visible within one invulnerability blink cycle; pose="+JSON.stringify(pose)+"; game="+JSON.stringify(await snapshot(page)));
    return pose;
  };
  assert.equal((await readPose()).sword,null,"walking has no drawn sword");
  await page.keyboard.press("j");
  await advanceSimulation(page,48);
  // Canvas clear and actor paint are separate operations in one RAF. Sample
  // after a complete paint boundary, never between clearRect and drawImage.
  await advanceSimulation(page,16);
  const windup=await readVisiblePose();
  assert.ok(await page.evaluate(()=>window.playerPose.effects["sword-crescent.svg"]>0),
    "a real sword input must draw the crescent effect");
  assert.ok(Math.abs(windup.body.d-.93)<1e-6,"attack uses a visibly different body pose");
  assert.deepEqual(windup.body.frame,[128,128],"attack begins using the up-left sprite");
  assert.ok(Number.isFinite(windup.sword),"the sword must render on the canvas");
  await page.keyboard.down("ArrowRight");
  await advanceSimulation(page,96);
  await page.keyboard.up("ArrowRight");
  const swing=await readVisiblePose();
  assert.equal((await snapshot(page)).player.facing,"right");
  assert.deepEqual(swing.body.frame,windup.body.frame,"an active swing holds its original direction");
  assert.ok(Number.isFinite(swing.sword)&&Math.abs(swing.sword-windup.sword)>.5,"blade angle advances during the swing");
  await page.screenshot({path:path.join(artifacts,"blade-swing.png")});
  await advanceSimulation(page,192);
  const armed=await readVisiblePose();
  assert.equal((await snapshot(page)).player.attack,0);
  assert.deepEqual(armed.body.frame,[0,64],"ready stance follows the current direction after the swing");
  assert.ok(Number.isFinite(armed.sword),"ready stance stays armed");
  await advanceSimulation(page,650);
  // Invulnerability deliberately blinks the player by skipping every other
  // actor paint. Sample complete RAF frames until the visible half-cycle.
  let relaxed=await readPose();
  for(let frame=0;frame<8&&!relaxed.body;frame++){
    await advanceSimulation(page,16);
    relaxed=await readPose();
  }
  assert.equal(relaxed.sword,null,"sword clears when the ready stance expires");
  assert.ok(relaxed.body,"the player sprite must be painted on a visible invulnerability frame; pose="+JSON.stringify(relaxed)+"; game="+JSON.stringify(await snapshot(page)));
  assert.equal(relaxed.body.d,1,"player returns to the exploration pose");
  await page.clock.resume();
  const beforeSnapshotMutation=await snapshot(page);
  await page.evaluate(()=>{
    const copy=window.__GAME_TEST__.snapshot();
    copy.player.x=-9999;
    copy.player.y=-9999;
    copy.quest.accepted=true;
    if(copy.herbs[0])copy.herbs[0].x=-9999;
  });
  const afterSnapshotMutation=await snapshot(page);
  assert.deepEqual(
    {x:afterSnapshotMutation.player.x,y:afterSnapshotMutation.player.y,accepted:afterSnapshotMutation.quest.accepted},
    {x:beforeSnapshotMutation.player.x,y:beforeSnapshotMutation.player.y,accepted:beforeSnapshotMutation.quest.accepted},
    "mutating a returned snapshot must not mutate live game state"
  );

  // Pause must freeze simulation and block movement; resume returns to exploration.
  await page.keyboard.press("Escape");
  assert.equal((await snapshot(page)).mode,"paused");
  const pausedPosition=(await snapshot(page)).player;
  await holdKey(page,"w",350);
  state=await snapshot(page);
  assert.equal(state.mode,"paused");
  assert.deepEqual({x:state.player.x,y:state.player.y},{x:pausedPosition.x,y:pausedPosition.y});
  await page.keyboard.press("Escape");
  assert.equal((await snapshot(page)).mode,"exploration");

  // Real keyboard movement must stop at a tree trunk and at the water shoreline.
  const pine=world.colliders.find(collider=>collider.id==="tree-trunk-2");
  const clearance=pine.r+world.playerRadius;
  const pineApproach=await walkTo(page,{x:pine.x,y:pine.y+clearance+14},6,30000);
  await holdKey(page,"w",550);
  state=await snapshot(page);
  const lateralDistance=Math.abs(state.player.x-pine.x);
  assert.ok(lateralDistance<clearance,"the probe must approach the trunk rather than pass beside it");
  const contactY=pine.y+Math.sqrt(clearance**2-lateralDistance**2);
  assert.ok(state.player.y>=contactY-.01&&state.player.y<contactY+7,
    "keyboard movement must stop within one simulation step of the trunk footprint");
  assert.ok(state.player.y<pineApproach.player.y-3,"the player must be able to approach the trunk");
  await walkTo(page,{x:550,y:210},8,30000);
  await holdKey(page,"w",650);
  state=await snapshot(page);
  assert.ok(state.player.y>=201,"player radius must not overlap the water tile");
  assert.ok(state.player.y<210,"player should be able to approach the water edge");
  await page.screenshot({path:path.join(artifacts,"02-collision-shoreline.png"),fullPage:true});

  // Practice through normal navigation and keyboard input, never a test-only teleport.
  await walkTo(page,world.locations.spring,70);
  const beforePractice=await snapshot(page);
  await page.keyboard.press("t");
  const afterPractice=await snapshot(page);
  assert.equal(afterPractice.cultivation.xp,beforePractice.cultivation.xp+10,"T at the spring must grant first-stage cultivation experience");
  assert.equal(afterPractice.cultivation.realm,beforePractice.cultivation.realm,"experience alone must never advance the realm");
  assert.equal(afterPractice.breakthroughReady,false,"the first practice must remain below the breakthrough threshold");
  assert.equal(afterPractice.player.qi,beforePractice.player.qi-8,"cultivation practice must spend eight qi");
  assert.ok(afterPractice.meditation.cooldown>24&&afterPractice.meditation.cooldown<=25,"successful practice must start a 25-second cooldown (allowing one second for real browser frame scheduling)");
  assert.equal(afterPractice.meditation.sessions,1,"successful practice must record one session");
  await page.keyboard.press("t");
  const duringCooldown=await snapshot(page);
  assert.equal(duringCooldown.cultivation.xp,afterPractice.cultivation.xp,"practice cannot be spammed during cooldown");
  await page.keyboard.press("r");

  // Start the quest through proximity interaction; no test API may mutate game state.
  await walkTo(page,world.locations.npc,70,30000);
  await page.keyboard.press("e");
  await page.waitForFunction(()=>window.__GAME_TEST__?.snapshot().mode==="dialogue");
  await page.keyboard.press("Enter");
  await page.waitForFunction(()=>window.__GAME_TEST__?.snapshot().quest.accepted);
  assert.equal((await snapshot(page)).mode,"exploration");

  for(const herb of world.locations.herbs){
    const previousCount=(await snapshot(page)).player.herbCount;
    await walkTo(page,herb,22,45000);
    await page.waitForFunction(previous=>window.__GAME_TEST__?.snapshot().player.herbCount>previous,previousCount);
    assert.match(await page.locator("#toast").textContent(),/获得灵息草/,"every collected herb must produce a single clear pickup confirmation");
  }
  state=await snapshot(page);
  assert.equal(state.player.herbCount,3,"all three herbs must be collected through movement");

  // Reach a living enemy, spend spell resources, then finish it with a sword strike.
  const enemyReader=s=>s.enemies.find(enemy=>enemy.id==="stone-wolf"&&enemy.alive);
  const initialWolf=enemyReader(await snapshot(page));
  assert.ok(initialWolf,"Stone Wolf must be alive before approaching");
  await walkTo(page,{x:initialWolf.x,y:initialWolf.y},175,45000);
  const beforeCast=await snapshot(page);
  await page.keyboard.press("k");
  await page.waitForTimeout(120);
  const afterCast=await snapshot(page);
  assert.ok(await page.evaluate(()=>window.playerPose.effects["fire-talisman-burst.svg"]>0),
    "a real spell input must draw the fire effect");
  assert.ok(afterCast.player.mp<beforeCast.player.mp,"fire talisman must consume mana");
  assert.ok(afterCast.player.qi<beforeCast.player.qi,"fire talisman must consume qi");
  await page.keyboard.press("q");
  const afterPill=await snapshot(page);
  assert.equal(afterPill.player.pills,beforeCast.player.pills-1,"a recovery pill must be consumed exactly once");
  assert.ok(afterPill.player.mp>afterCast.player.mp,"a recovery pill must restore mana");
  const wolfAfterCast=enemyReader(await snapshot(page));
  if(wolfAfterCast)await walkTo(page,{x:wolfAfterCast.x,y:wolfAfterCast.y},78,30000);
  await page.clock.pauseAt(new Date(await page.evaluate(()=>Date.now()+300)));
  const wolfAttack=s=>s.enemyTelegraphs.find(enemy=>enemy.id==="stone-wolf");
  const telegraphState=await waitForSnapshot(page,()=>snapshot(page),s=>wolfAttack(s).windup>=.8,
    {timeoutMs:10000,description:"start of a wolf attack"});
  const telegraphEnemy=enemyReader(telegraphState);
  const telegraphAttack=wolfAttack(telegraphState);
  const attackRange=enemyAttackProfile("wolf",telegraphAttack.pattern).range;
  const escapeTime=Math.floor(telegraphAttack.windup*1000)-48;
  const collision={objects:new Map(telegraphState.enemies.map(enemy=>[enemy.id,enemy]))};
  const {x,y}=telegraphState.player;
  const escapeCycles=[[-1,0],[1,0],[0,-1],[0,1],[-1,-1],[1,-1],[-1,1],[1,1]].map(([dx,dy])=>{
    const stride=168*.016/Math.hypot(dx,dy);
    let position={x,y};
    for(let frame=0;frame<Math.floor(escapeTime/16);frame++){
      position=world.moveCircle(position.x,position.y,dx*stride,dy*stride,world.playerRadius,collision);
    }
    return {dx,dy,clearance:distance(position,telegraphEnemy)};
  });
  const escape=escapeCycles.reduce((best,next)=>next.clearance>best.clearance?next:best);
  assert.ok(escape.clearance>attackRange+4,"a collision-safe escape route must fit within the wind-up");
  const escapeKeys=[escape.dx<0?"a":escape.dx>0?"d":null,escape.dy<0?"w":escape.dy>0?"s":null].filter(Boolean);
  for(const key of escapeKeys)await page.keyboard.down(key);
  await advanceSimulation(page,escapeTime);
  for(const key of escapeKeys)await page.keyboard.up(key);
  const outside=await snapshot(page);
  assert.ok(distance(outside.player,enemyReader(outside))>attackRange,"real movement must leave the attack radius before impact");
  const evaded=await waitForSnapshot(page,()=>snapshot(page),s=>wolfAttack(s).windup===0,
    {timeoutMs:3000,description:"wolf attack resolution"});
  assert.equal(evaded.player.hp,telegraphState.player.hp,"moving clear during the telegraph must evade the attack");
  await page.clock.resume();
  const wolfAfterEvade=enemyReader(await snapshot(page));
  if(wolfAfterEvade)await walkTo(page,{x:wolfAfterEvade.x,y:wolfAfterEvade.y},78,30000);
  for(let attempt=0;attempt<4;attempt++){
    state=await snapshot(page);
    if(state.quest.kills>=1)break;
    await page.keyboard.press("j");
    await page.waitForTimeout(360);
  }
  await page.waitForFunction(()=>window.__GAME_TEST__?.snapshot().quest.kills>=1,null,{timeout:8000});
  state=await snapshot(page);
  assert.ok(state.quest.kills>=1,"sword combat must defeat a beast");
  await page.screenshot({path:path.join(artifacts,"03-combat.png"),fullPage:true});

  await walkTo(page,world.locations.spring,70,45000);
  const qiBefore= (await snapshot(page)).player.qi;
  await page.keyboard.press("r");
  await page.waitForTimeout(100);
  state=await snapshot(page);
  assert.ok(state.player.qi>qiBefore,"spirit spring must restore qi");

  await walkTo(page,world.locations.npc,70,45000);
  const stonesBeforeReward=(await snapshot(page)).player.stones;
  await page.keyboard.press("e");
  await page.waitForFunction(()=>window.__GAME_TEST__?.snapshot().mode==="dialogue");
  await page.keyboard.press("Enter");
  await page.waitForFunction(()=>window.__GAME_TEST__?.snapshot().quest.completed);
  state=await snapshot(page);
  assert.equal(state.player.stones,stonesBeforeReward+30,"quest reward must be granted exactly once");
  assert.equal(state.cultivation.realm,0,"quest rewards must not bypass the shrine breakthrough ritual");
  assert.ok(state.cultivation.xp>=100&&state.breakthroughReady&&state.player.maxHp===100&&state.player.maxMp===60,"reaching the threshold must preserve the current realm and its resource ceilings");
  assert.equal(state.inventory.items.find(item=>item.id==="jade-pendant")?.count,1,"the first quest must grant the jade pendant as a real item");
  await equip("jade-pendant");
  state=await snapshot(page);
  assert.equal(state.inventory.equipment.accessory,"jade-pendant");
  assert.equal(state.player.maxHp,112,"equipping the pendant must raise maximum HP");
  assert.equal(state.player.maxMp,66,"equipping the pendant must raise maximum MP");
  const rewardAfterCompletion=state.player.stones;
  await page.keyboard.press("e");
  await page.waitForFunction(()=>window.__GAME_TEST__?.snapshot().mode==="dialogue");
  await page.keyboard.press("Enter");
  state=await snapshot(page);
  assert.equal(state.player.stones,rewardAfterCompletion,"completed first quest must not grant duplicate rewards");
  assert.equal(state.springQuest.accepted,true,"the next NPC interaction must offer the second quest");
  await walkTo(page,world.locations.shrine,82,45000);
  await page.keyboard.press("e");
  await page.waitForFunction(()=>window.__GAME_TEST__.snapshot().springQuest.objectives.shrine);
  await walkTo(page,world.locations.spring,70,45000);
  await page.keyboard.press("r");
  await page.waitForFunction(()=>window.__GAME_TEST__.snapshot().springQuest.objectives.spring);
  await walkTo(page,world.locations.npc,70,45000);
  const stonesBeforeSecondReward=(await snapshot(page)).player.stones;
  await page.keyboard.press("e");
  await page.waitForFunction(()=>window.__GAME_TEST__?.snapshot().mode==="dialogue");
  await page.keyboard.press("Enter");
  await page.waitForFunction(()=>window.__GAME_TEST__.snapshot().springQuest.completed);
  state=await snapshot(page);
  assert.equal(state.player.stones,stonesBeforeSecondReward+50,"the second quest must grant its reward once");
  assert.equal(state.cultivation.realm,0,"the second quest reward must still await a manual breakthrough");
  assert.equal(state.breakthroughReady,true);
  assert.equal(state.player.maxHp,112);
  assert.equal(state.player.maxMp,66);
  assert.equal(state.inventory.items.find(item=>item.id==="iron-sword")?.count,1,"the second quest must grant a real iron sword");
  await equip("iron-sword");
  state=await snapshot(page);
  assert.equal(state.inventory.equipment.weapon,"iron-sword");
  assert.equal(state.combatStats.attack,54,"equipping the iron sword must increase physical attack");
  const stonesBeforeBreakthrough=state.player.stones,pillsBeforeBreakthrough=state.player.pills;
  await walkTo(page,world.locations.shrine,82,45000);
  const ritualReady=await snapshot(page);
  assert.ok(ritualReady.player.herbCount>=3,"quest progression must preserve the three herbs required for breakthrough");
  assert.ok(ritualReady.player.pills>=1,"quest progression must provide a recovery pill for breakthrough even if the earlier chest pill was used");
  assert.ok(ritualReady.player.stones>=30,"quest progression must preserve the spirit-stone breakthrough cost");
  await page.keyboard.press("e");
  await page.waitForFunction(()=>window.__GAME_TEST__?.snapshot().cultivation.realm===1);
  state=await snapshot(page);
  assert.equal(state.cultivation.realm,1,"only the shrine ritual may advance the realm");
  assert.ok(state.cultivation.xp>=160&&state.breakthroughReady,"overflow experience must remain pending for the next realm ritual");
  assert.equal(state.player.stones,stonesBeforeBreakthrough-30,"the ritual must consume thirty spirit stones");
  assert.equal(state.player.herbCount,0,"the ritual must consume three collected spirit herbs");
  assert.equal(state.player.pills,pillsBeforeBreakthrough-1,"the ritual must consume exactly one recovery pill");
  assert.equal(state.player.maxHp,124,"realm breakthrough must apply the new realm HP ceiling");
  assert.equal(state.player.maxMp,72,"realm breakthrough must apply the new realm MP ceiling");
  await walkTo(page,world.locations.npc,70,45000);
  const stonesAfterSecondReward=state.player.stones;
  await page.keyboard.press("e");
  await page.waitForFunction(()=>window.__GAME_TEST__?.snapshot().mode==="dialogue");
  await page.keyboard.press("Enter");
  state=await snapshot(page);
  assert.equal(state.player.stones,stonesAfterSecondReward,"completed second quest must not duplicate rewards");
  assert.equal(state.sideQuest.accepted,true,"the NPC should offer the optional spring afterglow quest");
  await walkTo(page,world.locations.spring,70,45000);
  await page.keyboard.press("r");
  await page.waitForFunction(()=>window.__GAME_TEST__.snapshot().sideQuest.objectives.meditation);
  await walkTo(page,world.locations.npc,70,45000);
  const stonesBeforeSideReward=(await snapshot(page)).player.stones;
  await page.keyboard.press("e");
  await page.waitForFunction(()=>window.__GAME_TEST__?.snapshot().mode==="dialogue");
  await page.keyboard.press("Enter");
  await page.waitForFunction(()=>window.__GAME_TEST__.snapshot().sideQuest.completed);
  state=await snapshot(page);
  assert.equal(state.player.stones,stonesBeforeSideReward+20,"the optional quest must grant its reward once");
  assert.equal(state.inventory.items.find(item=>item.id==="spirit-robe")?.count,1,"the optional quest must grant the cultivation robe");
  const hpBeforeRobe=state.player.maxHp;
  await equip("spirit-robe");
  state=await snapshot(page);
  assert.equal(state.inventory.equipment.armor,"spirit-robe");
  assert.equal(state.combatStats.defense,4,"the cultivation robe must replace the starter armor with higher defense");
  assert.equal(state.player.maxHp,hpBeforeRobe+8,"the cultivation robe must increase the HP ceiling");
  await page.screenshot({path:path.join(artifacts,"04-quest-complete-desktop.png"),fullPage:true});

  // The final encounter is unlocked only after the spring afterglow quest.
  await page.keyboard.press("e");
  await page.waitForFunction(()=>window.__GAME_TEST__?.snapshot().mode==="dialogue");
  await page.keyboard.press("Enter");
  await page.waitForFunction(()=>window.__GAME_TEST__?.snapshot().guardianQuest.accepted);
  state=await snapshot(page);
  const guardianReader=s=>s.enemies.find(enemy=>enemy.id==="qingluan-warden");
  assert.equal(guardianReader(state).dormant,false,"accepting the final trial must awaken the sealed guardian");
  assert.equal(state.guardianQuest.accepted,true);
  console.log("CHECKPOINT: guardian trial accepted.");
  // Prepare through ordinary gameplay before entering the finale.
  await walkTo(page,world.locations.spring,64,60000);
  let prepared=await snapshot(page);
  while(prepared.player.hp<prepared.player.maxHp||prepared.player.mp<prepared.player.maxMp||prepared.player.qi<100){
    const before=prepared.player;
    await page.keyboard.press("r");
    prepared=await snapshot(page);
    assert.ok(prepared.player.hp>before.hp||prepared.player.mp>before.mp||prepared.player.qi>before.qi,
      "the spring must restore resources before the guardian fight");
  }
  await walkTo(page,guardianReader,38,90000);
  await page.clock.pauseAt(new Date(await page.evaluate(()=>Date.now()+500)));

  const observedPatterns=new Set();
  let sawRecovery=false,sawEnrage=false;
  // Stay in sword range and sample each telegraph. Full spring health lets the
  // player survive a complete attack cycle before taking the offensive.
  for(let turn=0;turn<65;turn++){
    state=await snapshot(page);
    const boss=guardianReader(state);
    if(!boss.alive)break;
    assert.ok(distance(state.player,boss)<92,"player must stay in sword range throughout the fight");
    const telegraph=state.enemyTelegraphs.find(enemy=>enemy.id==="qingluan-warden");
    if(telegraph.phase===2)sawEnrage=true;
    if(telegraph.recovery>0)sawRecovery=true;
    if(telegraph.windup>0)observedPatterns.add(telegraph.pattern);
    if(observedPatterns.size===3&&sawRecovery){
      if(state.player.hp<55&&state.player.pills>0)await page.keyboard.press("q");
      if(telegraph.recovery>0&&state.player.mp>=18&&state.player.qi>=8&&state.player.skill<=0){
        await page.keyboard.press("k");
      }
      await page.keyboard.press("j");
    }
    await advanceSimulation(page,300);
  }
  await page.clock.resume();
  state=await snapshot(page);
  assert.equal(guardianReader(state).alive,false,"real keyboard combat must defeat the final guardian");
  assert.deepEqual([...observedPatterns].sort(),["shockwave","spirit-flare","strike"].sort(),
    "the boss encounter must expose all three distinct attack telegraphs");
  assert.equal(state.guardianQuest.objectives["guardian-defeated"],true,"boss defeat must complete the objective");
  assert.ok(sawRecovery,"the boss must expose a damage window after its heavy attacks");
  assert.ok(sawEnrage,"the encounter must reach its second phase");

  await walkTo(page,world.locations.npc,72,60000);
  const stonesBeforeGuardianReward=(await snapshot(page)).player.stones;
  await page.keyboard.press("e");
  await page.waitForFunction(()=>window.__GAME_TEST__?.snapshot().mode==="dialogue");
  await page.keyboard.press("Enter");
  await page.waitForFunction(()=>window.__GAME_TEST__?.snapshot().guardianQuest.completed);
  state=await snapshot(page);
  assert.equal(state.player.stones,stonesBeforeGuardianReward+80,"final quest turn-in must grant its currency exactly once");
  assert.equal(state.inventory.items.find(item=>item.id==="guardian-talisman")?.count,1,"the final encounter must grant its unique accessory");
  const statsBeforeTalisman=state.combatStats,hpBeforeTalisman=state.player.maxHp,mpBeforeTalisman=state.player.maxMp;
  await equip("guardian-talisman");
  state=await snapshot(page);
  assert.equal(state.inventory.equipment.accessory,"guardian-talisman");
  assert.equal(state.combatStats.attack,statsBeforeTalisman.attack+8);
  assert.equal(state.combatStats.defense,statsBeforeTalisman.defense+3);
  assert.equal(state.player.maxHp,hpBeforeTalisman+8,"the guardian talisman must replace the jade pendant with a net +8 HP bonus");
  assert.equal(state.player.maxMp,mpBeforeTalisman+6,"the guardian talisman must replace the jade pendant with a net +6 MP bonus");

  console.log("CHECKPOINT: guardian defeated and final reward equipped.");

  // Save a moving, wounded enemy and load into paused gameplay so a new
  // simulation frame cannot hide the exact restored coordinates.
  const survivorId=(await snapshot(page)).enemies.find(enemy=>enemy.alive).id;
  const survivorSpawn=world.locations.enemies.find(enemy=>enemy.id===survivorId);
  const survivor=s=>s.enemies.find(enemy=>enemy.id===survivorId);
  await walkTo(page,survivor,72,45000);
  const survivorMaxHp=survivorId==="stone-wolf"?90:70;
  const beforeWound=survivor(await snapshot(page));
  if(beforeWound.hp===survivorMaxHp){
    // Use the weaker weapon so a wolf's recovery multiplier cannot kill the
    // survivor we need to save. Already wounded enemies need no extra attack.
    await equip("bamboo-sword");
    await page.keyboard.press("j");
    const wounded=survivor(await snapshot(page));
    assert.ok(wounded.alive&&wounded.hp<beforeWound.hp,"the save probe must wound the surviving enemy without defeating it");
    await equip("iron-sword");
  }
  await page.keyboard.press("Escape");
  await hud.getByRole("button",{name:"存档",exact:true}).click();
  await page.getByRole("button",{name:"保存修为"}).click();
  const saved=await snapshot(page);
  const savedDate=await page.locator("#calendarText").textContent();
  assert.notEqual(savedDate,"1 年 1 月 1 日","the calendar must advance during exploration");
  assert.equal(saved.mode,"paused");
  assert.ok(survivor(saved).alive&&distance(survivor(saved),survivorSpawn)>5,"the wounded beast must have moved from its spawn");
  async function reloadPaused(){
    await page.reload();
    await page.waitForFunction(()=>window.__GAME_TEST__?.snapshot().sceneAssetsReady);
    await beginViaMenus(page);
    await page.waitForFunction(()=>window.__GAME_TEST__.snapshot().mode==="exploration");
    await page.keyboard.press("Escape");
    await page.waitForFunction(()=>window.__GAME_TEST__.snapshot().mode==="paused");
    await hud.getByRole("button",{name:"存档",exact:true}).click();
    await page.getByRole("button",{name:"读取存档"}).click();
    return snapshot(page);
  }
  state=await reloadPaused();
  assert.equal(await page.locator("#calendarText").textContent(),savedDate,"the calendar must survive reload");
  assert.equal(state.quest.completed,true,"completed quest must survive reload");
  assert.equal(state.player.herbCount,saved.player.herbCount);
  assert.equal(state.player.stones,saved.player.stones);
  assert.deepEqual(state.cultivation,saved.cultivation,"cultivation realm and experience must survive reload");
  assert.deepEqual(state.springQuest,saved.springQuest,"second quest objective progress must survive reload");
  assert.deepEqual(state.inventory,saved.inventory,"inventory stacks and equipped gear must survive reload");
  assert.deepEqual(state.equipmentStats,saved.equipmentStats,"equipped stat modifiers must survive reload");
  assert.equal(state.player.maxHp,saved.player.maxHp,"derived health ceiling must survive reload");
  function assertRestoredEnemies(restored,beforeSave){
    const persisted=enemies=>enemies.map(({id,x,y,hp,alive,dormant})=>({id,x,y,hp,alive,dormant}));
    assert.deepEqual(persisted(restored.enemies),persisted(beforeSave.enemies),
      "enemy positions, health and defeat flags must survive reload");
    assert.ok(restored.enemies.every(enemy=>!enemy.moving),"loading a paused save clears enemy movement");
    assert.ok(restored.enemyTelegraphs.every(({windup,cooldown,recovery})=>windup===0&&cooldown===0&&recovery===0),
      "combat timers restart cleanly after loading a save");
  }
  assertRestoredEnemies(state,saved);

  // Defeating another beast after receiving the reward must leave the
  // completed quest and subsequent saves reloadable.
  await page.keyboard.press("Escape");
  for(let attempt=0;attempt<3&&survivor(await snapshot(page)).alive;attempt++){
    await walkTo(page,survivor,76,30000);
    await page.keyboard.press("j");
    await page.waitForFunction(()=>window.__GAME_TEST__.snapshot().player.attack===0);
  }
  await page.keyboard.press("Escape");
  const postQuest=await snapshot(page);
  assert.equal(survivor(postQuest).alive,false);
  assert.equal(postQuest.quest.kills,saved.quest.kills,"the rewarded quest counter is frozen");
  await hud.getByRole("button",{name:"存档",exact:true}).click();
  await page.getByRole("button",{name:"保存修为"}).click();
  state=await reloadPaused();
  assertRestoredEnemies(state,postQuest);
  assert.deepEqual(state.quest,postQuest.quest);
  const storedVersion=await page.evaluate(()=>JSON.parse(localStorage.getItem("shanhai-wendao-save-v10"))?.version);
  assert.equal(storedVersion,10,"new saves must use the version 10 schema");
  // Storage migration and corruption fixtures are a separate opt-in regression
  // check. The default playthrough uses only saves made by the player.
  if(process.argv.includes("--save-fixtures")){
    const beforeCorruptLoad={player:state.player,inventory:state.inventory,equipmentStats:state.equipmentStats,cultivation:state.cultivation,breakthroughReady:state.breakthroughReady,techniques:state.techniques,meditation:state.meditation,quest:state.quest,springQuest:state.springQuest,sideQuest:state.sideQuest,guardianQuest:state.guardianQuest,enemies:state.enemies};
    const readStored=()=>page.evaluate(()=>JSON.parse(localStorage.getItem("shanhai-wendao-save-v10")));
    const setStored=data=>page.evaluate(value=>localStorage.setItem("shanhai-wendao-save-v10",JSON.stringify(value)),data);
    const valid=await readStored();
    assert.equal(valid.version,10,"new saves must use the version 10 schema");
    const corrupt=structuredClone(valid);
    corrupt.player.stones+=100;
    corrupt.enemies[1].x=-1;
    const corruptCultivation=structuredClone(valid);
    corruptCultivation.cultivation.realm=999;
    const corruptQuest=structuredClone(valid);
    corruptQuest.springQuest.objectives.shrine=false;
    const corruptInventory=structuredClone(valid);
    corruptInventory.inventory.equipment.accessory="iron-sword";
    const corruptSideQuest=structuredClone(valid);
    corruptSideQuest.sideQuest.objectives.meditation="yes";
    const corruptGuardianQuest=structuredClone(valid);
    corruptGuardianQuest.guardianQuest.objectives["guardian-defeated"]=false;
    const corruptMeditation=structuredClone(valid);
    corruptMeditation.meditation.cooldown=26;
    for(const record of [corrupt,corruptCultivation,corruptQuest,corruptInventory,corruptSideQuest,corruptGuardianQuest,corruptMeditation,{...valid,version:1}]){
      await setStored(record);
      await hud.getByRole("button",{name:"存档",exact:true}).click();
      await page.getByRole("button",{name:"读取存档"}).click();
      state=await snapshot(page);
      assert.deepEqual({player:state.player,inventory:state.inventory,equipmentStats:state.equipmentStats,cultivation:state.cultivation,techniques:state.techniques,quest:state.quest,springQuest:state.springQuest,sideQuest:state.sideQuest,guardianQuest:state.guardianQuest,enemies:state.enemies},beforeCorruptLoad,
        "an invalid save must leave player, quest and enemies untouched");
      assert.match(await page.locator("#toast").textContent(),/尚无可用存档/);
    }
    const legacyV9=structuredClone(valid);
    legacyV9.version=9;
    await page.evaluate(value=>{localStorage.removeItem("shanhai-wendao-save-v10");localStorage.setItem("shanhai-wendao-save-v9",JSON.stringify(value));},legacyV9);
    await hud.getByRole("button",{name:"存档",exact:true}).click();
    await page.getByRole("button",{name:"读取存档"}).click();
    state=await snapshot(page);
    assert.deepEqual(state.cultivation,valid.cultivation,"v9 saves must preserve experience and pending breakthrough readiness");

    const legacyV8=structuredClone(valid);
    legacyV8.version=8;
    delete legacyV8.meditation;
    await page.evaluate(value=>{localStorage.removeItem("shanhai-wendao-save-v10");localStorage.removeItem("shanhai-wendao-save-v9");localStorage.setItem("shanhai-wendao-save-v8",JSON.stringify(value));},legacyV8);
    await hud.getByRole("button",{name:"存档",exact:true}).click();
    await page.getByRole("button",{name:"读取存档"}).click();
    state=await snapshot(page);
    assert.deepEqual(state.meditation,{cooldown:0,sessions:0},"v8 saves must migrate to a ready meditation state");

    const legacyV7=structuredClone(valid);
    legacyV7.version=7;
    delete legacyV7.techniques;
    await page.evaluate(value=>{localStorage.removeItem("shanhai-wendao-save-v10");localStorage.removeItem("shanhai-wendao-save-v9");localStorage.removeItem("shanhai-wendao-save-v8");localStorage.setItem("shanhai-wendao-save-v7",JSON.stringify(value));},legacyV7);
    await hud.getByRole("button",{name:"存档",exact:true}).click();
    await page.getByRole("button",{name:"读取存档"}).click();
    state=await snapshot(page);
    assert.deepEqual(state.techniques,{learned:["fire-talisman"],active:"fire-talisman"},"v7 saves must receive the baseline technique loadout");

    const legacyV6=structuredClone(valid);
    legacyV6.version=6;
    delete legacyV6.guardianQuest;
    legacyV6.enemies=legacyV6.enemies.filter(enemy=>enemy.id!=="qingluan-warden");
    legacyV6.inventory.items=legacyV6.inventory.items.filter(item=>item.id!=="guardian-talisman");
    legacyV6.inventory.equipment.accessory="jade-pendant";
    legacyV6.player.hp=Math.min(legacyV6.player.hp,state.player.maxHp-8);
    legacyV6.player.mp=Math.min(legacyV6.player.mp,state.player.maxMp-6);
    await page.evaluate(value=>{localStorage.removeItem("shanhai-wendao-save-v10");localStorage.removeItem("shanhai-wendao-save-v9");localStorage.removeItem("shanhai-wendao-save-v8");localStorage.removeItem("shanhai-wendao-save-v7");localStorage.setItem("shanhai-wendao-save-v6",JSON.stringify(value));},legacyV6);
    await hud.getByRole("button",{name:"存档",exact:true}).click();
    await page.getByRole("button",{name:"读取存档"}).click();
    state=await snapshot(page);
    assert.deepEqual(state.guardianQuest,{accepted:false,completed:false,objectives:{"guardian-defeated":false}},"v6 saves must initialize the final quest as locked");
    assert.equal(guardianReader(state).alive,true,"v6 saves must receive a fresh guardian");
    assert.equal(guardianReader(state).dormant,true,"the migrated guardian must remain sealed until accepted");

    const legacyV5=structuredClone(legacyV6);
    legacyV5.version=5;
    delete legacyV5.sideQuest;
    await page.evaluate(value=>{localStorage.removeItem("shanhai-wendao-save-v10");localStorage.removeItem("shanhai-wendao-save-v9");localStorage.removeItem("shanhai-wendao-save-v8");localStorage.removeItem("shanhai-wendao-save-v7");localStorage.removeItem("shanhai-wendao-save-v6");localStorage.setItem("shanhai-wendao-save-v5",JSON.stringify(value));},legacyV5);
    await hud.getByRole("button",{name:"存档",exact:true}).click();
    await page.getByRole("button",{name:"读取存档"}).click();
    state=await snapshot(page);
    assert.deepEqual(state.sideQuest,{accepted:false,completed:false,objectives:{meditation:false}},"v5 saves must initialize the optional quest safely");
    const legacyV4=structuredClone(legacyV6);
    legacyV4.version=4;
    delete legacyV4.sideQuest;
    delete legacyV4.inventory;
    legacyV4.player.herbCount=valid.herbs.filter(Boolean).length;
    legacyV4.player.pills=valid.inventory.items.find(item=>item.id==="recovery-pill")?.count??0;
    legacyV4.player.hp=Math.min(124,legacyV4.player.hp);
    legacyV4.player.mp=Math.min(72,legacyV4.player.mp);
    await page.evaluate(value=>{localStorage.removeItem("shanhai-wendao-save-v10");localStorage.removeItem("shanhai-wendao-save-v9");localStorage.removeItem("shanhai-wendao-save-v8");localStorage.removeItem("shanhai-wendao-save-v7");localStorage.removeItem("shanhai-wendao-save-v6");localStorage.removeItem("shanhai-wendao-save-v5");localStorage.setItem("shanhai-wendao-save-v4",JSON.stringify(value));},legacyV4);
    await hud.getByRole("button",{name:"存档",exact:true}).click();
    await page.getByRole("button",{name:"读取存档"}).click();
    state=await snapshot(page);
    assert.equal(state.player.herbCount,legacyV4.player.herbCount,"v4 herb counters must migrate into inventory stacks");
    assert.equal(state.player.pills,legacyV4.player.pills,"v4 pill counters must migrate into inventory stacks");
    assert.equal(state.inventory.equipment.weapon,"bamboo-sword","legacy saves must receive the default weapon");
    const legacyV3=structuredClone(legacyV4);
    legacyV3.version=3;
    delete legacyV3.springQuest;
    await page.evaluate(value=>{localStorage.removeItem("shanhai-wendao-save-v10");localStorage.removeItem("shanhai-wendao-save-v9");localStorage.removeItem("shanhai-wendao-save-v8");localStorage.removeItem("shanhai-wendao-save-v7");localStorage.removeItem("shanhai-wendao-save-v6");localStorage.removeItem("shanhai-wendao-save-v5");localStorage.removeItem("shanhai-wendao-save-v4");localStorage.setItem("shanhai-wendao-save-v3",JSON.stringify(value));},legacyV3);
    await hud.getByRole("button",{name:"存档",exact:true}).click();
    await page.getByRole("button",{name:"读取存档"}).click();
    state=await snapshot(page);
    assert.equal(state.cultivation.realm,valid.cultivation.realm,"v3 saves must retain cultivation progress");
    assert.deepEqual(state.springQuest,{accepted:false,completed:false,objectives:{shrine:false,spring:false}},"v3 saves must initialize the new quest chain safely");
    const legacy=structuredClone(legacyV4);
    legacy.version=2;
    delete legacy.cultivation;
    delete legacy.springQuest;
    legacy.player.hp=Math.min(100,legacy.player.hp);
    legacy.player.mp=Math.min(60,legacy.player.mp);
    for(const enemy of legacy.enemies){delete enemy.x;delete enemy.y;}
    await page.evaluate(value=>{localStorage.removeItem("shanhai-wendao-save-v10");localStorage.removeItem("shanhai-wendao-save-v9");localStorage.removeItem("shanhai-wendao-save-v8");localStorage.removeItem("shanhai-wendao-save-v7");localStorage.removeItem("shanhai-wendao-save-v6");localStorage.removeItem("shanhai-wendao-save-v5");localStorage.removeItem("shanhai-wendao-save-v4");localStorage.removeItem("shanhai-wendao-save-v3");localStorage.setItem("shanhai-wendao-save-v2",JSON.stringify(value));},legacy);
    await hud.getByRole("button",{name:"存档",exact:true}).click();
    await page.getByRole("button",{name:"读取存档"}).click();
    state=await snapshot(page);
    assert.deepEqual(state.enemies.map(({id,x,y})=>({id,x,y})),world.locations.enemies.map(({id,x,y})=>({id,x,y})),
      "coordinate-less v2 saves must use scene spawn positions");
    assert.deepEqual(state.enemies.filter(e=>e.id!=="qingluan-warden").map(e=>e.alive),postQuest.enemies.filter(e=>e.id!=="qingluan-warden").map(e=>e.alive));
    assert.equal(guardianReader(state).alive,true,"legacy saves without the guardian must restore its default spawn");
    assert.equal(guardianReader(state).dormant,true,"legacy saves must not unlock the final encounter");
    assert.deepEqual(state.cultivation,{realm:0,xp:0,realmName:"炼气一层",nextXp:100},"v2 saves migrate into the first-stage baseline");
    assert.deepEqual(state.springQuest,{accepted:false,completed:false,objectives:{shrine:false,spring:false}},"v2 saves must initialize the new quest chain safely");
    assert.equal(state.inventory.equipment.weapon,"bamboo-sword","v2 saves must receive the default equipment");
    await page.keyboard.press("Escape");
  }
  if((await snapshot(page)).mode==="exploration")await page.keyboard.press("Escape");

  // The game and primary HUD must remain usable at a narrow mobile viewport.
  await page.setViewportSize({width:390,height:844});
  await page.waitForTimeout(150);
  await page.getByRole("button",{name:"继续修行"}).click();
  assert.equal(await page.locator(".touch-controls").isVisible(),true,"mobile viewport must expose touch controls");
  const touchStart=await snapshot(page);
  const directions=[["d",1,0],["a",-1,0],["s",0,1],["w",0,-1]].map(([key,dx,dy])=>{
    const next=world.moveCircle(touchStart.player.x,touchStart.player.y,dx*32,dy*32,world.playerRadius);
    return {key,dx,dy,distance:distance(touchStart.player,next)};
  }).find(direction=>direction.distance>8);
  assert.ok(directions,"a clear movement direction must exist for touch input");
  const moveButton=page.locator("[data-move="+JSON.stringify(directions.key)+"]");
  const touchBox=await moveButton.boundingBox();
  const touchSession=await context.newCDPSession(page);
  await touchSession.send("Input.dispatchTouchEvent",{type:"touchStart",touchPoints:[{x:touchBox.x+touchBox.width/2,y:touchBox.y+touchBox.height/2,id:41}]});
  await page.waitForTimeout(180);
  const touchMoving=await snapshot(page);
  assert.equal(touchMoving.input[({d:"right",a:"left",s:"down",w:"up"})[directions.key]],true,"held touch direction must reach the game input state");
  assert.ok(distance(touchStart.player,touchMoving.player)>5,"held touch direction must move the actual player");
  await touchSession.send("Input.dispatchTouchEvent",{type:"touchEnd",touchPoints:[]});
  await touchSession.detach();
  await page.waitForTimeout(40);
  assert.equal((await snapshot(page)).input[({d:"right",a:"left",s:"down",w:"up"})[directions.key]],false,"pointer release must clear held movement");
  await page.locator(".touch-controls [data-action=attack]").tap();
  assert.ok((await snapshot(page)).player.attack>0,"touch action button must trigger the real attack handler");
  const layout=await page.evaluate(()=>{
    const canvas=document.querySelector("#game").getBoundingClientRect();
    const panel=document.querySelector(".side-panel").getBoundingClientRect();
    return {innerWidth:window.innerWidth,scrollWidth:document.documentElement.scrollWidth,canvasWidth:canvas.width,canvasHeight:canvas.height,panelWidth:panel.width};
  });
  assert.ok(layout.canvasWidth>0&&layout.canvasHeight>0,"canvas must remain visible on mobile");
  assert.ok(layout.panelWidth>0,"HUD must remain present on mobile");
  assert.ok(layout.scrollWidth<=layout.innerWidth,"mobile layout must not overflow horizontally");
  await page.screenshot({path:path.join(artifacts,"05-mobile-layout.png"),fullPage:true});
  assert.deepEqual(errors,[],"browser must not emit runtime or console errors");
  console.log("PASS: real keyboard and touch input; collision; character and monster animation; sword and fire effects; chapter-one quests and guardian; save and reload; mobile controls.");
  if(process.argv.includes("--save-fixtures"))console.log("PASS: corrupt save rejection and legacy storage migrations.");
}catch(error){
  if(page){
    const state=await snapshot(page).catch(()=>null);
    fs.writeFileSync(path.join(artifacts,"failure-state.json"),JSON.stringify({message:error.message,state},null,2));
    await page.screenshot({path:path.join(artifacts,"failure.png"),fullPage:true}).catch(()=>{});
  }
  throw error;
}finally{
  if(traceStarted&&context)await context.tracing.stop({path:path.join(artifacts,"e2e-trace.zip")}).catch(()=>{});
  if(context)await context.close();
  await browser.close();
  await new Promise(resolve=>server.close(resolve));
}
