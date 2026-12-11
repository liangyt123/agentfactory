import { chromium } from "playwright";
import assert from "node:assert/strict";
import { advanceSimulation, readGameSave, waitForSnapshot, writeGameSave } from "./browser-harness.mjs";
import fs from "node:fs";
import http from "node:http";
import path from "node:path";
import { fileURLToPath } from "node:url";

const sourceRoot=path.resolve(path.dirname(fileURLToPath(import.meta.url)),"..");
const root=path.resolve(process.env.SHANHAI_BROWSER_ROOT||sourceRoot);
const types={".html":"text/html",".js":"text/javascript",".mjs":"text/javascript",".css":"text/css",".svg":"image/svg+xml",".json":"application/json"};
const server=http.createServer((req,res)=>{
  const pathname=decodeURIComponent(new URL(req.url,"http://localhost").pathname);
  const target=path.resolve(root,pathname==="/"?"index.html":"."+pathname);
  if(!target.startsWith(root+path.sep)&&target!==root){res.writeHead(403);res.end("forbidden");return;}
  if(!fs.existsSync(target)||fs.statSync(target).isDirectory()){res.writeHead(404);res.end("not found");return;}
  res.writeHead(200,{"content-type":types[path.extname(target)]||"application/octet-stream"});
  fs.createReadStream(target).pipe(res);
});
const port=await new Promise(resolve=>server.listen(0,"127.0.0.1",()=>resolve(server.address().port)));
const browser=await chromium.launch({headless:true});
const context=await browser.newContext({viewport:{width:1800,height:1100}});
await context.addInitScript(()=>{
  const proto=CanvasRenderingContext2D.prototype;
  const calls=window.appearanceCalls={};
  const draw=proto.drawImage, ellipse=proto.ellipse, rect=proto.strokeRect;
  const {clearRect,arc,rect:traceRect}=proto;
  window.collisionOutlines=[];
  proto.clearRect=function(...args){
    if(this.canvas.id==="game")window.collisionOutlines=[];
    return clearRect.apply(this,args);
  };
  const remember=(ctx,type,geometry)=>{
    const layer=({"#a9dbcf":"object","#e7a28d":"terrain","#f4d17c":"player"})[ctx.strokeStyle];
    if(ctx.canvas.id!=="game"||!layer)return;
    const {e,f}=ctx.getTransform();
    window.collisionOutlines.push({layer,type,geometry,translation:[e,f]});
  };
  proto.arc=function(...args){remember(this,"circle",args.slice(0,3));return arc.apply(this,args);};
  proto.rect=function(...args){remember(this,"rect",args);return traceRect.apply(this,args);};
  proto.drawImage=function(image,...args){
    if(image.src?.endsWith("/npc-xuanqing-8way.svg"))calls.npc=args.slice(-4);
    return draw.call(this,image,...args);
  };
  proto.ellipse=function(...args){
    if(args[0]===350&&args[1]===402)calls.shadow=[...args.slice(0,4),this.globalAlpha,this.filter];
    return ellipse.apply(this,args);
  };
  proto.strokeRect=function(...args){
    if(args[2]===24&&args[3]===20)calls.collider=args;
    return rect.apply(this,args);
  };
});
const page=await context.newPage();
const errors=[];
page.on("pageerror",error=>errors.push(error.message));
try{
  await page.goto("http://127.0.0.1:"+port+"/editor.html",{waitUntil:"networkidle"});
  await page.locator("#worldCanvas").waitFor();
  assert.match(await page.title(),/场景工坊/);
  assert.equal(await page.locator("#validationCount").textContent(),"通过 · 可应用");

  // Export and re-import must round-trip the exact game-owned world document.
  const [exportedFile]=await Promise.all([
    page.waitForEvent("download"),
    page.locator("#exportEditor").click()
  ]);
  const exportedPath=await exportedFile.path();
  assert.ok(exportedPath,"export action must produce a downloadable JSON file");
  const exported=JSON.parse(fs.readFileSync(exportedPath,"utf8"));
  assert.equal(exported.schema_version,"shanhai-wendao.world/v3");
  exported.map[4]=exported.map[4].slice(0,6)+"P"+exported.map[4].slice(7);
  await page.locator("#configFile").setInputFiles({
    name:"roundtrip-world.json",
    mimeType:"application/json",
    buffer:Buffer.from(JSON.stringify(exported))
  });
  await page.waitForFunction(()=>JSON.parse(localStorage.getItem("shanhai-wendao-world-config-v3-draft")||"{}").map?.[4]?.[6]==="P");
  assert.equal((await page.evaluate(()=>JSON.parse(localStorage.getItem("shanhai-wendao-world-config-v3-draft")))).map[4][6],"P",
    "import must restore the edited world document");

  await page.getByRole("button",{name:/P · 石径/}).click();
  await page.locator("#worldCanvas").click({position:{x:5*48+24,y:5*48+24}});
  const draft=await page.evaluate(()=>JSON.parse(localStorage.getItem("shanhai-wendao-world-config-v3-draft")));
  assert.equal(draft.map[5][5],"P","map paint must update the persisted editor draft");
  await page.reload({waitUntil:"networkidle"});
  assert.equal(await page.locator("#saveState").textContent(),"已恢复未应用草稿","editor must recover an interrupted local draft");
  await page.locator("#worldWidth").fill("1920");
  await page.locator("#worldHeight").fill("1152");
  await page.getByRole("button",{name:"应用地图尺寸"}).click();
  assert.equal(await page.locator("#validationCount").textContent(),"通过 · 可应用");
  await page.getByRole("button",{name:"保存并应用"}).click();
  const applied=await page.evaluate(()=>JSON.parse(localStorage.getItem("shanhai-wendao-world-config-v3")));
  assert.equal(applied.map[5][5],"P","save must publish the edited map for the runtime");
  assert.equal(applied.width,1920,"editor must persist resized world dimensions");
  assert.equal(applied.height,1152,"editor must persist resized world dimensions");

  await page.goto("http://127.0.0.1:"+port+"/index.html",{waitUntil:"networkidle"});
  assert.equal(await page.evaluate(()=>window.ShGameWorld.map[5][5]),"P","game runtime must load the editor's applied map");
  assert.equal(await page.evaluate(()=>window.ShGameWorld.width),1920,"game world must consume the edited width");
  assert.equal(await page.locator("#game").evaluate(el=>el.width),960,"large worlds must use a fixed camera viewport width");
  assert.equal(await page.locator("#game").evaluate(el=>el.height),576,"large worlds must use a fixed camera viewport height");
  assert.ok(await page.locator('a[href="./editor.html"]').count(),"game page must link to the scene editor");
  await page.goto("http://127.0.0.1:"+port+"/index.html?test=1",{waitUntil:"networkidle"});
  await page.getByRole("button",{name:/开始修行/}).click();
  const farTarget={x:1800,y:1000},deadline=Date.now()+45000;
  while(Date.now()<deadline){
    const state=await page.evaluate(()=>window.__GAME_TEST__.snapshot());
    if(Math.hypot(state.player.x-farTarget.x,state.player.y-farTarget.y)<30)break;
    const route=await page.evaluate(target=>{const state=window.__GAME_TEST__.snapshot();const collision={objects:new Map(state.enemies.map(enemy=>[enemy.id,enemy]))};return window.ShGameWorld.findPath(state.player,target,30,window.ShGameWorld.playerRadius,12,collision);},farTarget);
    assert.ok(route&&route.length>1,"far region must be reachable in the expanded map");
    const waypoint=route[Math.min(2,route.length-1)],from=state.player,dx=waypoint.x-from.x,dy=waypoint.y-from.y,keys=[];
    if(dx>0.5)keys.push("d");else if(dx< -0.5)keys.push("a");
    if(dy>0.5)keys.push("s");else if(dy< -0.5)keys.push("w");
    for(const key of keys)await page.keyboard.down(key);
    await page.waitForTimeout(85);
    for(const key of keys)await page.keyboard.up(key);
  }
  const farState=await page.evaluate(()=>window.__GAME_TEST__.snapshot());
  assert.ok(Math.hypot(farState.player.x-farTarget.x,farState.player.y-farTarget.y)<30,"real keyboard input must reach the far map region");
  assert.ok(farState.camera.x>0&&farState.camera.y>0,"camera must follow the player into the expanded world");
  const farWorldSize=await page.evaluate(()=>({width:window.ShGameWorld.width,height:window.ShGameWorld.height}));
  assert.ok(farState.camera.x+960<=farWorldSize.width+1&&farState.camera.y+576<=farWorldSize.height+1,"camera must remain clamped to world bounds");

  await page.goto("http://127.0.0.1:"+port+"/editor.html",{waitUntil:"networkidle"});
  await page.getByRole("button",{name:"碰撞调校"}).click();
  await page.getByRole("button",{name:/tree-trunk-0/}).click();
  assert.match(await page.locator("#assetPreviewImage").getAttribute("src"),/ancient-pine\.svg$/,"tree selection must preview the original pine art");
  await page.getByRole("button",{name:/rock-west-1/}).click();
  assert.match(await page.locator("#assetPreviewImage").getAttribute("src"),/moss-rock\.svg$/,"rock selection must preview the original rock art");
  await page.locator("#offsetX").fill("2");
  await page.getByRole("button",{name:"应用碰撞设置"}).click();
  await page.getByRole("button",{name:/玄清道人/}).click();
  assert.match(await page.locator("#assetPreviewImage").getAttribute("src"),/npc-xuanqing-8way\.svg$/,"NPC selection must preview its independent sprite sheet");
  assert.match(await page.locator("#assetPreviewMeta").textContent(),/八方向/);
  await page.getByRole("button",{name:/雾尾灵狐/}).click();
  assert.match(await page.locator("#assetPreviewImage").getAttribute("src"),/monster-mist-fox-8way\.svg$/,"monster selection must switch the asset preview");
  await page.getByRole("button",{name:/镇脉妖王/}).click();
  assert.match(await page.locator("#assetPreviewImage").getAttribute("src"),/monster-stone-wolf-8way\.svg$/,"the guardian must reuse the validated stone-wolf sprite sheet");
  assert.match(await page.locator("#assetPreviewMeta").textContent(),/首领形态/);
  await page.getByRole("button",{name:/山神祠/}).click();
  assert.match(await page.locator("#assetPreviewImage").getAttribute("src"),/mountain-shrine\.svg$/,"shrine selection must preview its independent object art");
  await page.getByRole("button",{name:/灵泉/}).click();
  assert.match(await page.locator("#assetPreviewImage").getAttribute("src"),/spirit-spring\.svg$/,"spring selection must preview its independent object art");
  await page.getByRole("button",{name:/旧木匣/}).click();
  assert.match(await page.locator("#assetPreviewImage").getAttribute("src"),/old-wood-chest\.svg$/,"chest selection must preview its independent object art");
  await page.getByRole("button",{name:/灵息草/}).first().click();
  assert.match(await page.locator("#assetPreviewImage").getAttribute("src"),/spirit-herb\.svg$/,"collectible selection must preview the original herb art");
  await page.getByRole("button",{name:/玄清道人/}).click();
  await page.locator("#objectX").fill("310");
  await page.locator("#objectY").fill("386");
  await page.getByRole("button",{name:"应用对象位置"}).click();

  // A changed shape and offset must affect the runtime collision query, not
  // merely appear in the serialized editor document.
  await page.getByRole("button",{name:/玄清道人/}).click();
  await page.locator("#collisionShape").selectOption("rect");
  await page.locator("#collisionWidth").fill("24");
  await page.locator("#collisionHeight").fill("20");
  await page.locator("#anchorPointX").fill("20");
  await page.locator("#anchorPointY").fill("0");
  await page.locator("#offsetX").fill("10");
  await page.locator("#offsetY").fill("0");
  await page.getByRole("button",{name:"应用碰撞设置"}).click();
  assert.deepEqual(await page.evaluate(()=>appearanceCalls.collider),[340,386,24,20]);
  const appliedBeforeInvalid=await page.evaluate(()=>localStorage.getItem("shanhai-wendao-world-config-v3"));
  await page.locator("#displayAnchorX").fill("1.5");
  await page.locator("#shadowOpacity").fill("0.45");
  assert.equal(await page.evaluate(()=>JSON.parse(localStorage.getItem("shanhai-wendao-world-config-v3-draft")).collisionPolicies.find(p=>p.id==="npc").shadow.opacity),.45,
    "valid shadow edits must remain independent of an out-of-range display anchor");
  await page.getByRole("button",{name:"保存并应用"}).click();
  assert.equal(await page.locator("#saveState").textContent(),"外观数值无效，未应用");
  assert.equal(await page.locator("#appearanceError").isVisible(),true);
  assert.equal(await page.evaluate(()=>document.activeElement.id),"displayAnchorX");
  assert.equal(await page.evaluate(()=>localStorage.getItem("shanhai-wendao-world-config-v3")),appliedBeforeInvalid);
  await page.locator("#runGame").click();
  assert.equal(context.pages().length,1,"invalid appearance must block opening the game");
  assert.equal(await page.evaluate(()=>document.activeElement.id),"displayAnchorX");
  await page.locator("#displayAnchorX").fill("0.25");
  assert.equal(await page.locator("#appearanceError").isVisible(),false);

  await page.locator("#displayAnchorY").fill("0.5");
  await page.locator("#shadowX").fill("40");
  await page.locator("#shadowY").fill("16");
  await page.locator("#shadowScaleX").fill("0.75");
  await page.locator("#shadowScaleY").fill("0.2");
  await page.locator("#shadowOpacity").fill("0.5");
  await page.locator("#shadowBlur").fill("4");
  const expectedSprite=[298,356,48,60],expectedShadow=[350,402,18,6,0.5,"blur(4px)"];
  assert.deepEqual(await page.evaluate(()=>appearanceCalls.npc),expectedSprite,"display anchor must redraw the sprite immediately");
  assert.deepEqual(await page.evaluate(()=>appearanceCalls.shadow),expectedShadow,"shadow edits must redraw immediately");
  await page.evaluate(()=>delete appearanceCalls.shadow);
  await page.locator("#shadowEnabled").uncheck();
  assert.equal(await page.evaluate(()=>appearanceCalls.shadow),undefined,"disabled shadow must stop drawing");
  await page.locator("#shadowEnabled").check();
  await page.reload({waitUntil:"networkidle"});
  await page.getByRole("button",{name:"碰撞调校"}).click();
  await page.getByRole("button",{name:/玄清道人/}).click();
  assert.equal(await page.locator("#displayAnchorX").inputValue(),"0.25");
  assert.equal(await page.locator("#shadowBlur").inputValue(),"4");
  fs.mkdirSync(path.join(sourceRoot,"artifacts"),{recursive:true});
  await page.screenshot({path:path.join(sourceRoot,"artifacts","editor-appearance.png")});
  await page.getByRole("button",{name:"保存并应用"}).click();
  const savedWorld=await page.evaluate(()=>JSON.parse(localStorage.getItem("shanhai-wendao-world-config-v3")));
  const collision=savedWorld.collisionPolicies.find(p=>p.id==="rock-west-1");
  assert.equal(collision.offset.x,2,"collision offset must persist per object");
  assert.equal(savedWorld.locations.npc.x,310,"object placement must update the game entity");
  assert.equal(savedWorld.collisionPolicies.find(p=>p.id==="npc").position.x,310,"object placement must move its collider with it");

  await page.goto("http://127.0.0.1:"+port+"/index.html",{waitUntil:"networkidle"});
  assert.equal(await page.evaluate(()=>window.ShGameWorld.collisionPolicies.find(p=>p.id==="rock-west-1").offset.x),2,"runtime collider must use the saved per-object offset");
  assert.equal(await page.evaluate(()=>window.ShGameWorld.locations.npc.x),310,"game runtime must use the edited NPC position");
  assert.equal(await page.evaluate(()=>window.ShGameWorld.collisionPolicies.find(p=>p.id==="npc").position.x),310,"game runtime must keep the NPC collider aligned");
  assert.equal(await page.evaluate(()=>window.ShGameWorld.collisionPolicies.find(p=>p.id==="npc").anchorPoint.x),20,"runtime must use the edited local anchor");
  assert.equal(await page.evaluate(()=>window.ShGameWorld.isBlocked(325,396,1)),false,"anchor point must shift the rectangle away from the object origin");
  assert.equal(await page.evaluate(()=>window.ShGameWorld.collisionPolicies.find(p=>p.id==="npc").shape),"rect",
    "game runtime must consume the edited collider shape");
  assert.equal(await page.evaluate(()=>window.ShGameWorld.isBlocked(310,396,1)),false,
    "the old NPC footprint must become walkable after the collider is offset");
  assert.equal(await page.evaluate(()=>window.ShGameWorld.isBlocked(350,396,1)),true,
    "the new rectangle footprint must block the runtime collision query");
  await page.reload({waitUntil:"networkidle"});
  await page.getByRole("button",{name:/开始修行/}).click();
  await page.waitForFunction(()=>appearanceCalls.npc&&appearanceCalls.shadow);
  assert.deepEqual(await page.evaluate(()=>appearanceCalls.npc),expectedSprite,"reloaded game must render the edited sprite");
  assert.deepEqual(await page.evaluate(()=>appearanceCalls.shadow),expectedShadow,"reloaded game must render the edited shadow");
  await page.screenshot({path:path.join(sourceRoot,"artifacts","runtime-appearance.png")});
  const moved=await page.evaluate(()=>window.ShGameWorld.moveCircle(320,396,40,0,window.ShGameWorld.playerRadius));
  assert.ok(moved.x<340&&moved.x>320,"keyboard movement resolver must stop at the relocated runtime collider");
  await page.goto("http://127.0.0.1:"+port+"/editor.html",{waitUntil:"networkidle"});
  const spawn={x:235,y:410};
  await page.locator("#spawnX").fill(String(spawn.x));
  await page.locator("#spawnY").fill("59");
  await page.getByRole("button",{name:"应用出生点"}).click();
  assert.match(await page.locator("#validationMessages").textContent(),/玩家出生点被地图或碰撞体阻挡|player spawn is blocked/);
  await page.locator("#spawnY").fill(String(spawn.y));
  await page.getByRole("button",{name:"应用出生点"}).click();
  await page.getByRole("button",{name:"碰撞调校"}).click();
  await page.getByRole("button",{name:/雾尾灵狐/}).click();
  await page.locator("#objectX").fill("235");
  // Keep the fox outside its attack range so this assertion exercises pursuit,
  // not the higher-priority telegraph/wind-up state machine.
  await page.locator("#objectY").fill("250");
  await page.getByRole("button",{name:"应用对象位置"}).click();
  await page.locator("#collisionShape").selectOption("circle");
  await page.locator("#collisionRadius").fill("18");
  await page.locator("#anchorPointY").fill("3");
  await page.locator("#offsetY").fill("2");
  await page.getByRole("button",{name:"应用碰撞设置"}).click();
  await page.getByRole("button",{name:"保存并应用"}).click();
  await page.clock.install();
  await page.goto("http://127.0.0.1:"+port+"/index.html?test=1",{waitUntil:"networkidle"});
  await page.clock.pauseAt(new Date(await page.evaluate(()=>Date.now()+1000)));
  await page.getByRole("button",{name:/开始修行/}).click();
  const overlay=page.getByRole("button",{name:"碰撞轮廓"});
  assert.equal(await overlay.getAttribute("aria-pressed"),"false");
  assert.deepEqual(await page.evaluate(()=>window.collisionOutlines),[]);
  await overlay.click();
  const snapshot=()=>page.evaluate(()=>window.__GAME_TEST__.snapshot());
  const fox=state=>state.enemies.find(enemy=>enemy.id==="mist-fox");
  await waitForSnapshot(page,snapshot,state=>fox(state).y>275,{
    timeoutMs:5000,frameMs:16,description:"configured enemy pursuit despite its own collider"
  });
  const live=await snapshot();
  assert.deepEqual({x:live.player.x,y:live.player.y},spawn,"the game starts at the scene editor spawn");
  assert.ok(fox(live).y>275,"configured enemy still chases the player despite its own collider");
  const footprints=await page.evaluate(enemy=>{
    const world=window.ShGameWorld,objects=new Map([[enemy.id,enemy]]);
    return [world.isBlocked(235,320,1,{objects}),world.isBlocked(enemy.x,enemy.y+5,1,{objects})];
  },fox(live));
  assert.deepEqual(footprints,[false,true],"the spawn footprint clears and collision follows the anchor plus offset");
  const outlines=()=>page.evaluate(()=>window.collisionOutlines);
  const initialOutlines=await outlines();
  assert.ok(initialOutlines.some(shape=>shape.layer==="player"&&String(shape.geometry)===[live.player.x,live.player.y,12].join(",")),"player outline uses its movement radius");
  assert.ok(initialOutlines.some(shape=>shape.layer==="terrain"&&String(shape.geometry)==="528,144,48,48"),"water collision is shown");
  assert.ok(!initialOutlines.some(shape=>shape.layer==="terrain"&&String(shape.geometry)==="240,384,48,48"),"walkable ground stays unmarked");
  const same=(value,expected)=>Math.abs(value-expected)<1e-4;
  const foxOutline=initialOutlines.find(shape=>shape.type==="circle"&&shape.geometry[2]===18&&same(shape.geometry[0],fox(live).x));
  assert.ok(foxOutline&&same(foxOutline.geometry[1],fox(live).y+5),"the circle uses the live enemy origin plus anchor and offset");
  assert.ok(same(foxOutline.translation[0],-live.camera.x)&&same(foxOutline.translation[1],-live.camera.y),"the overlay scrolls with the camera");
  assert.ok(initialOutlines.some(shape=>shape.type==="rect"&&String(shape.geometry)==="340,386,24,20"),"the NPC rectangle uses the saved policy");
  await page.screenshot({path:path.join(sourceRoot,"artifacts","object-collision-overlay.png")});
  const radius=await page.evaluate(()=>window.ShGameWorld.playerRadius);
  let blocked=null;
  await page.keyboard.down("w");
  try{
    // Follow the moving enemy until the real movement resolver reaches its
    // live collider. A fixed 350ms interval only moved partway to the edge.
    for(let frame=0;frame<240;frame++){
      await advanceSimulation(page,16,16);
      const state=await snapshot(),enemy=fox(state);
      const edge=enemy.y+5+18+radius;
      const clearance=state.player.y-edge;
      if(state.input.up&&!state.player.moving&&clearance>=-.01&&clearance<=3.1){
        blocked=state;
        break;
      }
    }
    assert.ok(blocked,"real keyboard input must reach the moving collider edge; last snapshot="+JSON.stringify(await snapshot()));
    const edge=fox(blocked).y+5+18+radius;
    assert.ok(blocked.player.y>=edge-.01&&blocked.player.y<=edge+3.1,
      "real input must stop within one 16ms movement step of the live collider boundary; player="+blocked.player.y+" edge="+edge);
    const collisionProbe=await page.evaluate(({state,radius})=>{
      const world=window.ShGameWorld,objects=new Map(state.enemies.map(enemy=>[enemy.id,enemy]));
      return {
        currentBlocked:world.isBlocked(state.player.x,state.player.y,radius,{objects}),
        nextStepBlocked:world.isBlocked(state.player.x,state.player.y-3,radius,{objects}),
        enemyBlocked:world.objectBlocksCircle("mist-fox",state.player.x,state.player.y-3,radius,objects.get("mist-fox"))
      };
    },{state:blocked,radius});
    assert.deepEqual(collisionProbe,{currentBlocked:false,nextStepBlocked:true,enemyBlocked:true},
      "the player must be clear now, while the next real movement step is blocked by the live fox collider");
    assert.equal(blocked.input.up,true,"the movement key must still be held when collision stops displacement");
    assert.equal(blocked.player.moving,false,"the player must stop because the live collider blocks the next movement step");
    // Keep the key held after contact: continued real input must not tunnel
    // through the moving collider on later animation frames.
    await advanceSimulation(page,250);
    const held=await snapshot();
    assert.ok(Math.hypot(held.player.x-blocked.player.x,held.player.y-blocked.player.y)<=.5,
      "continued keyboard input must not penetrate the moving collider; before="+JSON.stringify(blocked.player)+" after="+JSON.stringify(held.player));
    assert.equal(held.player.moving,false,"blocked movement remains stationary while input is held");
  }finally{
    await page.keyboard.up("w");
  }
  const hpAtColliderEdge=(await snapshot()).player.hp;
  for(let frame=0;frame<24;frame++){
    if((await snapshot()).player.hp<hpAtColliderEdge)break;
    await advanceSimulation(page,100);
  }
  const attackedAtColliderEdge=await snapshot();
  assert.ok(attackedAtColliderEdge.player.hp<hpAtColliderEdge,
    "the enemy must complete a telegraphed attack against a stationary player at its configured collider edge; hp="+hpAtColliderEdge+"→"+attackedAtColliderEdge.player.hp+"; enemy="+JSON.stringify(fox(attackedAtColliderEdge)));
  await page.getByRole("button",{name:"存档",exact:true}).click();
  await page.getByRole("button",{name:"保存修为"}).click();
  await page.getByRole("button",{name:"存档",exact:true}).click();
  await page.getByRole("button",{name:"读取存档"}).click();
  assert.match(await page.locator("#toast").textContent(),/读取成功/);
  const testSaveFixtures=process.argv.includes("--save-fixtures");
  const contact=testSaveFixtures?await readGameSave(page):null;
  await page.keyboard.press("j");
  await advanceSimulation(page,320);
  await page.keyboard.press("j");
  await advanceSimulation(page,32);
  assert.equal(fox(await snapshot()).alive,false);
  assert.equal((await outlines()).some(shape=>shape.type==="circle"&&shape.geometry[2]===18&&same(shape.geometry[0],fox(live).x)),false,"the defeated enemy outline disappears");
  await page.keyboard.down("w");
  await advanceSimulation(page,270);
  await page.keyboard.up("w");
  assert.ok((await snapshot()).player.y<fox(blocked).y+5,"defeated enemy must no longer block real movement");
  if(testSaveFixtures){
    const {key:saveKey,save:contactSave}=contact;
    async function defeatFrom(save,{reload=false,blockedSpawn=false}={}){
      save.player.hp=1;
      await writeGameSave(page,saveKey,save);
      if(reload){
        await page.reload();
        await page.waitForFunction(()=>window.__GAME_TEST__?.snapshot().sceneAssetsReady);
        await page.getByRole("button",{name:/开始修行/}).click();
        await page.waitForFunction(()=>window.__GAME_TEST__.snapshot().mode==="exploration");
        if(blockedSpawn){
          const blocked=await page.evaluate(spawn=>window.ShGameWorld.isBlocked(spawn.x,spawn.y,window.ShGameWorld.playerRadius),spawn);
          assert.equal(blocked,true,"the static NPC collider fixture must block the authored spawn before loading the save");
        }
      }
      await page.getByRole("button",{name:"存档",exact:true}).click();
      await page.getByRole("button",{name:"读取存档"}).click();
      assert.equal((await snapshot()).player.hp,1,"the lethal-hit fixture must load before the enemy attacks");
      const recovered=await waitForSnapshot(page,snapshot,state=>state?.player?.hp>1,{
        timeoutMs:5000,frameMs:16,description:"lethal enemy hit and defeat recovery"
      });
      assert.equal(recovered.player.hp,55,"a lethal hit must restore the documented recovery HP");
      return recovered;
    }
    const regular=await defeatFrom(structuredClone(contactSave));
    assert.deepEqual({x:regular.player.x,y:regular.player.y},spawn,"defeat returns to the edited spawn");
    const obstructed=structuredClone(contactSave);
    Object.assign(obstructed.player,{x:235,y:510});
    // Keep the wolf close enough to attack from the south side of the static
    // spawn blocker; the fox is intentionally allowed to remain behind it.
    Object.assign(obstructed.enemies.find(e=>e.id==="stone-wolf"),{x:235,y:480});
    // This scenario needs a stationary obstacle at the authored spawn. A
    // dormant flag on a normal enemy is not part of the save contract: loadGame
    // deliberately derives dormancy only for the sealed guardian. Move the
    // static NPC collider in the test world config instead of relying on an
    // unsupported dormant-enemy fixture that the live AI can immediately move.
    const originalWorldConfig=await page.evaluate(()=>localStorage.getItem(window.ShGameWorld.worldConfigKey));
    assert.ok(originalWorldConfig,"the editor world configuration must be persisted before the respawn fixture");
    await page.evaluate(spawn=>{
      const world=window.ShGameWorld;
      const config=JSON.parse(localStorage.getItem(world.worldConfigKey));
      config.locations.npc={...config.locations.npc,x:spawn.x,y:spawn.y};
      const policy=config.collisionPolicies.find(item=>item.id==="npc");
      policy.position={x:spawn.x,y:spawn.y};
      policy.anchorPoint={x:0,y:0};
      policy.offset={x:0,y:0};
      policy.shape="rect";
      policy.width=24;
      policy.height=20;
      localStorage.setItem(world.worldConfigKey,JSON.stringify(config));
    },spawn);
    const recovered=await defeatFrom(obstructed,{reload:true,blockedSpawn:true});
    const clearance=await page.evaluate(({state,spawn})=>{
      const world=window.ShGameWorld,objects=new Map(state.enemies.map(e=>[e.id,e]));
      const {x,y}=state.player;
      return [world.isBlocked(spawn.x,spawn.y,world.playerRadius,{objects}),
        world.isBlocked(x,y,world.playerRadius,{objects}),Math.hypot(x-spawn.x,y-spawn.y)];
    },{state:recovered,spawn});
    assert.deepEqual(clearance.slice(0,2),[true,false],"live collision must reject the nominal spawn and allow the fallback");
    assert.ok(clearance[2]>0&&clearance[2]<=96,"fallback remains within two tiles of the edited spawn");
    await page.evaluate(raw=>localStorage.setItem(window.ShGameWorld.worldConfigKey,raw),originalWorldConfig);
  }
  if(await overlay.getAttribute("aria-pressed")==="false")await overlay.click();
  await advanceSimulation(page,32);
  assert.equal(await overlay.getAttribute("aria-pressed"),"true","the collision overlay must be enabled before testing its removal");
  await overlay.click();
  await advanceSimulation(page,32);
  assert.equal(await overlay.getAttribute("aria-pressed"),"false");
  assert.deepEqual(await outlines(),[],"turning off the overlay removes every outline");
  await page.clock.resume();
  await page.goto("http://127.0.0.1:"+port+"/editor.html",{waitUntil:"networkidle"});
  assert.equal(await page.locator("#runGame").getAttribute("href"),"./index.html","map mode runs the normal game");
  await page.getByRole("button",{name:"碰撞调校"}).click();
  await page.getByRole("button",{name:/玄清道人/}).click();
  await page.locator("#collisionWidth").fill("26");
  await page.getByRole("button",{name:"应用碰撞设置"}).click();
  const [preview]=await Promise.all([context.waitForEvent("page"),page.locator("#runGame").click()]);
  try{
    await preview.getByRole("button",{name:/开始修行/}).click();
    assert.equal(new URL(preview.url()).searchParams.get("collision"),"1");
    assert.equal(await preview.getByRole("button",{name:"碰撞轮廓"}).getAttribute("aria-pressed"),"true");
    await preview.waitForFunction(()=>window.collisionOutlines.some(shape=>shape.type==="rect"&&String(shape.geometry)==="340,386,26,20"));
  }finally{await preview.close();}
  assert.deepEqual(errors,[],"editor and game must not throw browser runtime errors");
  if(testSaveFixtures)console.log("PASS: defeat recovery and blocked-spawn fallback fixtures.");
  process.stdout.write("PASS: editor map painting, local draft, applied config, runtime reload, independent display and collision anchors, live per-object shadow, moving enemy collision, camera-aligned collision overlay and editor launch, removal on enemy defeat, authored spawn, navigation.\n");
}finally{
  await context.close();await browser.close();await new Promise(resolve=>server.close(resolve));
}
