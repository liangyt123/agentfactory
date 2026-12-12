import assert from "node:assert/strict";
import fs from "node:fs";
import http from "node:http";
import path from "node:path";
import {fileURLToPath} from "node:url";
import {chromium} from "playwright";
import {PNG} from "pngjs";
import world from "../world.js";

const root=path.resolve(path.dirname(fileURLToPath(import.meta.url)),"..");
// Browsers can display a truncated PNG without raising a page error. Decode
// the art used by the main flow before taking screenshots.
for(const asset of ["sprites/player-ink-8way.png","ground/stream-clearing.png","objects/stream-stele.png","battle/hanli.png","battle/qingyi.png","battle/mountain-wolf.png","battle/xuanqing-restored.png","battle/mist-fox-restored.png"]){
  assert.doesNotThrow(()=>PNG.sync.read(fs.readFileSync(path.join(root,"assets",asset))),`main-flow art must decode completely: ${asset}`);
}
const artifacts=process.env.GAMECHECK_OUTPUT || path.join(root,"artifacts");
fs.mkdirSync(artifacts,{recursive:true});
const mime={".html":"text/html",".js":"text/javascript",".mjs":"text/javascript",".css":"text/css",".png":"image/png",".jpg":"image/jpeg",".webp":"image/webp",".svg":"image/svg+xml",".json":"application/json"};
const server=http.createServer((request,response)=>{
  const pathname=decodeURIComponent(new URL(request.url,"http://localhost").pathname);
  const file=path.resolve(root,pathname==="/"?"index.html":"."+pathname);
  if(!file.startsWith(root+path.sep)&&file!==root){response.writeHead(403);response.end("forbidden");return;}
  fs.readFile(file,(error,content)=>{
    if(error){response.writeHead(404);response.end("not found");return;}
    response.writeHead(200,{"content-type":mime[path.extname(file)]||"application/octet-stream"});response.end(content);
  });
});
const port=await new Promise(resolve=>server.listen(0,"127.0.0.1",()=>resolve(server.address().port)));
const browser=await chromium.launch({headless:true,...(process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH?{executablePath:process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH}:{})});
const page=await browser.newPage({viewport:{width:1440,height:810},hasTouch:true});
const errors=[];
page.on("pageerror",error=>errors.push(error.message));
page.on("console",message=>{if(message.type()==="error")errors.push(message.text());});
try{
  await page.goto(`http://127.0.0.1:${port}/`);
  await page.getByRole("button",{name:"开始游戏"}).waitFor({state:"visible"});
  assert.equal(await page.getByRole("button",{name:"继续存档"}).isDisabled(),true,"Continue is locked before a first save");
  await page.screenshot({path:path.join(artifacts,"menu-main.png")});
  await page.locator("#titleSettingsBtn").click();
  await page.locator("#settingsPanel").getByRole("button",{name:"显示碰撞轮廓"}).waitFor({state:"visible"});
  await page.locator("#settingsPanel").getByRole("button",{name:"关闭设置"}).click();

  await page.getByRole("button",{name:"开始游戏"}).click();
  await page.locator('[data-hero="qingyi"]').click();
  for(const selector of [".portrait-one",".portrait-two",".portrait-three"]){
    const image=await page.locator(selector).evaluate(element=>getComputedStyle(element).backgroundImage);
    assert.match(image,/assets\/battle\/(hanli|qingyi|xuanqing-restored)\.png/,"each playable character choice must render its complete illustrated portrait");
  }
  await page.screenshot({path:path.join(artifacts,"menu-characters.png")});
  await page.getByRole("button",{name:/下一步：灵根/}).click();
  await page.locator('[data-root="water"]').click();
  await page.screenshot({path:path.join(artifacts,"menu-spirit-root.png")});
  await page.getByRole("button",{name:/踏入青岚谷/}).click();
  await page.locator("#heroName").waitFor({state:"visible"});
  assert.equal(await page.locator("#heroName").textContent(),"青衣行者");
  await page.waitForTimeout(180);
  await page.screenshot({path:path.join(artifacts,"hud-first-entry.png")});
  await page.keyboard.press("e");
  await page.locator("#dialogue").waitFor({state:"visible"});
  assert.equal(await page.locator("#dialogueName").textContent(),"玄清道人");
  await page.screenshot({path:path.join(artifacts,"journey-main-quest.png")});
  await page.getByRole("button",{name:/继续/}).last().click();
  await page.locator("#dialogue").waitFor({state:"hidden"});
  assert.equal(await page.locator("#questState").textContent(),"进行中","first main quest must be accepted through dialogue");
  // Enter and leave the connected stream region through normal player input.
  await page.keyboard.down("ArrowLeft");
  await page.waitForFunction(()=>document.querySelector("#game").dataset.playerMoving==="true",null,{timeout:5000});
  const valleyFrame=await page.locator("#game").getAttribute("data-player-frame");
  await page.waitForFunction(frame=>document.querySelector("#game").dataset.playerMoving==="true"&&document.querySelector("#game").dataset.playerFrame!==frame,valleyFrame,{timeout:5000});
  await page.keyboard.up("ArrowLeft");
  await page.keyboard.press("e");
  await page.locator("#streamRegion").waitFor({state:"visible"});
  assert.equal(await page.locator("body").getAttribute("data-region"),"stream");
  await page.screenshot({path:path.join(artifacts,"journey-map-transition.png")});
  await page.evaluate(async()=>{const img=new Image();img.src="./assets/ground/stream-clearing.png";await img.decode();});
  const regionBefore=await page.locator("#streamCanvas").screenshot();
  await page.keyboard.down("ArrowRight");
  await page.waitForFunction(()=>document.querySelector("#streamCanvas").dataset.playerMoving==="true",null,{timeout:5000});
  const streamFrame=await page.locator("#streamCanvas").getAttribute("data-player-frame");
  if(process.env.GAMECHECK_OUTPUT)await page.screenshot({path:path.join(artifacts,"region-walk-1.png")});
  await page.waitForFunction(frame=>document.querySelector("#streamCanvas").dataset.playerMoving==="true"&&document.querySelector("#streamCanvas").dataset.playerFrame!==frame,streamFrame,{timeout:5000});
  if(process.env.GAMECHECK_OUTPUT)await page.screenshot({path:path.join(artifacts,"region-walk-2.png")});
  await page.keyboard.up("ArrowRight");
  const regionAfter=await page.locator("#streamCanvas").screenshot();
  assert.notDeepEqual(regionAfter,regionBefore,"movement changes the connected area view");
  await page.keyboard.down("ArrowUp");
  await page.waitForFunction(()=>Number(document.querySelector("#streamCanvas").dataset.playerY)<=330,null,{timeout:8000});
  await page.keyboard.up("ArrowUp");
  await page.keyboard.down("ArrowRight");
  await page.waitForFunction(()=>Number(document.querySelector("#streamCanvas").dataset.playerX)>=735,null,{timeout:10000});
  await page.keyboard.up("ArrowRight");
  await page.keyboard.down("ArrowUp");
  await page.waitForFunction(()=>Number(document.querySelector("#streamCanvas").dataset.playerY)<=285,null,{timeout:8000});
  await page.keyboard.up("ArrowUp");
  await page.keyboard.press("e");
  assert.match(await page.locator("#streamMessage").textContent(),/碑文/,"normal input must reach and inspect the landmark across the ford");
  await page.screenshot({path:path.join(artifacts,"journey-map-transition.png")});
  await page.getByRole("button",{name:"返回青岚谷"}).click();
  await page.locator("#streamRegion").waitFor({state:"hidden"});
  assert.equal(await page.locator("body").getAttribute("data-region"),null);
  fs.writeFileSync(path.join(artifacts,"journey-map-transition.json"),JSON.stringify({from:"青岚谷",to:"听泉溪",entry:"keyboard movement and E",movement:"keyboard crossed ford and inspected stele",return:"return button",scope:"connected area prototype"},null,2)+"\n");
  await page.keyboard.down("ArrowRight");await page.waitForTimeout(220);await page.keyboard.up("ArrowRight");

  // Walk from the starting point to the resident using ordinary directional input.
  // Give the browser timing margin because screenshots/CI can pause animation frames
  // while a key is held; the original tightly timed route intermittently missed range.
  const walkFor=async(key,duration)=>{await page.keyboard.down(key);await page.waitForTimeout(duration);await page.keyboard.up(key);await page.waitForTimeout(120);};
  // Plan using the production collision resolver and execute only keyboard input.
  const target=world.locations.residents.find(person=>person.id==="resident-liuqing");
  assert.ok(target,"resident must exist");
  const position=()=>page.locator("#game").evaluate(element=>({x:Number(element.dataset.playerX),y:Number(element.dataset.playerY)}));
  const distance=(a,b)=>Math.hypot(a.x-b.x,a.y-b.y);
  const goalRadius=target.interactionRadius-12;
  for(let attempt=0;attempt<6;attempt++){
    const start=await position();
    assert.ok(Number.isFinite(start.x)&&Number.isFinite(start.y),"renderer must publish position");
    if(distance(start,target)<=goalRadius)break;
    const route=world.findPath(start,target,goalRadius-6);
    assert.ok(route?.length>1,"no collision-safe route to resident from "+JSON.stringify(start));
    let blocked=false;
    for(const waypoint of route.slice(1)){
      for(let correction=0;correction<10;correction++){
        const current=await position();
        if(distance(current,waypoint)<=5)break;
        const dx=waypoint.x-current.x,dy=waypoint.y-current.y;
        const held=[];
        if(Math.abs(dx)>3)held.push(dx>0?"ArrowRight":"ArrowLeft");
        if(Math.abs(dy)>3)held.push(dy>0?"ArrowDown":"ArrowUp");
        if(!held.length)break;
        try{
          for(const key of held)await page.keyboard.down(key);
          await page.waitForTimeout(Math.max(20,Math.min(55,distance(current,waypoint)/168*1000)));
        }finally{
          for(const key of held)await page.keyboard.up(key);
        }
        await page.waitForTimeout(40);
        const next=await position();
        if(distance(current,next)<.5){blocked=true;break;}
      }
      if(blocked||distance(await position(),waypoint)>8)break;
    }
  }
  const arrival=await position();
  assert.ok(distance(arrival,target)<=goalRadius,"keyboard navigation did not reach resident: "+JSON.stringify(arrival));
  await page.keyboard.press("e");
  await page.locator("#dialogue").waitFor({state:"visible",timeout:5000});
  assert.equal(await page.locator("#dialogueName").textContent(),"柳青");
  assert.notEqual(await page.locator("#dialogueAvatar").evaluate(element=>getComputedStyle(element).backgroundImage),"none","resident dialogue must show its illustrated portrait");
  await page.screenshot({path:path.join(artifacts,"story-herbalist-dialogue.png")});
  await page.getByRole("button",{name:/继续/}).last().click();
  await page.keyboard.down("ArrowRight");await page.waitForTimeout(900);await page.keyboard.up("ArrowRight");
  await page.locator("#battleOverlay").waitFor({state:"visible"});
  await page.screenshot({path:path.join(artifacts,"battle-encounter.png")});
  if(process.env.GAMECHECK_OUTPUT){
    // Observe the battle without providing an attack, then try normal movement.
    // A still portrait alone does not prove the hidden simulation is turn based.
    const hpBefore=await page.locator("#battlePlayerHp").textContent();
    await page.waitForTimeout(2500);
    const hpAfter=await page.locator("#battlePlayerHp").textContent();
    const heroBefore=await page.locator("#battleHeroImage").boundingBox();
    await page.screenshot({path:path.join(artifacts,"experience-battle-before.png")});
    await page.keyboard.down("ArrowLeft");await page.waitForTimeout(600);await page.keyboard.up("ArrowLeft");
    const heroAfter=await page.locator("#battleHeroImage").boundingBox();
    await page.screenshot({path:path.join(artifacts,"experience-battle-after.png")});
    const worldData=world.defaultConfig();
    const terrainCounts={};for(const row of worldData.map)for(const tile of row)terrainCounts[tile]=(terrainCounts[tile]||0)+1;
    const transitionObserved=fs.existsSync(path.join(artifacts,"journey-map-transition.json"));
    const visibleMovement=Boolean(heroBefore&&heroAfter&&Math.abs(heroAfter.x-heroBefore.x)>4);
    const experience={schema:"shanhai-main-flow-experience/v1",scope:"initial main-flow encounter and default map data",observations:{terrainCounts,playerHpBeforeIdle:hpBefore,playerHpAfterIdle:hpAfter,heroXBefore:heroBefore?.x,heroXAfter:heroAfter?.x},findings:[
      {id:"map-connectivity",status:transitionObserved?"uncertain":"failed",evidence:transitionObserved?"Real input entered and exited 听泉溪; see journey-map-transition.json and screenshot":"No verified second-area traversal in this run",impact:"The connected area is a small prototype; its depth and variety require review."},
      {id:"combat-spatial-feedback",status:visibleMovement?"uncertain":"failed",evidence:visibleMovement?"Portrait moved during the movement probe; spatial action still requires review":"The battle hero did not visibly move after holding left; compare experience-battle-before.png and experience-battle-after.png",impact:visibleMovement?"Movement is shown through scaled portrait offsets; timing and spatial clarity still need review.":"The fixed battle scene does not show positioning or dodging, making real-time combat read as a command screen."},
      {id:"terrain-experience",status:"uncertain",evidence:"Default tile counts and starting/encounter screenshots only; no full-map traversal",impact:"Tile types alone do not establish distinct biomes or exploration variety."}
    ]};
    experience.status=experience.findings.some(item=>item.status==="failed")?"failed":"incomplete";
    fs.writeFileSync(path.join(artifacts,"experience.json"),JSON.stringify(experience,null,2)+"\n");
    assert.ok(visibleMovement,"real movement must visibly displace the battle hero");
    const farHp=await page.locator("#battleEnemyHp").textContent();
    await page.keyboard.press("j");await page.waitForTimeout(100);
    assert.equal(await page.locator("#battleEnemyHp").textContent(),farHp,"melee must miss when out of range");
    await page.keyboard.down("ArrowRight");await page.waitForTimeout(650);await page.keyboard.up("ArrowRight");
    await page.waitForTimeout(200);

    // Review the actual encounter at mobile size and exercise its visible
    // touch action, then return to desktop for the existing keyboard check.
    await page.setViewportSize({width:390,height:844});
    const mobileBattle=page.locator("#battleOverlay");
    await mobileBattle.getByRole("button",{name:/御剑斩/}).waitFor({state:"visible"});
    for(const button of await mobileBattle.locator(".battle-actions button").all()){
      const box=await button.boundingBox();
      assert.ok(box && box.x>=0 && box.y>=0 && box.x+box.width<=390 && box.y+box.height<=844,"mobile battle controls stay in view");
    }
    await page.screenshot({path:path.join(artifacts,"mobile-battle-encounter.png")});
    const before=Number((await page.locator("#battleEnemyHp").textContent()).split(" / ")[0]);
    const attackBox=await mobileBattle.getByRole("button",{name:/御剑斩/}).boundingBox();
    await page.touchscreen.tap(attackBox.x+attackBox.width/2,attackBox.y+attackBox.height/2);
    await page.waitForTimeout(100);
    const after=Number((await page.locator("#battleEnemyHp").textContent()).split(" / ")[0]);
    assert.ok(after<before,"mobile attack button must damage the enemy");
    await page.screenshot({path:path.join(artifacts,"mobile-battle-attack.png")});
    const heroMobileBefore=await page.locator("#battleHeroImage").boundingBox();
    const dpad=await page.getByRole("button",{name:"向左"}).boundingBox();
    await page.mouse.move(dpad.x+dpad.width/2,dpad.y+dpad.height/2);await page.mouse.down();await page.waitForTimeout(350);await page.mouse.up();
    const heroMobileAfter=await page.locator("#battleHeroImage").boundingBox();
    assert.ok(Math.abs(heroMobileAfter.x-heroMobileBefore.x)>4,"mobile battle movement must be visible");
    await page.setViewportSize({width:1440,height:810});
    await page.waitForTimeout(800);
  }
  assert((await page.locator("#battleHeroImage").getAttribute("src")).includes("assets/battle/qingyi.png"));
  assert((await page.locator("#battleEnemyPortrait").evaluate(el=>el.style.backgroundImage)).includes("assets/battle/mist-fox-restored.png"));
  const enemyHpBefore=Number((await page.locator("#battleEnemyHp").textContent()).split(" / ")[0]);
  await page.keyboard.press("k");await page.waitForTimeout(100);
  const enemyHpAfter=Number((await page.locator("#battleEnemyHp").textContent()).split(" / ")[0]);
  assert.ok(enemyHpAfter<enemyHpBefore,"normal spell input should damage the encountered enemy");
  await page.screenshot({path:path.join(artifacts,"battle-spell-hit.png")});
  if(process.env.GAMECHECK_OUTPUT){
    await page.waitForTimeout(120);
    await page.screenshot({path:path.join(artifacts,"battle-spell-followup.png")});
    await page.waitForTimeout(180);
    await page.screenshot({path:path.join(artifacts,"battle-spell-recovery.png")});
  }
  await page.locator("#battleOverlay").getByRole("button",{name:/暂避锋芒/}).click();
  await page.locator("#battleOverlay").waitFor({state:"hidden"});
  await page.waitForTimeout(350);
  assert.equal(await page.locator("body").getAttribute("data-game-mode"),"exploration","retreat grants time to leave even when other enemies are nearby");
  // Retreat returns the player to the encounter point. Move back along the
  // approach path before opening the journal so another nearby enemy cannot
  // immediately start a new encounter while the player remains stationary.
  await walkFor("ArrowLeft",900);
  assert.equal(await page.locator("body").getAttribute("data-game-mode"),"exploration","the retreat route must end outside combat");
  await page.getByRole("button",{name:/任务日志/}).click();
  await page.getByText("药香里的异脉 · 柳青").waitFor({state:"visible"});
  await page.locator("#questJournal").getByRole("button",{name:"关闭任务日志"}).click();

  await page.keyboard.down("ArrowUp");await page.waitForTimeout(550);await page.keyboard.up("ArrowUp");
  await page.waitForTimeout(120);
  await page.screenshot({path:path.join(artifacts,"hud-fog-revealed.png")});
  await page.getByRole("button",{name:"存档",exact:true}).click();
  await page.getByRole("button",{name:"保存修为"}).click();
  const saved=await page.evaluate(()=>JSON.parse(localStorage.getItem("shanhai-wendao-save-v12")));
  assert.equal(saved.version,12);
  assert.equal(saved.heroId,"qingyi");
  assert.equal(saved.spiritualRoot,"water");
  assert.equal(saved.chapterStory.herbalist.accepted,true,"the played NPC side story survives save");
  assert.ok(saved.explored.length>30,"movement reveals more of the previously dark map");
  assert.ok(saved.player.x>0&&saved.player.y>0,"normal keyboard movement and save retain the player's world position");

  await page.reload();
  await page.waitForFunction(()=>{const button=document.querySelector("#continueBtn");return button&&!button.disabled;});
  assert.equal(await page.getByRole("button",{name:"继续存档"}).isDisabled(),false);
  await page.getByRole("button",{name:"继续存档"}).click();
  await page.locator("#heroName").waitFor({state:"visible"});
  assert.equal(await page.locator("#heroName").textContent(),"青衣行者");
  await page.getByRole("button",{name:"存档",exact:true}).click();
  await page.getByRole("button",{name:"保存修为"}).click();
  const resumed=await page.evaluate(()=>JSON.parse(localStorage.getItem("shanhai-wendao-save-v12")));
  assert.equal(resumed.player.x,saved.player.x,"continuing a save restores the last saved x position");
  assert.equal(resumed.player.y,saved.player.y,"continuing a save restores the last saved y position");
  assert.deepEqual(resumed.explored,saved.explored,"continuing a save restores the explored map");
  assert.equal(resumed.chapterStory.herbalist.accepted,true,"continuing restores resident-story progress");

  await page.setViewportSize({width:390,height:844});
  assert.equal(await page.locator(".touch-controls").isVisible(),true,"mobile play exposes touch controls");
  const dimensions=await page.evaluate(()=>({width:document.documentElement.scrollWidth,height:document.documentElement.scrollHeight,innerWidth,innerHeight,canvas:[document.querySelector("#game").width,document.querySelector("#game").height]}));
  assert.ok(dimensions.width<=dimensions.innerWidth,"mobile viewport has no horizontal overflow");
  assert.ok(dimensions.height<=dimensions.innerHeight,"full-screen mobile viewport has no document overflow");
  await page.screenshot({path:path.join(artifacts,"hud-mobile.png")});
  // Use a fresh touch-enabled mobile session to enter and leave the new area.
  if(process.env.GAMECHECK_OUTPUT){
    const mobile=await browser.newPage({viewport:{width:390,height:844},hasTouch:true});
    try{
      await mobile.goto(`http://127.0.0.1:${port}/`);
      await mobile.getByRole("button",{name:"开始游戏"}).click();
      await mobile.getByRole("button",{name:/下一步：灵根/}).click();
      await mobile.getByRole("button",{name:/踏入青岚谷/}).click();
      await mobile.locator("#heroName").waitFor({state:"visible"});
      const left=await mobile.getByRole("button",{name:"向左"}).boundingBox();
      await mobile.mouse.move(left.x+left.width/2,left.y+left.height/2);await mobile.mouse.down();await mobile.waitForTimeout(220);await mobile.mouse.up();
      await mobile.getByRole("button",{name:"交互",exact:true}).tap();
      await mobile.locator("#streamRegion").waitFor({state:"visible"});
      await mobile.evaluate(async()=>{await Promise.all(["./assets/ground/stream-clearing.png","./assets/objects/stream-stele.png"].map(src=>{const image=new Image();image.src=src;return image.decode();}));await new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve)));});
      assert.equal(await mobile.locator(".touch-controls").isVisible(),true);
      await mobile.screenshot({path:path.join(artifacts,"mobile-stream-region.png")});
      await mobile.getByRole("button",{name:"返回青岚谷"}).tap();
      await mobile.locator("#streamRegion").waitFor({state:"hidden"});
    }finally{await mobile.close();}
  }
  assert.deepEqual(errors,[],"normal UI flow must not emit browser errors");
  console.log("PASS: real UI menu/character/root selection, keyboard exploration, fog discovery, save/resume and mobile layout.");
}catch(error){
  await page.screenshot({path:path.join(artifacts,"menu-flow-failure.png"),fullPage:true}).catch(()=>{});
  throw error;
}finally{
  await browser.close();await new Promise(resolve=>server.close(resolve));
}
