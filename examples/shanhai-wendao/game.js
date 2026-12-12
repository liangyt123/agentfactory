import { movementFrame } from "./movement-animation.mjs";
import { createStreamRegion, moveStreamPlayer, drawStreamRegion } from "./stream-region.mjs";
import { loadSceneAssets } from "./scene-assets.mjs";
import { REALM_STAGES, awardExperience, createProgressionState, experienceRequired, isProgressionState, realmProgress, realmStats } from "./progression.mjs";
import { canCompleteQuest, createQuestState, isQuestState, transitionQuest } from "./quest-model.mjs";
import { ITEM_CATALOG, addItems, countItem, createLegacyInventory, createStartingInventory, equipmentStats, equipItem, isInventoryState, listInventoryItems, unequipItem, useConsumable } from "./inventory.mjs";
import { advanceEnemyAttack, enemyAttackProfile, resolvePlayerDamage } from "./combat-model.mjs";
import { canCraft, craftItem } from "./crafting.mjs";
import { TECHNIQUE_CATALOG, activeTechnique, createTechniqueState, equipActiveTechnique, isTechniqueState, learnTechnique, techniqueStats } from "./techniques.mjs";
import { advanceMeditationCooldown, createMeditationState, isMeditationState, practiceMeditation } from "./meditation.mjs";
import { canAttemptBreakthrough, performBreakthrough } from "./breakthrough.mjs";
import { GAME_FLOW_TRANSITIONS, transitionState, normalizeMovementInput, resolvePlayerMotionState, shouldChaseEnemy, deriveQuestLifecycle, deriveEnemyLifecycle, deriveCultivationLifecycle } from "./runtime-state.mjs";
import { VALLEY_STORY_ARCS, createChapterStoryProgress, isChapterStoryProgress } from "./chapter-story.mjs";
const sceneAssets = await loadSceneAssets();
// Keep the opening frame stable: either decode the painterly ground before
// starting or retain the procedural fallback if the image is unavailable.
const valleyGround = new Image();valleyGround.src="./assets/ground/stream-clearing.png";
try { await valleyGround.decode(); } catch (_) { /* procedural fallback */ }
(() => {
"use strict";
const world=window.ShGameWorld;if(!world)throw new Error("ShGameWorld must load before game.js");const canvas=document.getElementById("game"),WORLD_WIDTH=world.width,WORLD_HEIGHT=world.height;let W=Math.min(WORLD_WIDTH,960),H=Math.min(WORLD_HEIGHT,576);canvas.width=W;canvas.height=H;const ctx=canvas.getContext("2d"),TILE=world.tileSize;const camera={x:0,y:0};
ctx.imageSmoothingEnabled=true;ctx.imageSmoothingQuality="high";
const $=id=>document.getElementById(id),keys=Object.create(null);
const map=world.map,obstacles=world.rocks,trees=world.trees;
const npc={...world.locations.npc,name:"玄清道人"},spring={...world.locations.spring},chest={...world.locations.chest,opened:false};
const residents=world.locations.residents.map(person=>({...person}));
const sageFigure=new Image();sageFigure.src="./assets/battle/xuanqing-restored.png";
const residentFigures=["qingyi","hanli","qingyi"].map(name=>{const image=new Image();image.src="./assets/battle/"+name+".png";return image;});
const herbs=world.locations.herbs.map(h=>({...h,taken:false}));
const blockedPickupNotices=new Set();
function applyQuestEvent(target,event,objectiveIds){const result=transitionQuest(target,event,objectiveIds);if(result.accepted)Object.assign(target,result.state);return result;}
const enemyProfiles={
 "mist-fox":{name:"雾尾灵狐",kind:"fox",hp:70,maxHp:70,speed:38,baseSpeed:38,windupDuration:.72,baseWindupDuration:.72},
 "stone-wolf":{name:"山魈",kind:"wolf",hp:90,maxHp:90,speed:31,baseSpeed:31,windupDuration:.9,baseWindupDuration:.9},
 "qingluan-warden":{name:"镇脉妖王",kind:"guardian",hp:420,maxHp:420,speed:30,baseSpeed:30,windupDuration:1.05,baseWindupDuration:1.05,dormant:true}
};
const enemies=world.locations.enemies.map(location=>{
 const profile=enemyProfiles[location.id];
 if(!profile)throw new Error("Missing enemy profile: "+location.id);
 return {...location,...profile,dormant:profile.dormant??false,alive:true,cooldown:0,windup:0,recovery:0,attackType:null,nextAttackType:"strike",hit:0,phase:1,moving:false};
});
const liveCollision={objects:new Map(enemies.map(enemy=>[enemy.id,enemy]))};
const regionGate={x:Math.max(48,world.locations.spawn.x-55),y:world.locations.spawn.y};
let regionActive=false,regionState=createStreamRegion();
const player={...world.locations.spawn,hp:100,maxHp:100,mp:45,maxMp:60,qi:10,stones:0,facing:"right",attack:0,skill:0,invulnerable:0,walk:0,moving:false,motionState:"idle"};
let inventory=createStartingInventory(),inventoryFilter="all",inventorySort="default";
const cultivation=createProgressionState();
let techniques=createTechniqueState(),meditation=createMeditationState();
function derivedCombatStats(){const gear=equipmentStats(inventory),realm=realmStats(cultivation.realm),arts=techniqueStats(techniques,cultivation.realm);const rootBonus={fire:{firePower:10},water:{maxMp:8},wood:{maxHp:8},earth:{defense:1},metal:{attack:4}}[spiritualRoot]||{};return {maxHp:realm.maxHp+gear.maxHp+(rootBonus.maxHp||0),maxMp:realm.maxMp+gear.maxMp+arts.maxMp+(rootBonus.maxMp||0),attack:38+gear.attack+(rootBonus.attack||0),defense:gear.defense+arts.defense+(rootBonus.defense||0),firePower:68+gear.firePower+(rootBonus.firePower||0)};}
function refreshDerivedStats({restoreGrowth=false}={}){const previousHp=player.maxHp,previousMp=player.maxMp,stats=derivedCombatStats();player.maxHp=stats.maxHp;player.maxMp=stats.maxMp;player.hp=Math.min(player.maxHp,player.hp+(restoreGrowth?Math.max(0,player.maxHp-previousHp):0));player.mp=Math.min(player.maxMp,player.mp+(restoreGrowth?Math.max(0,player.maxMp-previousMp):0));}
function herbCount(){return countItem(inventory,"spirit-herb");}
function pillCount(){return countItem(inventory,"recovery-pill");}
const SPRING_QUEST_OBJECTIVES=["shrine","spring"];
const SIDE_QUEST_OBJECTIVES=["meditation"];
const GUARDIAN_QUEST_OBJECTIVES=["guardian-defeated"];
const springQuest=createQuestState(SPRING_QUEST_OBJECTIVES);
const sideQuest=createQuestState(SIDE_QUEST_OBJECTIVES);
const guardianQuest=createQuestState(GUARDIAN_QUEST_OBJECTIVES);
const chapterStory=createChapterStoryProgress();
const guardian=enemies.find(enemy=>enemy.kind==="guardian");
const shrine={...world.locations.shrine,interactionRadius:90};
const collisionOverlay=$("collisionOverlayBtn");
const settingsCollision=$("settingsCollision");
function setCollisionOverlay(visible){
 for(const control of [collisionOverlay,settingsCollision])control.setAttribute("aria-pressed",String(visible));
}
setCollisionOverlay(new URLSearchParams(location.search).get("collision")==="1");
for(const control of [collisionOverlay,settingsCollision]){
 control.addEventListener("click",()=>setCollisionOverlay(control.getAttribute("aria-pressed")!=="true"));
}
collisionOverlay.disabled=false;
const quest={accepted:false,completed:false,kills:0};
let started=false,mode="title",dialogAction=null,last=0,toastTimer=0,particles=[],floating=[],gameTime=0;
let combatEnemy=null,combatReturnPosition=null,combatEnemyOrigin=null,combatResultTimer=0,battleActionTimer=0,encounterGrace=0;
function animateBattle(action,duration=520){const overlay=$("battleOverlay");overlay.dataset.action=action;clearTimeout(battleActionTimer);battleActionTimer=setTimeout(()=>{if(overlay.dataset.action===action)delete overlay.dataset.action;},duration);}
const SWORD_ATTACK_SECONDS=.28, SWORD_READY_SECONDS=.65;
let swordReady=0, swordFacing=player.facing;
const SECONDS_PER_DAY=12, DAYS_PER_MONTH=30, MONTHS_PER_YEAR=12;
const STARTING_AGE=16, LIFESPAN_YEARS=100;
let calendarSeconds=0, shownCalendarDay=-1;
function updateCalendar(){
 const elapsedDays=Math.floor(calendarSeconds/SECONDS_PER_DAY);
 if(elapsedDays===shownCalendarDay)return;
 shownCalendarDay=elapsedDays;
 const elapsedMonths=Math.floor(elapsedDays/DAYS_PER_MONTH);
 const elapsedYears=Math.floor(elapsedMonths/MONTHS_PER_YEAR);
 $("calendarText").textContent=(elapsedYears+1)+" 年 "+(elapsedMonths%MONTHS_PER_YEAR+1)+" 月 "+(elapsedDays%DAYS_PER_MONTH+1)+" 日";
 $("lifespanText").textContent=(STARTING_AGE+elapsedYears)+" / "+LIFESPAN_YEARS+" 岁";
}
function setMode(next){
 const event=Object.entries(GAME_FLOW_TRANSITIONS[mode]||{}).find(([,target])=>target===next)?.[0];
 const transition=event?transitionState(mode,event,GAME_FLOW_TRANSITIONS):{accepted:false};
 if(!transition.accepted)return false;
 mode=transition.state;
 if(mode!=="exploration"){player.moving=false;player.motionState=resolvePlayerMotionState({alive:player.hp>0});enemies.forEach(enemy=>enemy.moving=false);}
 document.body.dataset.gameMode=mode;
 const overlay=$("pauseOverlay");if(overlay)overlay.classList.toggle("hidden",mode!=="paused");
 const battle=$("battleOverlay");if(battle)battle.classList.toggle("hidden",mode!=="combat");
 if(mode==="combat")updateBattleHud();
 return true;
}
function startEncounter(enemy){if(mode!=="exploration"||!enemy?.alive||enemy.dormant)return;combatEnemy=enemy;combatReturnPosition={x:player.x,y:player.y};combatEnemyOrigin={x:enemy.x,y:enemy.y};combatResultTimer=0;player.attack=0;player.skill=0;player.moving=false;Object.keys(keys).forEach(key=>keys[key]=false);enemies.forEach(item=>item.moving=false);setMode("combat");updateBattleHud();}
function updateBattleHud(){if(!combatEnemy)return;
 const clamp=(n,max)=>Math.max(-max,Math.min(max,n));
 if(combatReturnPosition){const x=clamp((player.x-combatReturnPosition.x)*.55,100),y=clamp((player.y-combatReturnPosition.y)*.35,55);$("battleHeroImage").style.translate=x+"px "+y+"px";}
 if(combatEnemyOrigin){const x=clamp((combatEnemy.x-combatEnemyOrigin.x)*.55,100),y=clamp((combatEnemy.y-combatEnemyOrigin.y)*.35,55);$("battleEnemyPortrait").style.translate=x+"px "+y+"px";}
 $("battleDistance").textContent="距离 "+Math.round(dist(player,combatEnemy))+" · 移动可闪避";const battle=$("battleOverlay");battle.toggleAttribute("data-telegraph",combatEnemy.windup>0);$("battleEnemyName").textContent=combatEnemy.name;$("battleEnemyHp").textContent=combatEnemy.hp+" / "+combatEnemy.maxHp;$("battleEnemyHpFill").style.width=(100*combatEnemy.hp/combatEnemy.maxHp)+"%";$("battlePlayerHp").textContent=player.hp+" / "+player.maxHp;$("battlePlayerHpFill").style.width=(100*player.hp/player.maxHp)+"%";$("battlePlayerMp").textContent=player.mp+" / "+player.maxMp;$("battleEnemyRealm").textContent=combatEnemy.kind==="guardian"?"东境封印 · "+(combatEnemy.phase===2?"二阶段·狂暴":"镇脉妖王"):combatEnemy.kind==="wolf"?"山魈 · 受邪气侵染":"雾尾灵狐 · 灵兽";$("battleHeroImage").src="./assets/"+(({hanli:"battle/hanli.png",qingyi:"battle/qingyi.png",xuanqing:"battle/xuanqing-restored.png"})[heroId]||"battle/hanli.png");$("battleEnemyPortrait").style.backgroundImage='url("./assets/'+(combatEnemy.kind==="fox"?"battle/mist-fox-restored.png":"battle/mountain-wolf.png")+'")';}function finishEncounter(victory){combatResultTimer=1.5;$("battleMessage").textContent=victory?"胜负已分 · 收剑":"气血不支 · 被传回山谷";$("battleActionHint").textContent=victory?"片刻后返回青岚谷":"修整片刻后继续探索";}
function returnFromEncounter({retreat=false}={}){const pursued=retreat?combatEnemy:null;if(retreat)encounterGrace=2;combatEnemy=null;combatReturnPosition=null;combatEnemyOrigin=null;$("battleHeroImage").style.translate="";$("battleEnemyPortrait").style.translate="";combatResultTimer=0;if(mode==="combat")setMode("exploration");if(pursued&&pursued.alive){pursued.dormant=true;const timer=setTimeout(()=>{pursued.dormant=false;},4500);timer.unref?.();}updateHUD();}
function toast(message){const n=$("toast");n.textContent=message;n.classList.add("show");toastTimer=2.1;}
function grantItems(rewards,{x=player.x,y=player.y,failureMessage="行囊已满，无法收取物品"}={}){
 const next=addItems(inventory,rewards);
 if(!next){if(failureMessage)toast(failureMessage);return false;}
 inventory=next;
 for(const reward of rewards){
  const definition=ITEM_CATALOG[reward.id],amount=reward.amount??1;
  floating.push({x,y:y-14,text:"+ "+definition.name+(amount>1?" × "+amount:""),life:1.2});
 }
 updateHUD();
 return true;
}
function openDialog(name,text,action=null,avatar="玄",portrait=null){$("dialogueName").textContent=name;$("dialogueText").textContent=text;const face=$("dialogueAvatar");face.textContent=portrait===null?avatar:"";face.classList.toggle("portrait-avatar",portrait!==null);face.style.backgroundPosition="center top";if(portrait===null)face.style.backgroundImage="";else face.style.backgroundImage='url("./assets/battle/'+(["qingyi","hanli","qingyi"][portrait]||"hanli")+'.png")';$("dialogue").classList.remove("hidden");setMode("dialogue");dialogAction=action;Object.keys(keys).forEach(k=>keys[k]=false);}
function renderStoryJournal(){
 const root=$("chapterStoryList");if(!root)return;root.replaceChildren();
 for(const arc of VALLEY_STORY_ARCS){
  const progress=chapterStory[arc.id],ready=arc.id==="herbalist"?herbCount()-progress.startingHerbs>=2:arc.id==="hunter"?progress.wolfDefeated:progress.visitedGate;
  const unlocked=arc.id==="herbalist"||(arc.id==="hunter"?chapterStory.herbalist.complete:chapterStory.hunter.complete);
  const status=progress.complete?"已完成":!unlocked?"未解锁":!progress.accepted?"待交谈":ready?"目标已达成 · 返回交付":"进行中";
  const description=arc.id==="herbalist"?progress.complete?"青岚谷水脉的灵气已经变苦。柳青收下新采来的灵息草，开始追查药圃下的旧阵。":"接下柳青的委托，再采集两株灵息草，回药圃交给她。":arc.id==="hunter"?progress.complete?"沈猎户认出桥下的爪痕来自东境封印，留下的巡山图指向溪谷以东。":"先完成药圃调查，再与沈猎户追查竹影溪桥附近的山魈。":progress.complete?"顾行舟送出的急信已平安送达；东境灵脉异动的真相也已浮出水面。":"先听完沈猎户的线索，再接下顾行舟的传信，亲自前往东境古道查看封印。";
  const row=document.createElement("article");row.className="story-entry";const face=document.createElement("div");face.className="story-face";face.style.backgroundImage='url("./assets/battle/'+(["qingyi","hanli","qingyi"][arc.portrait]||"hanli")+'.png")';face.style.backgroundPosition="center top";const body=document.createElement("div");const title=document.createElement("h3");title.textContent=arc.title+" · "+arc.name;const copy=document.createElement("p");copy.textContent=description;body.append(title,copy);const state=document.createElement("span");state.className="story-state"+(progress.complete?"":" pending");state.textContent=status;row.append(face,body,state);root.append(row);
 }
}
function closeDialog(){$("dialogue").classList.add("hidden");setMode("exploration");const action=dialogAction;dialogAction=null;if(action)action();}
$("dialogueNext").addEventListener("click",closeDialog);
let heroId="hanli",spiritualRoot="fire";
const menuScreens=[$("mainMenu"),$("characterSelect"),$("rootSelect")];
function showMenuScreen(screen){menuScreens.forEach(item=>item.classList.toggle("hidden",item!==screen));}
$("newGameBtn").addEventListener("click",()=>showMenuScreen($("characterSelect")));
$("continueBtn").addEventListener("click",()=>{if(loadGame()){started=true;$("startOverlay").classList.add("dismissed");document.body.classList.remove("at-title");setMode("exploration");toast("修行记录已继续");}else toast("尚无可继续的修行记录");});
$("titleSettingsBtn").addEventListener("click",()=>$("settingsPanel").showPopover());
document.querySelectorAll(".character-choice").forEach(button=>button.addEventListener("click",()=>{heroId=button.dataset.hero;document.querySelectorAll(".character-choice").forEach(item=>item.classList.toggle("selected",item===button));}));
$("characterBack").addEventListener("click",()=>showMenuScreen($("mainMenu")));
$("characterNext").addEventListener("click",()=>showMenuScreen($("rootSelect")));
document.querySelectorAll(".root-choice").forEach(button=>button.addEventListener("click",()=>{spiritualRoot=button.dataset.root;document.querySelectorAll(".root-choice").forEach(item=>item.classList.toggle("active",item===button));}));
$("rootBack").addEventListener("click",()=>showMenuScreen($("characterSelect")));
$("startBtn").addEventListener("click",()=>{refreshDerivedStats({restoreGrowth:true});started=true;$("startOverlay").classList.add("dismissed");document.body.classList.remove("at-title");setMode("exploration");updateHUD();toast("青岚谷 · 祝你道途顺遂");});
document.body.classList.add("at-title");
$("newGameBtn").disabled=false;
$("resumeBtn").addEventListener("click",()=>{if(mode==="paused")setMode("exploration");});
$("startBtn").disabled=false;
$("saveBtn").addEventListener("click",()=>{$("savePanel").hidePopover();saveGame();});
$("manageEquipment").addEventListener("click",()=>{
 $("equipmentPanel").hidePopover();
 inventoryFilter="equipment";
 renderInventory();
 $("inventoryPanel").showPopover();
});
$("loadBtn").addEventListener("click",()=>{$("savePanel").hidePopover();if(loadGame())toast("存档读取成功");else toast("尚无可用存档");});
document.querySelectorAll(".hud-panel").forEach(panel=>{
 panel.addEventListener("beforetoggle",event=>{
  if(event.newState==="open")Object.keys(keys).forEach(key=>keys[key]=false);
 });
});
const SAVE_KEY="shanhai-wendao-save-v12";
const LEGACY_SAVE_KEYS=["shanhai-wendao-save-v11","shanhai-wendao-save-v10","shanhai-wendao-save-v9","shanhai-wendao-save-v8","shanhai-wendao-save-v7","shanhai-wendao-save-v6","shanhai-wendao-save-v5","shanhai-wendao-save-v4","shanhai-wendao-save-v3","shanhai-wendao-save-v2"];
try{$("continueBtn").disabled=!(localStorage.getItem(SAVE_KEY)||LEGACY_SAVE_KEYS.some(key=>localStorage.getItem(key)));}catch(_){$("continueBtn").disabled=true;}
function saveGame(){
 const data={version:12,calendarSeconds,heroId,spiritualRoot,explored:[...exploredCells],chapterStory, cultivation:{...cultivation},techniques:{learned:[...techniques.learned],active:techniques.active},meditation:{...meditation},springQuest:{...springQuest,objectives:{...springQuest.objectives}},sideQuest:{...sideQuest,objectives:{...sideQuest.objectives}},guardianQuest:{...guardianQuest,objectives:{...guardianQuest.objectives}},inventory:{items:inventory.items.map(item=>({...item})),equipment:{...inventory.equipment}},player:{x:player.x,y:player.y,hp:player.hp,mp:player.mp,qi:player.qi,stones:player.stones,facing:player.facing},quest:{...quest},herbs:herbs.map(h=>h.taken),enemies:enemies.map(e=>({id:e.id,x:e.x,y:e.y,alive:e.alive,hp:e.hp})),chest:chest.opened};
 try{localStorage.setItem(SAVE_KEY,JSON.stringify(data));$("continueBtn").disabled=false;toast("修行记录已保存");return true;}
 catch(e){toast("浏览器不允许写入本地存档");return false;}
}
function validateSave(d){
 if(!d||![2,3,4,5,6,7,8,9,10,11,12].includes(d.version)||!d.player||!d.quest)return false;
 if(d.version>=11&&(!["hanli","qingyi","xuanqing"].includes(d.heroId)||!["fire","water","wood","earth","metal"].includes(d.spiritualRoot)||!Array.isArray(d.explored)||!d.explored.every(index=>Number.isInteger(index)&&index>=0&&index<FOG_COLUMNS*FOG_ROWS)))return false;
 if(d.version>=12&&!isChapterStoryProgress(d.chapterStory))return false;
 if(d.calendarSeconds!==undefined&&(!Number.isFinite(d.calendarSeconds)||d.calendarSeconds<0||d.calendarSeconds>Number.MAX_SAFE_INTEGER))return false;
 const p=d.player,q=d.quest;
 const savedCultivation=d.version>=3?d.cultivation:createProgressionState();
 const savedSpringQuest=d.version>=4?d.springQuest:createQuestState(SPRING_QUEST_OBJECTIVES);
 const savedSideQuest=d.version>=6?d.sideQuest:createQuestState(SIDE_QUEST_OBJECTIVES);
 const savedGuardianQuest=d.version>=7?d.guardianQuest:createQuestState(GUARDIAN_QUEST_OBJECTIVES);
 const savedInventory=d.version>=5?d.inventory:createLegacyInventory(p);
 const savedTechniques=d.version>=8?d.techniques:createTechniqueState();
 const savedMeditation=d.version>=9?d.meditation:createMeditationState();
 if(!isProgressionState(savedCultivation)||!isQuestState(savedSpringQuest,SPRING_QUEST_OBJECTIVES)||
    !isQuestState(savedSideQuest,SIDE_QUEST_OBJECTIVES)||!isQuestState(savedGuardianQuest,GUARDIAN_QUEST_OBJECTIVES)||
    !isInventoryState(savedInventory)||!isTechniqueState(savedTechniques,savedCultivation.realm)||!isMeditationState(savedMeditation))return false;
 if(savedSpringQuest.accepted&&!q.completed)return false;
 if(savedSideQuest.accepted&&!savedSpringQuest.completed)return false;
 if(savedGuardianQuest.accepted&&!savedSideQuest.completed)return false;
 const gear=equipmentStats(savedInventory),base=realmStats(savedCultivation.realm),arts=techniqueStats(savedTechniques,savedCultivation.realm);
 const rootBonus={fire:{firePower:10},water:{maxMp:8},wood:{maxHp:8},earth:{defense:1},metal:{attack:4}}[d.spiritualRoot]||{};
 const maxHp=base.maxHp+gear.maxHp+(rootBonus.maxHp||0),maxMp=base.maxMp+gear.maxMp+arts.maxMp+(rootBonus.maxMp||0);
 const savedHerbs=countItem(savedInventory,"spirit-herb"),savedPills=countItem(savedInventory,"recovery-pill");
 const between=(v,min,max)=>Number.isFinite(v)&&v>=min&&v<=max;
 if(!between(p.x,10,WORLD_WIDTH-10)||!between(p.y,10,WORLD_HEIGHT-10))return false;
 if(!between(p.hp,1,maxHp)||!between(p.mp,0,maxMp)||!between(p.qi,0,100))return false;
 if(!Number.isInteger(p.stones)||p.stones<0)return false;
 if(d.version<5&&(!Number.isInteger(p.pills)||p.pills<0||p.pills>5||!Number.isInteger(p.herbCount)||p.herbCount<0||p.herbCount>herbs.length||p.pills!==savedPills||p.herbCount!==savedHerbs))return false;
 if(typeof p.facing!=="string"||!Object.hasOwn(spriteDirections,p.facing))return false;
 if(typeof q.accepted!=="boolean"||typeof q.completed!=="boolean"||!Number.isInteger(q.kills)||q.kills<0||q.kills>enemies.length)return false;
 if(!Array.isArray(d.herbs)||d.herbs.length!==herbs.length||!d.herbs.every(v=>typeof v==="boolean"))return false;
 const gatheredHerbs=d.herbs.filter(Boolean).length;
 if(savedHerbs>gatheredHerbs||(!q.accepted&&gatheredHerbs>0))return false;
 const legacyBoss=d.version<7;
 const expectedEnemyCount=legacyBoss?enemies.length-1:enemies.length;
 if(!Array.isArray(d.enemies)||d.enemies.length!==expectedEnemyCount)return false;
 let dead=0;
 for(const current of enemies){
  const saved=d.enemies.find(e=>e&&e.id===current.id);
  if(!saved&&legacyBoss&&current.kind==="guardian")continue;
  if(!saved||typeof saved.alive!=="boolean"||!between(saved.hp,0,current.maxHp)||saved.alive!==(saved.hp>0))return false;
  const legacy=saved.x===undefined&&saved.y===undefined;
  if(!legacy&&(!between(saved.x,0,WORLD_WIDTH)||!between(saved.y,0,WORLD_HEIGHT)))return false;
  dead+=saved.alive?0:1;
 }
 if(q.kills>dead||(!q.completed&&q.kills!==dead))return false;
 if(q.completed&&(!q.accepted||gatheredHerbs<3||q.kills<1))return false;
 if(!legacyBoss){
  const savedGuardian=d.enemies.find(e=>e.id===guardian.id);
  if(!savedGuardian||savedGuardian.alive===savedGuardianQuest.objectives["guardian-defeated"])return false;
 }
 const objects=new Map(d.enemies.map(saved=>{
  const origin=world.locations.enemies.find(enemy=>enemy.id===saved.id);
  return [saved.id,{x:saved.x??origin.x,y:saved.y??origin.y,alive:saved.alive}];
 }));
 return typeof d.chest==="boolean"&&!world.isBlocked(p.x,p.y,world.playerRadius,{objects});
}
function loadGame(){
 let d=null;
 for(const key of [SAVE_KEY,...LEGACY_SAVE_KEYS]){
  try{const raw=localStorage.getItem(key);if(!raw)continue;const candidate=JSON.parse(raw);if(validateSave(candidate)){d=candidate;break;}}catch(_){}
 }
 if(!d)return false;
 const nextInventory=d.version>=5?{items:d.inventory.items.map(item=>({...item})),equipment:{...d.inventory.equipment}}:createLegacyInventory(d.player);
 if(!isInventoryState(nextInventory))return false;
 inventory=nextInventory;
 calendarSeconds=d.calendarSeconds??0;
 heroId=d.heroId??"hanli";spiritualRoot=d.spiritualRoot??"fire";
 if(d.version>=11){exploredCells.clear();fogContext.globalCompositeOperation="source-over";fogContext.fillStyle="#05070bdc";fogContext.fillRect(0,0,WORLD_WIDTH,WORLD_HEIGHT);fogContext.globalCompositeOperation="destination-out";fogContext.filter="blur(7px)";for(const index of d.explored){exploredCells.add(index);const x=index%FOG_COLUMNS,y=Math.floor(index/FOG_COLUMNS);fogContext.beginPath();fogContext.arc(x*FOG_CELL+FOG_CELL/2,y*FOG_CELL+FOG_CELL/2,FOG_CELL*.88,0,Math.PI*2);fogContext.fill();}fogContext.filter="none";}
 updateCalendar();
 Object.assign(cultivation,d.version>=3?d.cultivation:createProgressionState());
 techniques=d.version>=8?{learned:[...d.techniques.learned],active:d.techniques.active}:createTechniqueState();
 meditation=d.version>=9?{...d.meditation}:createMeditationState();
 Object.assign(springQuest,d.version>=4?d.springQuest:createQuestState(SPRING_QUEST_OBJECTIVES));
 springQuest.objectives={...springQuest.objectives};
 Object.assign(sideQuest,d.version>=6?d.sideQuest:createQuestState(SIDE_QUEST_OBJECTIVES));
 sideQuest.objectives={...sideQuest.objectives};
 Object.assign(guardianQuest,d.version>=7?d.guardianQuest:createQuestState(GUARDIAN_QUEST_OBJECTIVES));
 guardianQuest.objectives={...guardianQuest.objectives};
 Object.assign(chapterStory,d.version>=12?d.chapterStory:createChapterStoryProgress());
 refreshDerivedStats();
 for(const key of ["x","y","hp","mp","qi","stones","facing"])player[key]=d.player[key];
 player.attack=0;swordReady=0;swordFacing=player.facing;player.skill=0;player.invulnerable=0;player.walk=0;player.moving=false;player.motionState="idle";
 particles=[];floating=[];
 for(const key of ["accepted","completed","kills"])quest[key]=d.quest[key];
 herbs.forEach((h,i)=>h.taken=d.herbs[i]);
 enemies.forEach(enemy=>{
  const saved=d.enemies.find(e=>e.id===enemy.id),spawn=world.locations.enemies.find(item=>item.id===enemy.id);
  Object.assign(enemy,{
   x:saved?.x??spawn.x,y:saved?.y??spawn.y,alive:saved?.alive??true,hp:saved?.hp??enemy.maxHp,
   hit:0,cooldown:0,windup:0,recovery:0,attackType:null,nextAttackType:"strike",moving:false,
   dormant:enemy.kind==="guardian"&&!guardianQuest.accepted,phase:1,speed:enemy.baseSpeed,windupDuration:enemy.baseWindupDuration
  });
 });
 chest.opened=d.chest;updateHUD();return true;
}
function dist(a,b){return Math.hypot(a.x-b.x,a.y-b.y);}
function movePlayer(dx,dy,dt){
 const intent=normalizeMovementInput(dx,dy);
 if(!intent.moving){
  player.moving=false;
  player.motionState=resolvePlayerMotionState({alive:player.hp>0,attacking:player.attack>0,casting:player.skill>0});
  return;
 }
 dx=intent.dx;dy=intent.dy;player.facing=intent.facing;
 const previousX=player.x,previousY=player.y;
 const next=world.moveCircle(player.x,player.y,dx*168*dt,dy*168*dt,world.playerRadius,liveCollision);
 player.x=next.x;player.y=next.y;
 player.moving=Math.hypot(next.x-previousX,next.y-previousY)>1e-4;
 player.motionState=resolvePlayerMotionState({alive:player.hp>0,attacking:player.attack>0,casting:player.skill>0,displaced:player.moving});
 if(player.moving)player.walk+=dt;
}
function collectNearby(){
 if(!quest.accepted||quest.completed){blockedPickupNotices.clear();return;}
 for(const herb of herbs){
  if(herb.taken)continue;
  if(dist(player,herb)>=herb.interactionRadius){blockedPickupNotices.delete(herb.id);continue;}
  if(!grantItems([{id:"spirit-herb"}],{x:herb.x,y:herb.y,failureMessage:null})){
   if(!blockedPickupNotices.has(herb.id))toast("行囊已满，无法采集灵息草");
   blockedPickupNotices.add(herb.id);
   continue;
  }
  blockedPickupNotices.delete(herb.id);
  herb.taken=true;
  toast("获得灵息草");
 }
}
function interactResident(person){
 const arc=VALLEY_STORY_ARCS.find(item=>item.residentId===person.id),progress=chapterStory[arc.id],portrait=arc.portrait;
 const talk=(text,action=null)=>openDialog(person.name,text,action,person.name.slice(0,1),portrait);
 if(arc.id==="herbalist"){
  if(!progress.accepted){talk("柳青把一只沾着溪泥的药篓放在石上，指尖的灵息草却泛着灰黑的脉纹。『这几日灵泉的气息逆着溪流往东走，连药草都开始发苦。你替我再采两株新草，我想看看异变从哪一段水脉起头。』",()=>{progress.accepted=true;progress.startingHerbs=herbCount();updateHUD();toast("接取支线：药香里的异脉");});}
  else if(!progress.complete&&herbCount()-progress.startingHerbs>=2){talk("柳青逐一捻过新采的叶脉，神色凝重。『不是水土不服，是药圃下的旧阵在把灵气往东境抽。先把这包回气散带上，别让伤口沾到溪水。』",()=>{if(!grantItems([{id:"recovery-pill"}],{x:person.x,y:person.y,failureMessage:"行囊已满，柳青暂时保管回气散"}))return;progress.complete=true;player.stones+=12;grantExperience(55,person);updateHUD();toast("支线完成：药香里的异脉 · 灵石 +12");});}
  else if(progress.complete)talk("溪水的苦味已淡了，但东境封印还在吸走余脉。你若见到巡山的沈猎户，请把药圃阵纹的事告诉他。");
  else talk("药篓还差新鲜的灵息草。你采到 "+Math.max(0,herbCount()-progress.startingHerbs)+" / 2 株了。草叶最亮的地方，才是灵气尚未被污浊的地方。");
 }else if(arc.id==="hunter"){
  if(!chapterStory.herbalist.complete){talk("沈猎户望着溪水下游的爪痕：『灵兽不是无缘无故迁到西谷来的。等药圃那边查清灵气异变，我再带你去看这道从东境来的裂痕。』");return;}
  if(!progress.accepted){const wolf=enemies.find(enemy=>enemy.id==="stone-wolf");talk("沈猎户把旧巡山图摊在石桥边。『这道裂痕每夜都在往西长，山魈已经学会伏在桥洞下听人走路。你替我压住它，我才敢带人去查东边的封印。』",()=>{progress.accepted=true;progress.wolfDefeated=!wolf?.alive;updateHUD();toast("接取支线：桥下的爪痕");});}
  else if(!progress.complete&&progress.wolfDefeated){talk("沈猎户认出妖兽爪缝里的暗红石屑。『这不是普通山魈，是封印碎片把它逼疯了。东境古道有一封急信，交给顾行舟吧。』",()=>{if(!grantItems([{id:"iron-ore",amount:2}],{x:person.x,y:person.y,failureMessage:"行囊已满，玄铁矿先替你留在石桥边"}))return;progress.complete=true;player.stones+=18;grantExperience(65,person);updateHUD();toast("支线完成：桥下的爪痕 · 灵石 +18");});}
  else if(progress.complete)talk("东境石屑的纹路和桥下的一模一样。顾行舟已把信送到谷口，去问问他信里写了什么。");
  else talk("山魈还盘踞在竹影溪桥附近。看准它蓄势的前摇再闪避，震地后有短暂的反击空隙。");
 }else{
  if(!chapterStory.hunter.complete){talk("顾行舟把信封按在胸前：『这是村中来信。溪桥那边的巡查还没回来，等沈猎户看过爪痕，我才能把东境封印的急报交给守谷人。』");return;}
  if(!progress.accepted){talk("顾行舟的信封封泥已经裂开。『封印下的妖气正在逆着溪水走。请你亲自到东境古道看一眼，回来告诉我那道裂隙究竟开了多深。』",()=>{progress.accepted=true;updateHUD();toast("接取支线：东境来书");});}
  else if(!progress.visitedGate)talk("沿着下游石径过溪桥就能到东境古道。靠近那道发暗的封印再回来，我会把守谷人的回信交给你。");
  else if(!progress.complete){talk("顾行舟拆开守谷人的回信，终于松了口气。『封印并非自然松动，是灵脉被阵眼持续抽空。玄清前辈会为你打开镇脉妖王的最后试炼。』",()=>{progress.complete=true;player.stones+=30;grantExperience(75,person);updateHUD();toast("支线完成：东境来书 · 灵石 +30");});}
  else talk("东境的信已经送达。等灵泉余韵稳固后，玄清前辈会告诉你如何处理封印下的妖王。");
 }
}
function enterStreamRegion(){regionActive=true;regionState=createStreamRegion();Object.keys(keys).forEach(k=>keys[k]=false);$("streamRegion").classList.remove("hidden");document.body.dataset.region="stream";$("streamMessage").textContent="沿石径过溪，可查看听泉古碑。";}
function leaveStreamRegion(){regionActive=false;Object.keys(keys).forEach(k=>keys[k]=false);$("streamRegion").classList.add("hidden");delete document.body.dataset.region;toast("返回青岚谷");}
$("streamReturn").addEventListener("click",leaveStreamRegion);
function interact(){
 if(mode!=="exploration")return;
 if(regionActive){if(Math.hypot(regionState.x-774,regionState.y-220)<95){regionState.visitedStele=true;$("streamMessage").textContent="碑文：泉声穿石，山路通幽。";}else $("streamMessage").textContent="靠近古碑后按 E 查看。";return;}
 if(dist(player,regionGate)<36){enterStreamRegion();return;}
 const resident=residents.find(person=>dist(player,person)<person.interactionRadius);
 if(resident){interactResident(resident);return;}
 if(dist(player,npc)<npc.interactionRadius){
  if(!quest.accepted){
   openDialog("玄清道人","近来谷中灵气紊乱，雾尾灵狐与山魈也受了邪气侵染。替我采来三株灵息草，再驱逐一只妖兽，我便为你引气入体。",()=>{quest.accepted=true;updateHUD();toast("接取历练：谷中初试");});
  }else if(!quest.completed&&herbCount()>=3&&quest.kills>=1){
   openDialog("玄清道人","不错，灵草齐备，妖气也已退散。这枚青纹玉佩赠你，愿你守心明性，步步问道。",()=>{if(!grantItems([{id:"jade-pendant"}],{x:npc.x,y:npc.y,failureMessage:"行囊已满，玉佩暂无法收下"}))return;quest.completed=true;player.stones+=30;player.qi=Math.min(100,player.qi+15);const advancement=grantExperience(80,npc);updateHUD();toast("历练完成 · 青纹玉佩、灵石 +30"+(advancement.breakthroughs.length?" · 突破至 "+REALM_STAGES[cultivation.realm]:" · 修为 +80"));});
  }else if(!quest.completed){
   openDialog("玄清道人","历练尚未完成。灵息草 "+herbCount()+"/3，驱逐妖兽 "+quest.kills+"/1。记得善用灵泉吐纳。");
  }else if(!springQuest.accepted){
   openDialog("玄清道人","山神祠的古阵近日异动，灵泉也因此灵息不稳。去山神祠查看阵纹，再到灵泉吐纳，确认谷中灵脉是否恢复。",()=>{applyQuestEvent(springQuest,{type:"ACCEPT"},SPRING_QUEST_OBJECTIVES);updateHUD();toast("接取历练：灵泉异象");});
  }else if(canCompleteQuest(springQuest,SPRING_QUEST_OBJECTIVES)){
   openDialog("玄清道人","阵纹已复，灵泉重归清明。你已能独自辨识灵脉变化，这柄玄铁剑、回气散与灵石便作此次历练的奖赏。",()=>{if(!grantItems([{id:"iron-sword"},{id:"recovery-pill"}],{x:npc.x,y:npc.y,failureMessage:"行囊已满，玄铁剑与回气散暂无法收下"}))return;applyQuestEvent(springQuest,{type:"COMPLETE"},SPRING_QUEST_OBJECTIVES);player.stones+=50;const advancement=grantExperience(160,npc);updateHUD();toast("灵泉异象已平息 · 玄铁剑、回气散、灵石 +50"+(advancement.breakthroughs.length?" · 突破至 "+REALM_STAGES[cultivation.realm]:" · 修为 +160"));});
  }else if(springQuest.completed&&!sideQuest.accepted){
   openDialog("玄清道人","灵泉虽已恢复，余韵仍可淬炼经脉。再到灵泉吐纳一次，我便传你一件凝气法衣。",()=>{
    applyQuestEvent(sideQuest,{type:"ACCEPT"},SIDE_QUEST_OBJECTIVES);updateHUD();toast("接取支线：灵泉余韵");
   });
  }else if(canCompleteQuest(sideQuest,SIDE_QUEST_OBJECTIVES)){
   openDialog("玄清道人","灵泉余韵已纳入经脉，这件凝气法衣赠你护身。修行之路，贵在循序渐进。",()=>{
    if(!grantItems([{id:"spirit-robe"}],{x:npc.x,y:npc.y,failureMessage:"行囊已满，凝气法衣暂无法收下"}))return;
    applyQuestEvent(sideQuest,{type:"COMPLETE"},SIDE_QUEST_OBJECTIVES);player.stones+=20;
    const advancement=grantExperience(60,npc);updateHUD();
    toast("支线完成 · 凝气法衣、灵石 +20"+(advancement.breakthroughs.length?" · 突破至 "+REALM_STAGES[cultivation.realm]:" · 修为 +60"));
   });
  }else if(canCompleteQuest(guardianQuest,GUARDIAN_QUEST_OBJECTIVES)){
   openDialog("玄清道人","东境妖王已伏，青岚谷灵脉终于安定。这枚镇脉玉符赠你，愿你以此守住道心。",()=>{
    if(!grantItems([{id:"guardian-talisman"}],{x:npc.x,y:npc.y,failureMessage:"行囊已满，镇脉玉符暂无法收下"}))return;
    applyQuestEvent(guardianQuest,{type:"COMPLETE"},GUARDIAN_QUEST_OBJECTIVES);
    player.stones+=80;player.qi=Math.min(100,player.qi+30);
    const advancement=grantExperience(220,npc);updateHUD();
    toast("最终试炼完成 · 镇脉玉符、灵石 +80"+(advancement.breakthroughs.length?" · 突破至 "+REALM_STAGES[cultivation.realm]:" · 修为 +220"));
   });
  }else if(sideQuest.completed&&!guardianQuest.accepted){
   openDialog("玄清道人","灵泉余韵已稳固，但东境林地的古封印正在松动。封印之下镇着一头镇脉妖王，三种灵息攻击不可硬接。若你已备好丹药与法器，可前往东境迎战。",()=>{
    applyQuestEvent(guardianQuest,{type:"ACCEPT"},GUARDIAN_QUEST_OBJECTIVES);
    guardian.dormant=false;updateHUD();toast("接取最终试炼：镇脉妖王");
   });
  }else if(guardianQuest.accepted&&!guardianQuest.completed){
   openDialog("玄清道人","镇脉妖王仍在东境林地。留意裂爪、裂地与灵焰的预警圈，重击结束后会短暂露出破绽。");
  }else if(guardianQuest.completed){
   openDialog("玄清道人","镇脉妖王已伏，青岚谷的灵脉恢复安宁。第一章的历练到此圆满。");
  }else if(sideQuest.completed){
   openDialog("玄清道人","灵泉余韵已稳固，凝气法衣也已赠予你。");
  }else if(springQuest.completed){
   openDialog("玄清道人","前往灵泉再次吐纳，完成余韵淬炼。");
  }else{
   openDialog("玄清道人","先探查山神祠的阵纹，再到灵泉吐纳。山神祠："+(springQuest.objectives.shrine?"已探查":"未探查")+"；灵泉："+(springQuest.objectives.spring?"已吐纳":"未吐纳")+"。");
  }
  return;
 }
 if(dist(player,shrine)<shrine.interactionRadius){
  if(springQuest.completed&&canAttemptBreakthrough(cultivation,inventory,player.stones)){
   attemptBreakthrough();
   return;
  }
  if(springQuest.accepted&&!springQuest.completed){
   applyQuestEvent(springQuest,{type:"RECORD_OBJECTIVE",objectiveId:"shrine"},SPRING_QUEST_OBJECTIVES);
   updateHUD();toast("山神祠阵纹已记录");
  }else toast("古祠阵纹沉寂，暂时没有新的线索");
  return;
 }
 if(dist(player,chest)<chest.interactionRadius){if(!chest.opened){if(!grantItems([{id:"recovery-pill"},{id:"iron-ore"}],{x:chest.x,y:chest.y,failureMessage:"行囊已满，无法收取木匣物品"}))return;chest.opened=true;player.stones+=8;grantExperience(10,chest);updateHUD();toast("开启旧木匣 · 灵石 +8，回气散 +1，玄铁矿 +1 · 修为 +10");}else toast("木匣已经空了");return;}
 if(dist(player,spring)<spring.interactionRadius){meditate();return;}
 toast("附近没有可交互的事物");
}
function meditate(){if(mode!=="exploration")return;if(dist(player,spring)>=spring.interactionRadius){toast("靠近灵泉后再吐纳");return;}player.qi=Math.min(100,player.qi+12);player.mp=Math.min(player.maxMp,player.mp+12);player.hp=Math.min(player.maxHp,player.hp+4);if(springQuest.accepted&&!springQuest.completed)applyQuestEvent(springQuest,{type:"RECORD_OBJECTIVE",objectiveId:"spring"},SPRING_QUEST_OBJECTIVES);if(sideQuest.accepted&&!sideQuest.completed)applyQuestEvent(sideQuest,{type:"RECORD_OBJECTIVE",objectiveId:"meditation"},SIDE_QUEST_OBJECTIVES);particles.push({x:spring.x,y:spring.y-16,life:1.1,kind:"aura"});updateHUD();toast("灵泉吐纳 · 灵气与灵力恢复");}
function attemptBreakthrough(){
 if(mode!=="exploration")return;
 if(!springQuest.completed){toast("先完成灵泉异象历练，再开启突破仪式");return;}
 if(dist(player,shrine)>=shrine.interactionRadius){toast("请前往山神祠阵坛进行突破仪式");return;}
 const result=performBreakthrough(cultivation,inventory,player.stones,true);
 if(!result.ok){
  const messages={experience:"修为尚未圆满，继续修炼后再来",materials:"需要灵息草 ×3 与回气散 ×1",stones:"需要灵石 ×30",mastery:"当前境界已达修行体系上限",location:"请前往山神祠",invalid:"修行状态异常"};
  toast(messages[result.reason]||"暂时无法突破");
  updateHUD();
  return;
 }
 Object.assign(cultivation,result.progression);
 inventory=result.inventory;
 player.stones=result.spiritStones;
 refreshDerivedStats({restoreGrowth:true});
 updateHUD();
 toast("突破成功 · "+result.name+" · 灵脉与功法已进阶");
 particles.push({x:shrine.x,y:shrine.y-18,life:1.6,kind:"aura"});
}
function cultivate(){if(mode!=="exploration")return;if(dist(player,spring)>=spring.interactionRadius){toast("需在灵泉旁静心修炼");return;}const result=practiceMeditation(meditation,cultivation,player.qi);if(!result.ok){toast(result.reason==="cooldown"?"心神尚未平复 · 修炼冷却 "+Math.ceil(meditation.cooldown)+" 秒":result.reason==="qi"?"灵气不足 · 先按 R 吐纳恢复":result.reason==="breakthrough"?"修为已满 · 前往山神祠完成突破":"修为已至当前体系上限");return;}meditation=result.state;Object.assign(cultivation,result.progression);player.qi=result.qi;if(result.breakthroughs.length)refreshDerivedStats({restoreGrowth:true});floating.push({x:player.x,y:player.y-42,text:"修为 +"+result.gained,life:1.1});particles.push({x:spring.x,y:spring.y-16,life:1.1,kind:"aura"});updateHUD();toast("静心修炼 · 修为 +"+result.gained+(result.breakthroughs.length?" · 境界提升至 "+REALM_STAGES[cultivation.realm]:""));}
function useItem(id){if(mode!=="exploration")return;const definition=ITEM_CATALOG[id];if(!definition||definition.kind!=="consumable"){toast("该物品无法直接使用");return;}const result=useConsumable(inventory,id,{hp:player.hp,mp:player.mp,maxHp:player.maxHp,maxMp:player.maxMp});if(!result){toast("该物品数量不足或状态无效");return;}if(!result.consumed){toast("气血与灵力充盈，无需服丹");return;}inventory=result.state;player.hp+=result.hpGain;player.mp+=result.mpGain;updateHUD();toast("使用 "+definition.name+" · 气血 +"+result.hpGain+" · 灵力 +"+result.mpGain);}
function usePill(){useItem("recovery-pill");}
function useBattlePill(){if(mode!=="combat")return;const result=useConsumable(inventory,"recovery-pill",{hp:player.hp,mp:player.mp,maxHp:player.maxHp,maxMp:player.maxMp});if(!result){toast("回气散已用尽");return;}if(!result.consumed){toast("气血与灵力充盈，无需服丹");return;}inventory=result.state;player.hp+=result.hpGain;player.mp+=result.mpGain;updateHUD();updateBattleHud();toast("服用回气散 · 气血 +"+result.hpGain+" · 灵力 +"+result.mpGain);}
function attack(){
 if(!["exploration","combat"].includes(mode)||player.attack>0)return;
 if(mode==="combat")animateBattle("sword",430);
 player.attack=SWORD_ATTACK_SECONDS;
 swordReady=SWORD_ATTACK_SECONDS+SWORD_READY_SECONDS;
 swordFacing=player.facing;
 const target=mode==="combat"?(combatEnemy&&dist(player,combatEnemy)<combatEnemy.interactionRadius?combatEnemy:null):enemies.filter(e=>e.alive&&!e.dormant&&dist(player,e)<e.interactionRadius).sort((a,b)=>dist(player,a)-dist(player,b))[0];
 if(target){if(mode==="combat")$("battleMessage").textContent="御剑命中 · 留意妖兽反击";damageEnemy(target,derivedCombatStats().attack,"sword");}
 else{
  if(mode==="combat")$("battleMessage").textContent="距离太远 · 靠近后御剑";
  const angle=spriteDirections[swordFacing]*(-Math.PI/4)+Math.PI/2;
  particles.push({x:player.x+Math.cos(angle)*24,y:player.y+Math.sin(angle)*24,life:.22,kind:"slash",facing:swordFacing});
 }
}
function castSkill(){if(!["exploration","combat"].includes(mode)||player.skill>0)return;const technique=activeTechnique(techniques,cultivation.realm);if(!technique){toast("当前功法状态无效");return;}if(player.mp<technique.mpCost||player.qi<technique.qiCost){toast("灵力或灵气不足 · 去灵泉吐纳");return;}const target=mode==="combat"?(combatEnemy&&dist(player,combatEnemy)<225?combatEnemy:null):enemies.filter(e=>e.alive&&!e.dormant&&dist(player,e)<225).sort((a,b)=>dist(player,a)-dist(player,b))[0];if(!target){if(mode==="combat")$("battleMessage").textContent="目标太远 · 靠近后施法";else toast("附近没有可锁定的妖兽");return;}if(mode==="combat")$("battleMessage").textContent="术法命中 · 留意妖兽反击";player.mp-=technique.mpCost;player.qi-=technique.qiCost;player.skill=.75;if(mode==="combat")animateBattle("spell",620);damageEnemy(target,Math.round(derivedCombatStats().firePower*technique.powerMultiplier),"fire");particles.push({x:target.x,y:target.y,life:.65,kind:"burst"});updateHUD();}
function grantExperience(amount,source=player){const result=awardExperience(cultivation,amount);Object.assign(cultivation,result.state);if(result.breakthroughs.length)refreshDerivedStats({restoreGrowth:true});floating.push({x:source.x,y:source.y-42,text:"修为 +"+amount,life:1.1});updateHUD();return result;}
function damageEnemy(enemy,amount,kind){
 if(!enemy?.alive||enemy.dormant)return;
 const resolvedDamage=resolvePlayerDamage(amount,enemy);if(resolvedDamage===null)return;
 enemy.hp=Math.max(0,enemy.hp-resolvedDamage);enemy.hit=.18;if(mode==="combat"&&enemy===combatEnemy)animateBattle("impact",300);
 particles.push({x:enemy.x,y:enemy.y-10,life:.55,kind:kind==="fire"?"fire":"slash",facing:player.facing});
 floating.push({x:enemy.x,y:enemy.y-28,text:"-"+resolvedDamage+(enemy.recovery>0?" · 破绽":""),life:.8});
 if(enemy.hp===0&&enemy.alive){
  enemy.alive=false;enemy.moving=false;
  if(enemy.id==="stone-wolf"&&chapterStory.hunter.accepted)chapterStory.hunter.wolfDefeated=true;
  if(enemy.kind==="guardian"){
   applyQuestEvent(guardianQuest,{type:"RECORD_OBJECTIVE",objectiveId:"guardian-defeated"},GUARDIAN_QUEST_OBJECTIVES);
   player.stones+=30;
   const advancement=grantExperience(120,enemy);
   floating.push({x:enemy.x,y:enemy.y-42,text:"+30 灵石",life:1.2});
   toast("镇脉妖王已伏 · 修为 +120 · 返回玄清道人处交付");
  }else{
   if(!quest.completed)quest.kills++;
   player.stones+=5;
   const advancement=grantExperience(25,enemy);
   floating.push({x:enemy.x,y:enemy.y-42,text:"+5 灵石",life:1.2});
   toast(enemy.name+" 已被驱逐 · 修为 +25"+(advancement.breakthroughs.length?" · "+REALM_STAGES[cultivation.realm]:""));
  }
  if(mode==="combat")finishEncounter(true);
 }
}
function respawnPlayer(){
 const spawn=world.locations.spawn,radius=world.playerRadius;
 let destination=spawn;
 if(world.isBlocked(spawn.x,spawn.y,radius,liveCollision)){
  // Use the closest tested point within two tiles of a temporarily blocked spawn.
  destination={x:player.x,y:player.y};
  const range=TILE*2,steps=Math.floor(range/radius);
  let bestDistance=Infinity;
  for(let row=-steps;row<=steps;row++){
   for(let col=-steps;col<=steps;col++){
    const dx=col*radius,dy=row*radius,distance=Math.hypot(dx,dy);
    const x=spawn.x+dx,y=spawn.y+dy;
    if(distance<=range&&distance<bestDistance&&!world.isBlocked(x,y,radius,liveCollision)){
     bestDistance=distance;destination={x,y};
    }
   }
  }
 }
 Object.assign(player,{x:destination.x,y:destination.y,hp:55,invulnerable:.9,attack:0,walk:0,moving:false,motionState:"idle"});
 swordReady=0;
 for(const key of Object.keys(keys))keys[key]=false;
 enemies.forEach(enemy=>enemy.moving=false);
 toast(destination===spawn?"气血耗尽 · 已返回出生点":"气血耗尽 · 已恢复部分气血");
 updateHUD();
}
function update(dt){
 if(regionActive){const dx=(keys.d||keys.arrowright?1:0)-(keys.a||keys.arrowleft?1:0),dy=(keys.s||keys.arrowdown?1:0)-(keys.w||keys.arrowup?1:0);regionState=moveStreamPlayer(regionState,dx,dy,dt);const regionCanvas=$("streamCanvas");regionCanvas.dataset.playerX=String(Math.round(regionState.x));regionCanvas.dataset.playerY=String(Math.round(regionState.y));regionCanvas.dataset.playerFrame=String(movementFrame(regionState.facing,regionState.moving,regionState.walk));regionCanvas.dataset.playerMoving=String(regionState.moving);regionCanvas.style.objectPosition=(Math.max(0,Math.min(1,(regionState.x-120)/660))*100)+"% center";drawStreamRegion(regionCanvas.getContext("2d"),regionState,playerSprite);return;}
 if(mode!=="exploration"&&mode!=="combat")return;
 gameTime+=dt;
 encounterGrace=Math.max(0,encounterGrace-dt);
 calendarSeconds+=dt;
 updateCalendar();
 meditation=advanceMeditationCooldown(meditation,dt);
 updatePracticeUI();
 if(player.invulnerable>0)player.invulnerable-=dt;
 player.attack=Math.max(0,player.attack-dt);swordReady=Math.max(0,swordReady-dt);if(player.skill>0)player.skill-=dt;
 if(mode==="combat"&&combatResultTimer>0){combatResultTimer-=dt;if(combatResultTimer<=0)returnFromEncounter();}
 const dx=(keys.d||keys.arrowright?1:0)-(keys.a||keys.arrowleft?1:0),dy=(keys.s||keys.arrowdown?1:0)-(keys.w||keys.arrowup?1:0);
 movePlayer(dx,dy,dt);
 if(mode==="exploration"&&!combatEnemy&&encounterGrace<=0){const encounter=enemies.filter(enemy=>enemy.alive&&!enemy.dormant&&dist(player,enemy)<Math.min(84,enemy.interactionRadius)).sort((a,b)=>dist(player,a)-dist(player,b))[0];if(encounter)startEncounter(encounter);}
 if(chapterStory.courier.accepted&&!chapterStory.courier.visitedGate&&dist(player,guardian)<150){chapterStory.courier.visitedGate=true;toast("抵达东境古道 · 封印裂隙已记入行旅札记");renderStoryJournal();}
 enemies.forEach(enemy=>{
  if(!enemy.alive||enemy.dormant)return;
  const nextPhase=enemy.kind==="guardian"&&enemy.hp<=enemy.maxHp/2?2:1;
  if(enemy.phase!==nextPhase){enemy.phase=nextPhase;floating.push({x:enemy.x,y:enemy.y-58,text:"妖王狂暴",life:1.2});toast("镇脉妖王进入二阶段 · 攻势增强");updateHUD();}
  if(enemy.kind==="guardian"&&enemy.windup===0){enemy.speed=enemy.phase===2?enemy.baseSpeed*1.35:enemy.baseSpeed;enemy.windupDuration=enemy.phase===2?enemy.baseWindupDuration*.68:enemy.baseWindupDuration;}
  enemy.moving=false;
  if(enemy.hit>0)enemy.hit-=dt;
  const wasWindingUp=enemy.windup>0;
  const distanceToPlayer=dist(player,enemy);
  if(shouldChaseEnemy({alive:enemy.alive,dormant:enemy.dormant,windingUp:wasWindingUp,distance:distanceToPlayer})){
   const next=world.moveCircle(enemy.x,enemy.y,(player.x-enemy.x)/distanceToPlayer*enemy.speed*dt,(player.y-enemy.y)/distanceToPlayer*enemy.speed*dt,11,{objects:liveCollision.objects,ignoreId:enemy.id});
   if(!world.objectBlocksCircle(enemy.id,player.x,player.y,world.playerRadius,next)){
    enemy.moving=Math.hypot(next.x-enemy.x,next.y-enemy.y)>1e-4;enemy.x=next.x;enemy.y=next.y;
   }
  }
  const currentPattern=enemy.attackType||enemy.nextAttackType;
  const currentProfile=enemyAttackProfile(enemy.kind,currentPattern,enemy.phase);
  const inRange=dist(player,enemy)<currentProfile.range||world.objectBlocksCircle(enemy.id,player.x,player.y,world.playerRadius+4,enemy);
  const attack=advanceEnemyAttack(enemy,inRange,dt);
  if(!attack)throw new Error("Invalid enemy attack state: "+enemy.id);
  if(mode==="combat")updateBattleHud();
  Object.assign(enemy,{windup:attack.windup,cooldown:attack.cooldown,recovery:attack.recovery,attackType:attack.attackType,nextAttackType:attack.nextAttackType});
  if(attack.started)enemy.moving=false;
  if(attack.hit&&player.invulnerable<=0){
   const resolvedProfile=enemyAttackProfile(enemy.kind,attack.resolvedType,enemy.phase);
   const incomingDamage=Math.max(1,resolvedProfile.damage-derivedCombatStats().defense);
   player.hp=Math.max(0,player.hp-incomingDamage);player.invulnerable=.55;
   floating.push({x:player.x,y:player.y-30,text:"-"+incomingDamage,life:.65});
 if(player.hp===0){respawnPlayer();if(mode==="combat")finishEncounter(false);}else{updateHUD();if(mode==="combat")updateBattleHud();}
  }
 });
 player.motionState=resolvePlayerMotionState({alive:player.hp>0,attacking:player.attack>0,casting:player.skill>0,displaced:player.moving});
 collectNearby();
 if(toastTimer>0){toastTimer-=dt;if(toastTimer<=0) $("toast").classList.remove("show");}
 particles=particles.filter(p=>(p.life-=dt)>0);floating=floating.filter(f=>(f.life-=dt)>0);
}
function itemDescription(definition){
 const statLabels={attack:"攻击",defense:"防御",maxHp:"气血上限",maxMp:"灵力上限",firePower:"术法"};
 const details=[definition.description];
 if(definition.stats){
  const stats=Object.entries(definition.stats).filter(([,value])=>value!==0).map(([key,value])=>(statLabels[key]||key)+" +"+value);
  if(stats.length)details.push(stats.join(" · "));
 }
 if(definition.effect){
  const effect=[];
  if(definition.effect.hp)effect.push("气血 +"+definition.effect.hp);
  if(definition.effect.mp)effect.push("灵力 +"+definition.effect.mp);
  if(effect.length)details.push("使用效果："+effect.join(" · "));
 }
 return details.join(" · ");
}
function renderInventory(){
 for(const button of document.querySelectorAll("[data-inventory-filter]")){
  const active=button.dataset.inventoryFilter===inventoryFilter;
  button.classList.toggle("active",active);button.setAttribute("aria-pressed",String(active));
 }
 $("inventorySort").value=inventorySort;
 const allItems=listInventoryItems(inventory),visibleItems=listInventoryItems(inventory,{filter:inventoryFilter,sort:inventorySort});
 $("inventoryCount").textContent=visibleItems.length+" / "+allItems.length+" 件";
 for(const slot of ["weapon","armor","accessory"]){
  const id=inventory.equipment[slot],definition=id?ITEM_CATALOG[id]:null;
  $("equipped"+slot[0].toUpperCase()+slot.slice(1)).textContent=definition?definition.name:"未装备";
 }
 const list=$("inventoryItems");list.replaceChildren();
 if(!allItems.length||!visibleItems.length){
  const empty=document.createElement("p");empty.className="inventory-empty";
  empty.textContent=allItems.length?"没有符合筛选条件的物品":"行囊空空如也";
  list.append(empty);return;
 }
 for(const stack of visibleItems){
  const definition=ITEM_CATALOG[stack.id],row=document.createElement("div"),info=document.createElement("div");
  row.className="inventory-entry";row.dataset.itemId=stack.id;info.className="inventory-item-info";
  const name=document.createElement("strong"),description=document.createElement("small");
  name.textContent=definition.name+" × "+stack.count;description.textContent=itemDescription(definition);
  info.append(name,description);row.append(info);
  const equipped=definition.kind==="equipment"&&inventory.equipment[definition.slot]===stack.id;
  const tag=document.createElement("span");tag.className="inventory-item-tag";
  tag.textContent=equipped?"已装备":({material:"材料",consumable:"丹药",equipment:"装备"})[definition.kind];
  row.append(tag);
  if(definition.kind==="equipment"||definition.kind==="consumable"){
   const button=document.createElement("button");button.type="button";button.className="item-action";button.dataset.itemId=stack.id;
   if(definition.kind==="equipment"){
    button.dataset.itemAction=equipped?"unequip":"equip";button.textContent=equipped?"卸下":"装备";
    button.setAttribute("aria-label",(equipped?"卸下 ":"装备 ")+definition.name);
   }else{
    button.dataset.itemAction="consume";button.textContent="使用";button.setAttribute("aria-label","使用 "+definition.name);
   }
   button.addEventListener("click",()=>{
    if(definition.kind==="consumable"){useItem(stack.id);return;}
    inventory=inventory.equipment[definition.slot]===stack.id?unequipItem(inventory,definition.slot):equipItem(inventory,stack.id);
    const equippedNow=inventory.equipment[definition.slot]===stack.id;
    refreshDerivedStats({restoreGrowth:true});updateHUD();
    toast((equippedNow?"装备 ":"卸下 ")+definition.name);
   });
   row.append(button);
  }
  list.append(row);
 }
}
document.querySelectorAll("[data-inventory-filter]").forEach(button=>button.addEventListener("click",()=>{
 inventoryFilter=button.dataset.inventoryFilter;renderInventory();
}));
$("inventorySort").addEventListener("change",event=>{inventorySort=event.target.value;renderInventory();});
function renderAlchemy(){
 const button=$("craftRecoveryPill"),status=$("alchemyStatus");
 if(!button||!status)return;
 const available=canCraft(inventory,"recovery-pill");
 button.disabled=!available;
 status.textContent=available?"材料齐备，可以炼制一份回气散。":"材料不足或丹药堆叠已满：需要灵息草 2 株、玄铁矿 1 块，并留有丹药容量。";
}
$("craftRecoveryPill").addEventListener("click",()=>{
 if(mode!=="exploration"){toast("请在正常修行时炼丹");return;}
 const result=craftItem(inventory,"recovery-pill");
 if(!result){renderAlchemy();toast("材料不足或丹药堆叠已满，炼制失败");return;}
 inventory=result.state;updateHUD();toast("炼制成功 · 回气散 +1");
});
function renderTechniques(){
 const lists={active:$("spellList"),passive:$("techniqueList")};
 Object.values(lists).forEach(list=>list.replaceChildren());
 const equipped=activeTechnique(techniques,cultivation.realm);$("activeTechniqueLabel").textContent=equipped?.name||"未装备";
 for(const definition of Object.values(TECHNIQUE_CATALOG)){
  const learned=techniques.learned.includes(definition.id),unlocked=definition.realm<=cultivation.realm;
  const row=document.createElement("div");row.className="technique-entry";
  const info=document.createElement("div");info.className="technique-info";
  const title=document.createElement("strong");title.textContent=definition.name+(definition.type==="active"?" · 主动":" · 被动");
  const description=document.createElement("small");description.textContent=definition.description;
  const meta=document.createElement("small");meta.textContent=learned?(definition.type==="active"&&techniques.active===definition.id?"当前装备":"已修习"):unlocked?"修习消耗："+definition.cost+" 灵石":"境界要求："+REALM_STAGES[definition.realm];
  info.append(title,description);
  if(definition.type==="active"){
   const castingCost=document.createElement("small");
   castingCost.textContent="施法消耗：灵力 "+definition.mpCost+" · 灵气 "+definition.qiCost;
   info.append(castingCost);
  }
  info.append(meta);row.append(info);
  const action=document.createElement("button");action.type="button";action.className="item-action";
  if(learned&&definition.type==="active"){
   action.textContent=techniques.active===definition.id?"使用中":"装备";
   action.disabled=techniques.active===definition.id;
   action.addEventListener("click",()=>{const next=equipActiveTechnique(techniques,definition.id,cultivation.realm);if(!next)return;techniques=next;updateHUD();toast("已装备功法："+definition.name);});
  }else if(learned){action.textContent="已修习";action.disabled=true;}
  else{
   action.textContent=unlocked?"修习":"未解锁";
   action.disabled=!unlocked||player.stones<definition.cost;
   action.addEventListener("click",()=>{const result=learnTechnique(techniques,definition.id,cultivation.realm,player.stones);if(!result){renderTechniques();toast("境界不足或灵石不够");return;}techniques=result.state;player.stones=result.spiritStones;refreshDerivedStats({restoreGrowth:true});updateHUD();toast("习得功法："+definition.name);});
  }
  row.append(action);lists[definition.type].append(row);
 }
}
function updatePracticeUI(){
 const ready=cultivation.realm<REALM_STAGES.length-1&&cultivation.xp>=experienceRequired(cultivation.realm);
 const status=$("practiceStatus");
 if(status)status.textContent=ready?"修为已圆满 · 前往山神祠完成突破":meditation.cooldown>0?"心神恢复中 · "+Math.ceil(meditation.cooldown)+" 秒":player.qi>=8?"消耗灵气 8 · 修为 +"+(10+cultivation.realm*2):"灵气不足 · 先吐纳恢复";
 const button=$("cultivateBtn");
 if(button)button.disabled=meditation.cooldown>0||player.qi<8||cultivation.realm>=REALM_STAGES.length-1||ready;
 const ritual=$("breakthroughBtn");
 if(ritual)ritual.disabled=!springQuest.completed||!ready||!canAttemptBreakthrough(cultivation,inventory,player.stones);
 const ritualHint=$("breakthroughStatus");
 if(ritualHint)ritualHint.textContent=ready?"突破材料：灵息草 3 · 回气散 1 · 灵石 30；地点：山神祠": "继续积累修为，达到当前境界上限后开启突破仪式。";
}
function updateHUD(){
 const xp=realmProgress(cultivation),followup=quest.completed,sideActive=sideQuest.accepted&&!sideQuest.completed;
 const bossReady=sideQuest.completed&&!guardianQuest.accepted,bossActive=guardianQuest.accepted&&!guardianQuest.completed;
 const bossTurnIn=canCompleteQuest(guardianQuest,GUARDIAN_QUEST_OBJECTIVES),bossDone=guardianQuest.completed;
 const stats=derivedCombatStats();
 const heroKey=({hanli:"hanli",qingyi:"qingyi",xuanqing:"xuanqing"})[heroId]||"hanli";
 $("heroName").textContent=({hanli:"韩立",qingyi:"青衣行者",xuanqing:"玄清道人"})[heroId]||"韩立";
 $("heroAvatar").style.backgroundImage='url("./assets/battle/'+heroKey+'.png")';
 $("realmText").textContent=REALM_STAGES[cultivation.realm];
 $("xpText").textContent=xp.required?cultivation.xp+" / "+xp.required:"已臻圆满";
 $("xpFill").style.width=(xp.fraction*100)+"%";
 updatePracticeUI();
 $("hpText").textContent=Math.ceil(player.hp)+" / "+player.maxHp;$("hpFill").style.width=(player.hp/player.maxHp*100)+"%";
 $("mpText").textContent=Math.ceil(player.mp)+" / "+player.maxMp;$("mpFill").style.width=(player.mp/player.maxMp*100)+"%";
 $("qiText").textContent=Math.floor(player.qi)+" / 100";$("qiFill").style.width=player.qi+"%";
 $("stoneText").textContent=player.stones;$("inventoryStone").textContent=player.stones;
 $("inventoryHerb").textContent=herbCount();$("inventoryPill").textContent=pillCount();
 $("attackValue").textContent=stats.attack;$("defenseValue").textContent=stats.defense;
 if(bossReady||bossActive||bossTurnIn||bossDone){
  $("herbCount").textContent=bossActive?Math.ceil(guardian.hp)+" / "+guardian.maxHp:bossTurnIn?"已镇伏":bossDone?"已完成":"待开启";
  $("killCount").textContent=bossActive?(guardian.phase===2?"二阶段 · 狂暴":"一阶段"):bossTurnIn?"返回交付":bossDone?"奖励已领取":"东境封印";
  $("objectiveOneLabel").textContent=bossActive?"镇脉妖王气血":"镇脉妖王";
  $("objectiveTwoLabel").textContent=bossActive?"当前战斗阶段":"返回玄清道人处";
  $("questState").textContent=bossActive?"进行中":bossTurnIn?"待交付":bossDone?"已完成":"可接取";
  $("questTitle").textContent=bossReady?"东境封印":bossDone?"青岚谷终试":"镇脉妖王";
  $("questDescription").textContent=bossReady?"灵泉余韵已稳固，东境封印现已可以开启。前往玄清道人处接取最终试炼。":bossActive?"前往东境林地挑战镇脉妖王。观察裂爪、裂地与灵焰的预警范围，在重击后抓住破绽。":bossTurnIn?"镇脉妖王已被击败，返回玄清道人处领取镇脉玉符与最终奖励。":"镇脉妖王已伏，青岚谷的灵脉恢复安宁。";
  $("questHint").textContent=bossReady?"与玄清道人交谈，开启东境封印。":bossActive?"远离红色灵焰预警圈；妖王重击后出现破绽，可造成更高伤害。":bossTurnIn?"返回玄清道人处交付最终试炼。":"第一章最终试炼已完成。";
  $("questFill").style.width=((bossActive?Math.max(0,1-guardian.hp/guardian.maxHp):1)*100)+"%";
 }else{
  $("herbCount").textContent=sideActive?(sideQuest.objectives.meditation?"1 / 1":"0 / 1"):followup?(springQuest.objectives.shrine?"1 / 1":"0 / 1"):herbCount()+" / 3";
  $("killCount").textContent=sideActive?(sideQuest.objectives.meditation?"待交付":"未完成"):followup?(springQuest.objectives.spring?"1 / 1":"0 / 1"):quest.kills+" / 1";
  $("objectiveOneLabel").textContent=sideActive?"灵泉再次吐纳":followup?"探查山神祠":"采集灵息草";
  $("objectiveTwoLabel").textContent=sideActive?"返回交付凝气法衣":followup?"灵泉吐纳":"驱逐妖兽";
  $("questState").textContent=sideActive?"进行中":sideQuest.completed?"已完成":followup?(springQuest.completed?"已完成":springQuest.accepted?"进行中":"未接取"):(quest.completed?"已完成":quest.accepted?"进行中":"未接取");
  $("questTitle").textContent=sideActive||sideQuest.completed?"灵泉余韵":followup?"灵泉异象":"谷中初试";
  $("questDescription").textContent=sideActive?"再到灵泉吐纳一次，稳固灵脉余韵，完成后可获得凝气法衣。":sideQuest.completed?"你已稳固灵泉余韵，获得凝气法衣与灵石奖励。":followup?(springQuest.completed?"你已平息灵泉异象，青岚谷的灵脉恢复稳定。":springQuest.accepted?"探查山神祠阵纹，并在灵泉完成一次吐纳。":"完成初次历练后，继续调查青岚谷的灵脉异象。"):(quest.completed?"你已平息谷中异动，获得守谷人的认可。":quest.accepted?"采集灵息草，并驱逐一只受邪气侵染的妖兽。":"与玄清道人交谈，了解青岚谷的异动。");
  $("questHint").textContent=sideActive?(sideQuest.objectives.meditation?"返回玄清道人处领取凝气法衣。":"前往灵泉再次吐纳。"):sideQuest.completed?"灵泉余韵已稳固，继续探索青岚谷。":followup?(springQuest.completed?"与玄清道人交谈，接取支线：灵泉余韵。":!springQuest.accepted?"与玄清道人交谈，接取下一段历练。":"前往山神祠探查阵纹，再到灵泉吐纳。"):(quest.completed?"初次历练已完成。玄清道人还有新的委托。":!quest.accepted?"靠近守谷人，按 E 交谈。":herbCount()>=3&&quest.kills>=1?"返回玄清道人处交付历练。":"探索山谷，靠近灵息草即可采集。");
  const progress=sideActive?(sideQuest.objectives.meditation?1:0):sideQuest.completed?1:followup?(springQuest.completed?1:springQuest.accepted?(Number(springQuest.objectives.shrine)+Number(springQuest.objectives.spring))/2:0):(quest.completed?1:quest.accepted?Math.min(herbCount(),3)/3*.65+Math.min(quest.kills,1)*.35:0);
  $("questFill").style.width=(progress*100)+"%";
 }
 renderInventory();renderAlchemy();renderTechniques();renderStoryJournal();
}
function polygon(points,fill,stroke=null,width=1){ctx.beginPath();ctx.moveTo(points[0][0],points[0][1]);for(let i=1;i<points.length;i++)ctx.lineTo(points[i][0],points[i][1]);ctx.closePath();ctx.fillStyle=fill;ctx.fill();if(stroke){ctx.strokeStyle=stroke;ctx.lineWidth=width;ctx.stroke();}}
const terrainPalette={
 G:{base:"#a3ad7b",light:"#f4edbf38",shade:"#4c5d3b2c"},
 P:{base:"#b4a183",light:"#f4dcac56",shade:"#66533b38"},
 W:{base:"#718e89",light:"#d8e6c253",shade:"#315d6250"},
 T:{base:"#788068",light:"#a4a27852",shade:"#39483a55"}
};
function makeTerrainTile(kind, variant){
 const tile=document.createElement("canvas");
 tile.width=tile.height=TILE;
 const paint=tile.getContext("2d"),palette=terrainPalette[kind];
 let seed=variant+31+kind.charCodeAt(0)*113;
 const random=()=>{
  seed=(Math.imul(seed,1664525)+1013904223)>>>0;
  return seed/4294967296;
 };
 paint.fillStyle=palette.base;
 paint.fillRect(0,0,TILE,TILE);
 for(let i=0;i<40;i++){
  const x=random()*TILE,y=random()*TILE,size=1+random()*3;
  paint.fillStyle=i%3===0?palette.shade:palette.light;
  if(kind==="W"){
   paint.fillRect(x,y,size*3,.8);
  }else{
   paint.beginPath();
   paint.ellipse(x,y,size,1+random()*1.5,random()*Math.PI,0,Math.PI*2);
   paint.fill();
  }
 }
 if(kind==="G"||kind==="T"){
  paint.strokeStyle=palette.light;
  for(let i=0;i<6;i++){
   const x=random()*TILE,y=random()*TILE;
   paint.beginPath();
   paint.moveTo(x-2,y-4);paint.lineTo(x,y);paint.lineTo(x+3,y-6);
   paint.stroke();
  }
 }
 return tile;
}
const terrainTiles=Object.fromEntries(Object.keys(terrainPalette).map(kind=>[
 kind,Array.from({length:8},(_,variant)=>makeTerrainTile(kind,variant))
]));
const terrainLayer=document.createElement("canvas");
terrainLayer.width=world.width;
terrainLayer.height=world.height;
const terrainContext=terrainLayer.getContext("2d");
function paintTerrain(){
 for(let y=0;y<Math.ceil(world.height/TILE);y++)for(let x=0;x<Math.ceil(world.width/TILE);x++){
  const variant=((Math.imul(x,73856093)^Math.imul(y,19349663))>>>0)%terrainTiles.G.length;
  terrainContext.drawImage(terrainTiles.G[variant],x*TILE,y*TILE);
 }
 // A non-blocking trail and small ground details give the opening clearing a
 // focal point without changing the authored collision map.
 const start=world.locations.spawn,guide=world.locations.npc;
 if(Math.hypot(start.x-guide.x,start.y-guide.y)<160){
  terrainContext.save();terrainContext.lineCap="round";terrainContext.lineJoin="round";
  terrainContext.strokeStyle="#c7b58b99";terrainContext.lineWidth=20;
  terrainContext.beginPath();terrainContext.moveTo(start.x-50,start.y+32);
  terrainContext.quadraticCurveTo(start.x,start.y+15,guide.x,guide.y+12);terrainContext.stroke();
  terrainContext.strokeStyle="#e0cda34d";terrainContext.lineWidth=8;terrainContext.stroke();
  terrainContext.restore();
 }
 if(valleyGround.complete&&valleyGround.naturalWidth){terrainContext.save();terrainContext.globalAlpha=.58;terrainContext.drawImage(valleyGround,0,0,world.width,world.height);terrainContext.restore();}
 const terrainAt=(x,y)=>map[y]?.[x]||"T";
 for(let i=0;i<100;i++){
  const angle=i*2.39996, distance=42+((i*79)%205);
  const x=start.x+Math.cos(angle)*distance,y=start.y+Math.sin(angle)*distance*.72;
  if(terrainAt(Math.floor(x/TILE),Math.floor(y/TILE))!=="G")continue;
  terrainContext.fillStyle=i%5===0?"#eadcb0a6":i%3===0?"#6f85565c":"#c2d19a80";
  terrainContext.beginPath();terrainContext.ellipse(x,y,i%5===0?2.5:3.5,i%5===0?1.8:1,angle,0,Math.PI*2);terrainContext.fill();
 }
 for(let y=0;y<map.length;y++)for(let x=0;x<map[y].length;x++){
  const kind=terrainAt(x,y);if(kind==="G")continue;
  const left=x*TILE,top=y*TILE,midX=left+TILE/2,midY=top+TILE/2;
  if(kind==="T"){
   const gradient=terrainContext.createLinearGradient(left,top,left+TILE,top+TILE);gradient.addColorStop(0,"#34433bd9");gradient.addColorStop(1,"#455342e8");terrainContext.fillStyle=gradient;terrainContext.fillRect(left,top,TILE,TILE);continue;
  }
  if(kind==="P")continue;
  const previous=terrainContext.fillStyle;terrainContext.fillStyle="#77918ba8";
  terrainContext.beginPath();
  const has=(dx,dy)=>terrainAt(x+dx,y+dy)===kind;
  const radius=TILE*.3;
  terrainContext.moveTo(left+(has(-1,0)?0:radius),top);
  terrainContext.lineTo(left+TILE-(has(1,0)?0:radius),top);
  if(!has(1,0)&&!has(0,-1))terrainContext.quadraticCurveTo(left+TILE,top,left+TILE,top+radius);else terrainContext.lineTo(left+TILE,top);
  terrainContext.lineTo(left+TILE,top+TILE-(has(0,1)?0:radius));
  if(!has(1,0)&&!has(0,1))terrainContext.quadraticCurveTo(left+TILE,top+TILE,left+TILE-radius,top+TILE);else terrainContext.lineTo(left+TILE,top+TILE);
  terrainContext.lineTo(left+(has(-1,0)?0:radius),top+TILE);
  if(!has(-1,0)&&!has(0,1))terrainContext.quadraticCurveTo(left,top+TILE,left,top+TILE-radius);else terrainContext.lineTo(left,top+TILE);
  terrainContext.lineTo(left,top+(has(0,-1)?0:radius));
  if(!has(-1,0)&&!has(0,-1))terrainContext.quadraticCurveTo(left,top,left+radius,top);else terrainContext.lineTo(left,top);
  terrainContext.closePath();terrainContext.fill();terrainContext.fillStyle=previous;
  if(kind==="W"){
   terrainContext.strokeStyle="#d2dfce72";terrainContext.lineWidth=1;
   for(let ripple=0;ripple<2;ripple++){const ry=top+14+ripple*20;terrainContext.beginPath();terrainContext.moveTo(left+6,ry);terrainContext.quadraticCurveTo(midX,ry-4,left+TILE-6,ry+1);terrainContext.stroke();}
  }else{
   const variant=((Math.imul(x,73856093)^Math.imul(y,19349663))>>>0)%terrainTiles.P.length;
   terrainContext.globalAlpha=.16;terrainContext.drawImage(terrainTiles.P[variant],left,top);terrainContext.globalAlpha=1;
  }
 }
 // Paint connected paths as a single narrow route instead of tile-sized blocks.
 terrainContext.save();terrainContext.lineCap="round";terrainContext.lineJoin="round";
 const pathCenters=[];
 for(let y=0;y<map.length;y++)for(let x=0;x<map[y].length;x++)if(terrainAt(x,y)==="P")pathCenters.push({x:x*TILE+TILE/2,y:y*TILE+TILE/2});
 terrainContext.strokeStyle="#8c7a5d";terrainContext.lineWidth=27;
 terrainContext.beginPath();for(const point of pathCenters){for(const [dx,dy] of [[1,0],[0,1]])if(terrainAt(Math.round(point.x/TILE-.5)+dx,Math.round(point.y/TILE-.5)+dy)==="P"){terrainContext.moveTo(point.x,point.y);terrainContext.lineTo(point.x+dx*TILE,point.y+dy*TILE);}}terrainContext.stroke();
 terrainContext.strokeStyle="#c5b18d";terrainContext.lineWidth=21;terrainContext.stroke();
 terrainContext.fillStyle="#c5b18d";for(const point of pathCenters){terrainContext.beginPath();terrainContext.arc(point.x,point.y,10.5,0,Math.PI*2);terrainContext.fill();}
 terrainContext.restore();
}
paintTerrain();
function drawGround(){ctx.drawImage(terrainLayer,0,0);}
const FOG_CELL=48,FOG_COLUMNS=Math.ceil(WORLD_WIDTH/FOG_CELL),FOG_ROWS=Math.ceil(WORLD_HEIGHT/FOG_CELL),exploredCells=new Set();
const fogLayer=document.createElement("canvas");fogLayer.width=WORLD_WIDTH;fogLayer.height=WORLD_HEIGHT;const fogContext=fogLayer.getContext("2d");fogContext.fillStyle="#05070bdc";fogContext.fillRect(0,0,WORLD_WIDTH,WORLD_HEIGHT);fogContext.globalCompositeOperation="destination-out";
function revealExploration(){const gx=Math.floor(player.x/FOG_CELL),gy=Math.floor(player.y/FOG_CELL),range=Math.ceil(210/FOG_CELL);fogContext.filter="blur(7px)";for(let y=Math.max(0,gy-range);y<=Math.min(FOG_ROWS-1,gy+range);y++)for(let x=Math.max(0,gx-range);x<=Math.min(FOG_COLUMNS-1,gx+range);x++){const cx=x*FOG_CELL+FOG_CELL/2,cy=y*FOG_CELL+FOG_CELL/2;if(Math.hypot(cx-player.x,cy-player.y)>210)continue;const index=y*FOG_COLUMNS+x;if(exploredCells.has(index))continue;exploredCells.add(index);fogContext.beginPath();fogContext.arc(cx,cy,FOG_CELL*.88,0,Math.PI*2);fogContext.fill();}fogContext.filter="none";}
revealExploration();
const minimap=$("minimap");
const mapContext=minimap.getContext("2d");
const mapScale=Math.min(minimap.width/WORLD_WIDTH,minimap.height/WORLD_HEIGHT);
const mapOffsetX=(minimap.width-WORLD_WIDTH*mapScale)/2;
const mapOffsetY=(minimap.height-WORLD_HEIGHT*mapScale)/2;
const minimapBase=document.createElement("canvas");
minimapBase.width=minimap.width;minimapBase.height=minimap.height;
const minimapBaseContext=minimapBase.getContext("2d");
function drawMapMarker(point,color,radius){
 mapContext.beginPath();
 mapContext.arc(mapOffsetX+point.x*mapScale,mapOffsetY+point.y*mapScale,radius,0,Math.PI*2);
 mapContext.fillStyle=color;
 mapContext.fill();
}
function drawMinimap(){
 mapContext.clearRect(0,0,minimap.width,minimap.height);
 mapContext.fillStyle="#05070b";mapContext.fillRect(0,0,minimap.width,minimap.height);
 for(const index of exploredCells){const x=index%FOG_COLUMNS,y=Math.floor(index/FOG_COLUMNS),sx=x*FOG_CELL,sy=y*FOG_CELL,sw=Math.min(FOG_CELL,WORLD_WIDTH-sx),sh=Math.min(FOG_CELL,WORLD_HEIGHT-sy);mapContext.drawImage(terrainLayer,sx,sy,sw,sh,mapOffsetX+sx*mapScale,mapOffsetY+sy*mapScale,sw*mapScale,sh*mapScale);}
 mapContext.strokeStyle="#e9d69e88";
 mapContext.strokeRect(mapOffsetX+camera.x*mapScale,mapOffsetY+camera.y*mapScale,W*mapScale,H*mapScale);
 if(exploredCells.has(Math.floor(npc.y/FOG_CELL)*FOG_COLUMNS+Math.floor(npc.x/FOG_CELL)))drawMapMarker(npc,"#e9c979",3);
 enemies.filter(enemy=>enemy.alive&&!enemy.dormant&&exploredCells.has(Math.floor(enemy.y/FOG_CELL)*FOG_COLUMNS+Math.floor(enemy.x/FOG_CELL))).forEach(enemy=>drawMapMarker(enemy,"#c7a2e7",2.5));
 drawMapMarker(player,"#79e7ec",4);
}



const policies = new Map(world.collisionPolicies.map(policy => [policy.id, policy]));
function drawObject(asset, id, x, y, scale = 1, state = "default", frame = 0) {
  sceneAssets.draw(ctx, asset, x, y, scale, state, policies.get(id), frame);
}
function objectDepth(asset, id, y, scale = 1) {
  return sceneAssets.depthY(asset, y, scale, policies.get(id));
}
function drawShrine(){const {x,y}=world.locations.shrine;drawObject("mountain-shrine","shrine",x,y);}
function drawSpring(){drawObject("spirit-spring","spring",spring.x,spring.y);ctx.fillStyle="#d6c38b";ctx.font="12px serif";ctx.textAlign="center";ctx.fillText("灵泉",spring.x,spring.y+42);}
function drawHerb(h){if(h.taken)return;drawObject("spirit-herb",h.id,h.x,h.y);ctx.fillStyle="#d6d09a";ctx.font="9px serif";ctx.textAlign="center";ctx.fillText("灵息草",h.x,h.y+21);}
function drawChest(){drawObject("old-wood-chest","chest",chest.x,chest.y,1,chest.opened?"opened":"default");if(!chest.opened){ctx.fillStyle="#d9c28b";ctx.font="9px serif";ctx.textAlign="center";ctx.fillText("旧木匣",chest.x,chest.y+26);}}
const playerSprite=new Image();playerSprite.src="./assets/sprites/player-ink-8way.png";
const mapBeastArt={fox:new Image(),wolf:new Image(),guardian:new Image()};
mapBeastArt.fox.src="./assets/battle/mist-fox-restored.png";mapBeastArt.wolf.src="./assets/battle/mountain-wolf.png";mapBeastArt.guardian.src="./assets/battle/mountain-wolf.png";
const slashVfx=new Image();slashVfx.src="./assets/vfx/sword-crescent.svg";
const fireVfx=new Image();fireVfx.src="./assets/vfx/fire-talisman-burst.svg";
function facingFromDelta(dx,dy){if(Math.abs(dx)<0.001&&Math.abs(dy)<0.001)return "down";const sector=Math.round(Math.atan2(dy,dx)/(Math.PI/4));return ["right","down-right","down","down-left","left","up-left","up","up-right"][((sector%8)+8)%8];}
const spriteDirections={"down":0,"down-right":1,"right":2,"up-right":3,"up":4,"up-left":5,"left":6,"down-left":7};
function beastSpriteFrame(enemy){const direction=spriteDirections[facingFromDelta(player.x-enemy.x,player.y-enemy.y)]??0;return direction*2+(enemy.moving?Math.floor(gameTime*7)%2:0);}
const playerSpriteShadow={offset:{x:0,y:11},scale:{x:0.62,y:0.24},opacity:0.28,blur:2};
function swordAngle(progress){
 const ready=-.7, windup=-1.4, followThrough=1.25;
 if(progress<.2)return ready+(windup-ready)*(progress/.2);
 if(progress<.65)return windup+(followThrough-windup)*((progress-.2)/.45);
 return followThrough+(ready-followThrough)*((progress-.65)/.35);
}
function drawSword(angle){
 ctx.save();
 ctx.rotate(angle);
 polygon([[-5,-2],[3,-2],[3,2],[-5,2]],"#665345");
 polygon([[3,-5],[5,-5],[5,5],[3,5]],"#c9a86b");
 polygon([[5,-2],[23,-2],[29,0],[23,2],[5,2]],"#e6ead9","#607568",1);
 ctx.restore();
}
function drawPerson(x,y,type,frame=0,facing="down"){
 const isPlayer=type==="player";
 if(type==="npc"){
  ctx.save();ctx.globalAlpha=.27;ctx.fillStyle="#17241e";ctx.beginPath();ctx.ellipse(x,y+7,19,6,0,0,Math.PI*2);ctx.fill();ctx.restore();
  if(sageFigure.complete&&sageFigure.naturalWidth)ctx.drawImage(sageFigure,x-38,y-106,76,108);
  ctx.fillStyle="#f0e4c5";ctx.font="10px serif";ctx.textAlign="center";ctx.fillText("玄清道人",x,y-111);if(!quest.accepted&&!quest.completed){ctx.fillStyle="#f1d07a";ctx.font="bold 16px serif";ctx.fillText("◆",x,y-126);}return;
 }
 if(isPlayer){if(!playerSprite.complete||!playerSprite.naturalWidth)return;
  const swinging=player.attack>0, armed=swordReady>0;
  const direction=spriteDirections[swinging?swordFacing:facing]??0;
  const frameIndex=movementFrame(swinging?swordFacing:facing,!armed&&player.moving,frame);
  canvas.dataset.playerFrame=String(frameIndex);canvas.dataset.playerMoving=String(player.moving);
  const frameSize=192,sx=(frameIndex%4)*frameSize,sy=Math.floor(frameIndex/4)*frameSize;
  const stepBob=player.moving?Math.abs(Math.sin(frame*5*Math.PI))*2:0;
  const spriteWidth=(facing==="left"||facing==="right")?68:58;
  ctx.save();
  ctx.globalAlpha=playerSpriteShadow.opacity;
  ctx.filter="blur("+playerSpriteShadow.blur+"px)";
  ctx.fillStyle="#17241e";
  ctx.beginPath();
  ctx.ellipse(x+playerSpriteShadow.offset.x,y+playerSpriteShadow.offset.y,15*playerSpriteShadow.scale.x,7*playerSpriteShadow.scale.y,0,0,Math.PI*2);
  ctx.fill();
  ctx.restore();
  ctx.save();
  if(armed){
   const bearing=Math.PI/2-direction*Math.PI/4;
   const progress=swinging?1-player.attack/SWORD_ATTACK_SECONDS:0;
   const reach=swinging?Math.sin(progress*Math.PI):0;
   ctx.translate(x+Math.cos(bearing)*7*reach,y+11);
   ctx.transform(1,0,-Math.cos(bearing)*(.13+.12*reach),.93,0,0);
   ctx.filter=heroId==="qingyi"?"hue-rotate(28deg) saturate(.82)":heroId==="xuanqing"?"sepia(.3) brightness(.94)":"none";ctx.drawImage(playerSprite,sx,sy,frameSize,frameSize,-spriteWidth/2,-70-stepBob,spriteWidth,70);
   ctx.restore();
   ctx.save();
   ctx.translate(x+Math.cos(bearing)*(8+7*reach),y-18+Math.sin(bearing)*6);
   drawSword(bearing+swordAngle(progress));
  }else {ctx.filter=heroId==="qingyi"?"hue-rotate(28deg) saturate(.82)":heroId==="xuanqing"?"sepia(.3) brightness(.94)":"none";ctx.drawImage(playerSprite,sx,sy,frameSize,frameSize,x-spriteWidth/2,y-58-stepBob,spriteWidth,70);}
  ctx.restore();
  ctx.fillStyle="#d5e4cb";ctx.font="10px serif";ctx.textAlign="center";ctx.fillText(({hanli:"韩立",qingyi:"青衣行者",xuanqing:"玄清道人"})[heroId]||"韩立",x,y-53);
  return;
 }
 const robe="#b5a06b",dark="#65553d";
 ctx.fillStyle="#14231f88";ctx.beginPath();ctx.ellipse(x,y+12,15,7,0,0,Math.PI*2);ctx.fill();
 const step=Math.sin(frame*9)*2;
 ctx.fillStyle="#d8c49a";ctx.fillRect(x-7,y-3+step,5,11);ctx.fillRect(x+2,y-3-step,5,11);
 polygon([[x-11,y-10],[x+10,y-10],[x+14,y+7],[x,y+13],[x-14,y+7]],robe,dark,1.5);
 polygon([[x-4,y-8],[x+3,y-8],[x+7,y+8],[x,y+12],[x-5,y+8]],"#d3c18e");
 ctx.fillStyle="#e6c59e";ctx.beginPath();ctx.arc(x,y-17,8,0,Math.PI*2);ctx.fill();
 ctx.fillStyle="#2b2822";ctx.beginPath();ctx.arc(x,y-20,9,Math.PI,Math.PI*2);ctx.fill();ctx.fillRect(x-8,y-20,16,4);
 ctx.fillStyle="#e7d6aa";ctx.font="10px serif";ctx.textAlign="center";ctx.fillText("玄清道人",x,y-32);
}
function drawResident(person){
 const x=person.x,y=person.y,arc=VALLEY_STORY_ARCS.find(item=>item.residentId===person.id);
 ctx.save();ctx.fillStyle="#14211c77";ctx.beginPath();ctx.ellipse(x,y+3,17,6,0,0,Math.PI*2);ctx.fill();
 const figure=residentFigures[arc.portrait];if(figure.complete&&figure.naturalWidth)ctx.drawImage(figure,x-32,y-102,64,105);
 ctx.fillStyle="#eadbb2";ctx.font="10px serif";ctx.textAlign="center";ctx.fillText(person.name,x,y-108);
 const progress=chapterStory[arc.id],ready=arc.id==="herbalist"?progress.accepted&&!progress.complete&&herbCount()-progress.startingHerbs>=2:arc.id==="hunter"?progress.accepted&&!progress.complete&&progress.wolfDefeated:progress.accepted&&!progress.complete&&progress.visitedGate;
 const locked=arc.id==="hunter"?!chapterStory.herbalist.complete:arc.id==="courier"?!chapterStory.hunter.complete:false;
 if(ready||(!progress.accepted&&!progress.complete&&!locked)){ctx.fillStyle=ready?"#edcf69":"#91d8a7";ctx.font="bold 16px serif";ctx.fillText(ready?"!":"…",x+23,y-95);}
 ctx.restore();
}
function drawBeast(e){
 if(!e.alive)return;
 const {x,y}=e,flash=e.hit>0,boss=e.kind==="guardian";
 const frame=beastSpriteFrame(e);
 if(e.dormant){
  drawObject("stone-wolf",e.id,x,y,1.42,"default",frame);
  ctx.save();ctx.globalAlpha=.72;ctx.strokeStyle="#d6c28a";ctx.lineWidth=3;
  ctx.beginPath();ctx.arc(x,y,54+Math.sin(gameTime*2)*3,0,Math.PI*2);ctx.stroke();
  ctx.fillStyle="#e5d6a5";ctx.font="bold 12px serif";ctx.textAlign="center";ctx.fillText("封印中",x,y-68);ctx.restore();
  return;
 }
 if(boss){
  ctx.save();ctx.globalAlpha=.18+.06*Math.sin(gameTime*5);ctx.fillStyle=e.phase===2?"#b85c4c":"#d6a65f";
  ctx.beginPath();ctx.ellipse(x,y+3,48,30,0,0,Math.PI*2);ctx.fill();ctx.restore();
 }
 const illustration=mapBeastArt[boss?"guardian":e.kind==="wolf"?"wolf":"fox"];
 if(illustration.complete&&illustration.naturalWidth){const size=boss?126:84,bob=e.moving?Math.sin(gameTime*13)*3:Math.sin(gameTime*2.4)*1.5;ctx.save();if(flash)ctx.filter="brightness(1.8) saturate(.6)";ctx.drawImage(illustration,x-size/2,y-size+bob,size,size);ctx.restore();}
 else drawObject(boss||e.kind==="wolf"?"stone-wolf":"mist-fox",e.id,x,y,boss?1.42:1,"default",frame);
 if(boss){
  ctx.save();ctx.strokeStyle=e.phase===2?"#d47a65":"#c7a86c";ctx.lineWidth=e.phase===2?3:2;
  ctx.beginPath();ctx.arc(x,y,boss?52:38,0,Math.PI*2);ctx.stroke();
  if(e.phase===2){ctx.fillStyle="#e8a08b";ctx.font="bold 11px serif";ctx.textAlign="center";ctx.fillText("狂暴",x,y-78);}
  ctx.restore();
 }
 if(flash){ctx.save();ctx.globalAlpha=.3;ctx.fillStyle="#fff2d6";ctx.beginPath();ctx.ellipse(x,y,boss?34:18,boss?25:13,0,0,Math.PI*2);ctx.fill();ctx.restore();}
 if(e.recovery>0){
  ctx.save();ctx.globalAlpha=.5+.3*Math.sin(gameTime*20);ctx.strokeStyle="#b5d8c0";ctx.lineWidth=2;
  ctx.beginPath();ctx.arc(x,y,boss?58:38,0,Math.PI*2);ctx.stroke();
  ctx.fillStyle="#c7e5c7";ctx.font="bold 10px serif";ctx.textAlign="center";ctx.fillText("破绽",x,y-(boss?88:58));ctx.restore();
 }
 if(e.windup>0){
  const progress=1-e.windup/e.windupDuration,profile=enemyAttackProfile(e.kind,e.attackType||e.nextAttackType,e.phase);
  ctx.save();ctx.globalAlpha=.65+.25*Math.sin(gameTime*18);
  ctx.strokeStyle=profile.type==="spirit-flare"?"#e16e5b":profile.type==="shockwave"?"#f0a36d":"#e9b46f";
  ctx.lineWidth=boss?4:2.5;
  ctx.beginPath();ctx.arc(x,y,profile.range*progress+24*(1-progress),0,Math.PI*2);ctx.stroke();
  ctx.fillStyle="#f3c58b";ctx.font="bold 10px serif";ctx.textAlign="center";ctx.fillText(profile.label,x,y-(boss?92:48));ctx.restore();
 }
 const barWidth=boss?76:38,barX=x-barWidth/2,barY=y-(boss?44:29);
 ctx.fillStyle="#192b29";ctx.fillRect(barX,barY,barWidth,5);
 ctx.fillStyle=boss&&e.phase===2?"#dc795e":"#d57965";ctx.fillRect(barX,barY,barWidth*(e.hp/e.maxHp),5);
 ctx.fillStyle="#d6d0bd";ctx.font=boss?"bold 12px serif":"9px serif";ctx.textAlign="center";ctx.fillText(e.name,x,barY-5);
}
function drawEffects(){particles.forEach(p=>{const a=Math.max(.05,p.life);ctx.globalAlpha=Math.min(1,a*4);if((p.kind==="slash"&&slashVfx.complete&&slashVfx.naturalWidth)||( (p.kind==="fire"||p.kind==="burst")&&fireVfx.complete&&fireVfx.naturalWidth)){const sprite=p.kind==="slash"?slashVfx:fireVfx;const angles={"right":0,"down-right":Math.PI/4,"down":Math.PI/2,"down-left":Math.PI*3/4,"left":Math.PI,"up-left":-Math.PI*3/4,"up":-Math.PI/2,"up-right":-Math.PI/4};const size=58+(1-Math.min(1,a)) * 34;ctx.save();ctx.translate(p.x,p.y);ctx.rotate(angles[p.facing||player.facing]||0);ctx.drawImage(sprite,-size/2,-size/2,size,size);ctx.restore();}else if(p.kind==="aura"){ctx.strokeStyle="#b5d8c0";ctx.lineWidth=2;ctx.beginPath();ctx.arc(p.x,p.y,30+(1-a)*35,0,Math.PI*2);ctx.stroke();}else if(p.kind==="fire"||p.kind==="burst"){ctx.fillStyle=p.kind==="fire"?"#f5a45e":"#e5d39a";ctx.beginPath();ctx.arc(p.x,p.y,10+(1-a)*25,0,Math.PI*2);ctx.fill();}else{ctx.strokeStyle="#f1dfb2";ctx.lineWidth=3;ctx.beginPath();ctx.arc(p.x,p.y,12+(1-a)*12,-1,1.1);ctx.stroke();}ctx.globalAlpha=1;});floating.forEach(f=>{ctx.globalAlpha=Math.min(1,f.life*1.5);ctx.fillStyle="#f0dfb5";ctx.font="bold 12px serif";ctx.textAlign="center";ctx.fillText(f.text,f.x,f.y-(1-f.life)*20);ctx.globalAlpha=1;});}
function updateCamera(){camera.x=Math.max(0,Math.min(WORLD_WIDTH-W,player.x-W/2));camera.y=Math.max(0,Math.min(WORLD_HEIGHT-H,player.y-H/2));}
function resizeGameViewport(){const box=canvas.getBoundingClientRect();if(!box.width||!box.height)return;const ratio=box.width/box.height;let nextH=Math.min(WORLD_HEIGHT,576),nextW=Math.round(nextH*ratio);if(nextW>WORLD_WIDTH){nextW=WORLD_WIDTH;nextH=Math.round(nextW/ratio);}if(nextW<320){nextW=320;nextH=Math.min(WORLD_HEIGHT,Math.round(nextW/ratio));}if(nextW===W&&nextH===H)return;W=nextW;H=nextH;canvas.width=W;canvas.height=H;ctx.imageSmoothingEnabled=true;ctx.imageSmoothingQuality="high";updateCamera();}
new ResizeObserver(resizeGameViewport).observe(canvas);
function drawCollisionOverlay(){
 ctx.save();
 const left=Math.floor(camera.x/TILE),right=Math.min(map[0].length,Math.ceil((camera.x+W)/TILE));
 const top=Math.floor(camera.y/TILE),bottom=Math.min(map.length,Math.ceil((camera.y+H)/TILE));
 ctx.lineWidth=1;
 ctx.strokeStyle="#e7a28d";
 ctx.fillStyle="#e7a28d33";
 for(let row=top;row<bottom;row++)for(let col=left;col<right;col++){
  if(!world.isSolidTile(row,col))continue;
  ctx.beginPath();ctx.rect(col*TILE,row*TILE,TILE,TILE);ctx.fill();ctx.stroke();
 }
 ctx.lineWidth=2;
 ctx.strokeStyle="#a9dbcf";
 ctx.fillStyle="#a9dbcf26";
 for(const shape of world.activeObjectColliders(liveCollision.objects)){
  ctx.beginPath();
  if(shape.type==="circle")ctx.arc(shape.x,shape.y,shape.r,0,Math.PI*2);
  else ctx.rect(shape.x,shape.y,shape.width,shape.height);
  ctx.fill();ctx.stroke();
 }
 for(const policy of world.collisionPolicies.filter(item=>item.shape==="mask"))for(const contour of world.maskContours(policy.id)){
  ctx.beginPath();contour.points.forEach((point,index)=>index?ctx.lineTo(point.x,point.y):ctx.moveTo(point.x,point.y));ctx.closePath();ctx.fill();ctx.stroke();
 }
 ctx.strokeStyle="#f4d17c";
 ctx.beginPath();ctx.arc(player.x,player.y,world.playerRadius,0,Math.PI*2);ctx.stroke();
 ctx.restore();
}
function renderBattle(){
 // The fixed DOM battle scene owns its art and controls; keep the canvas clear to avoid a second, misaligned battle layer.
 ctx.clearRect(0,0,W,H);return;
 const bg=battleBackground;
 if(bg.complete&&bg.naturalWidth)ctx.drawImage(bg,0,0,W,H);else{const sky=ctx.createLinearGradient(0,0,0,H);sky.addColorStop(0,"#bac8bb");sky.addColorStop(.56,"#ded7bd");sky.addColorStop(1,"#89947d");ctx.fillStyle=sky;ctx.fillRect(0,0,W,H);}
 ctx.fillStyle="#89947d";ctx.fillRect(0,H*.67,W,H*.33);
 ctx.save();ctx.globalAlpha=.25;polygon([[0,H*.67],[W*.16,H*.44],[W*.29,H*.64],[W*.45,H*.38],[W*.62,H*.65],[W*.79,H*.42],[W,H*.64],[W,H*.78],[0,H*.78]],"#52634f");ctx.restore();
 ctx.fillStyle="#342d27da";ctx.fillRect(W*.29,14,W*.42,60);ctx.strokeStyle="#d1b878";ctx.strokeRect(W*.29,14,W*.42,60);ctx.fillStyle="#f1dfb6";ctx.textAlign="center";ctx.font="bold 20px serif";ctx.fillText("青岚谷 · 妖兽遭遇",W/2,40);ctx.font="12px serif";ctx.fillText(combatEnemy?.name||"",W/2,60);
 if(combatEnemy){
  const playerDirection=spriteDirections[player.facing]??0,playerFrame=playerDirection*2,heroX=W*.24,enemyX=W*.76,floor=H*.68;
  ctx.fillStyle="#25221f55";ctx.beginPath();ctx.ellipse(heroX,floor,56,12,0,0,Math.PI*2);ctx.fill();ctx.beginPath();ctx.ellipse(enemyX,floor,61,13,0,0,Math.PI*2);ctx.fill();
  if(combatEnemy.windup>0){ctx.save();ctx.strokeStyle="#d9974f";ctx.lineWidth=4;ctx.globalAlpha=.75+.2*Math.sin(gameTime*15);ctx.beginPath();ctx.arc(enemyX,floor-54,48+Math.sin(gameTime*6)*5,0,Math.PI*2);ctx.stroke();ctx.restore();}
  ctx.fillStyle="#271f1ddd";ctx.fillRect(W*.58,84,W*.3,28);ctx.strokeStyle="#c8ac71";ctx.strokeRect(W*.58,84,W*.3,28);ctx.fillStyle="#f0dfb6";ctx.textAlign="left";ctx.font="13px serif";ctx.fillText(combatEnemy.name+"  "+combatEnemy.hp+" / "+combatEnemy.maxHp,W*.6,78);ctx.fillStyle="#ad3c2c";ctx.fillRect(W*.59,90,W*.28*Math.max(0,combatEnemy.hp/combatEnemy.maxHp),8);
 }
 ctx.fillStyle="#251e1de8";ctx.fillRect(W*.07,H-105,W*.86,82);ctx.strokeStyle="#c9ae71";ctx.strokeRect(W*.07,H-105,W*.86,82);ctx.fillStyle="#f0dfb6";ctx.textAlign="left";ctx.font="13px serif";ctx.fillText("韓立 · 气血 "+player.hp+" / "+player.maxHp+"    灵力 "+player.mp+" / "+player.maxMp,W*.095,H-76);ctx.font="12px serif";ctx.fillStyle="#dfcc9f";ctx.fillText(combatEnemy?.windup>0?"妖兽蓄势 · "+enemyAttackProfile(combatEnemy.kind,combatEnemy.attackType||combatEnemy.nextAttackType,combatEnemy.phase).label+" · 移动闪避":"御剑斩 J　火符术 K　WASD 闪避　Esc 撤离",W*.095,H-49);ctx.textAlign="right";ctx.fillStyle="#f3d990";ctx.fillText(combatEnemy?.recovery>0?"妖兽破绽 · 把握反击":"秘境战场 · 观察攻击预警",W*.9,H-49);
 if(combatResultTimer>0){ctx.fillStyle="#101310aa";ctx.fillRect(0,0,W,H);ctx.fillStyle="#f5dfa0";ctx.textAlign="center";ctx.font="bold 30px serif";ctx.fillText($("battleMessage").textContent,W/2,H*.42);ctx.font="14px serif";ctx.fillText("片刻后回到青岚谷",W/2,H*.42+28);}
}
const battleBackground=new Image();battleBackground.src="./assets/qinglan-valley-opening.jpg";
function render(){
 canvas.dataset.playerX=String(player.x);canvas.dataset.playerY=String(player.y);
 if(mode==="combat"){renderBattle();return;}
 ctx.clearRect(0,0,W,H);updateCamera();ctx.save();ctx.beginPath();ctx.rect(0,0,W,H);ctx.clip();ctx.translate(-camera.x,-camera.y);drawGround();
 // Painter-order all world props and actors by their ground-contact Y.
 // Visual height must not decide depth: tree canopies remain above the
 // character only while the trunk's foot is behind the character.
 const depth=[];
 depth.push({y:regionGate.y,draw:()=>{ctx.save();ctx.strokeStyle="#e3cd8d";ctx.lineWidth=2;ctx.beginPath();ctx.ellipse(regionGate.x,regionGate.y,20,10,0,0,Math.PI*2);ctx.stroke();ctx.fillStyle="#f3dfad";ctx.font="11px serif";ctx.textAlign="center";ctx.fillText("听泉溪 · 入口",regionGate.x,regionGate.y-16);ctx.restore();}});
 obstacles.forEach(o=>{const scale=o.r*2.45/112;depth.push({y:objectDepth("moss-rock",o.id,o.y,scale),draw:()=>drawObject("moss-rock",o.id,o.x,o.y,scale)});});
 trees.forEach(([x,y,scale],i)=>{const id="tree-trunk-"+i,asset=["ancient-pine","golden-ginkgo","blue-cedar"][i%3];depth.push({y:objectDepth(asset,id,y,scale),draw:()=>drawObject(asset,id,x,y,scale)});});
 depth.push({y:objectDepth("mountain-shrine","shrine",world.locations.shrine.y),draw:drawShrine});
 depth.push({y:objectDepth("spirit-spring","spring",spring.y),draw:drawSpring});
 depth.push({y:objectDepth("old-wood-chest","chest",chest.y),draw:drawChest});
 herbs.forEach(h=>depth.push({y:objectDepth("spirit-herb",h.id,h.y),draw:()=>drawHerb(h)}));
 depth.push({y:objectDepth("npc","npc",npc.y),draw:()=>drawPerson(npc.x,npc.y,"npc",gameTime,facingFromDelta(player.x-npc.x,player.y-npc.y))});
 residents.forEach(person=>depth.push({y:person.y,draw:()=>drawResident(person)}));
 enemies.forEach(e=>depth.push({y:objectDepth(e.kind==="fox"?"mist-fox":"stone-wolf",e.id,e.y),draw:()=>drawBeast(e)}));
 if(!(player.invulnerable>0&&Math.floor(gameTime*18)%2===0))depth.push({y:player.y+11,draw:()=>drawPerson(player.x,player.y,"player",player.walk,player.facing)});
 depth.sort((a,b)=>a.y-b.y);
 depth.forEach(item=>item.draw());
 drawEffects();
 if(collisionOverlay.getAttribute("aria-pressed")==="true")drawCollisionOverlay();
 const nearGate=dist(player,regionGate)<36;const nearbyResident=residents.some(person=>dist(player,person)<person.interactionRadius),near=nearbyResident||dist(player,npc)<npc.interactionRadius||dist(player,chest)<chest.interactionRadius||dist(player,spring)<spring.interactionRadius||dist(player,shrine)<shrine.interactionRadius;
 if(mode==="exploration"&&near){ctx.fillStyle="#10221ee8";ctx.fillRect(player.x-30,player.y+25,60,19);ctx.strokeStyle="#cbb77e";ctx.strokeRect(player.x-30,player.y+25,60,19);ctx.fillStyle="#ead7a5";ctx.font="10px serif";ctx.textAlign="center";ctx.fillText(nearbyResident?"E 交谈":"E 交互",player.x,player.y+38);}
 if(mode==="exploration"&&nearGate){ctx.fillStyle="#10221ee8";ctx.fillRect(player.x-45,player.y+25,90,19);ctx.fillStyle="#ead7a5";ctx.font="10px serif";ctx.textAlign="center";ctx.fillText("E 前往听泉溪",player.x,player.y+38);}
 const zone=player.x>1080?"东境古道":player.x>820?"竹影溪桥":player.x>430?"西谷药圃":"青岚谷口";$("zoneCaption").textContent="青岚谷 · "+zone;
 ctx.drawImage(fogLayer,0,0);
 ctx.restore();
}
function frame(now){const dt=Math.min(.04,(now-last)/1000||0);last=now;update(dt);revealExploration();render();drawMinimap();requestAnimationFrame(frame);}
const keyboardActions=Object.freeze({__proto__:null,e:interact,j:attack,k:castSkill,r:meditate,t:cultivate,q:usePill});
$("battleOverlay").addEventListener("click",event=>{const action=event.target.closest("[data-action]")?.dataset.action;if(action==="flee")returnFromEncounter({retreat:true});else if(action==="attack")attack();else if(action==="skill")castSkill();else if(action==="pill")useBattlePill();});
const menuPanels=document.querySelectorAll(".hud-panel");
window.addEventListener("keydown",event=>{
 const key=event.key.toLowerCase();
 if(Array.from(menuPanels).some(panel=>panel.matches(":popover-open")))return;
 if(key==="escape"&&regionActive){leaveStreamRegion();return;}
 if(key==="escape"){
 if(mode==="exploration"){setMode("paused");Object.keys(keys).forEach(name=>keys[name]=false);}
  else if(mode==="paused")setMode("exploration");
  else if(mode==="combat")returnFromEncounter({retreat:true});
  else if(mode==="dialogue")closeDialog();
  return;
 }
 if(key==="enter"&&mode==="dialogue"){
  event.preventDefault();
  closeDialog();
  return;
 }
 if(!["exploration","combat"].includes(mode))return;
 if(["arrowup","arrowdown","arrowleft","arrowright"].includes(key))event.preventDefault();
 const action=keyboardActions[key];
 if(regionActive&&action&&key!=="e")return;
 if(typeof action==="function")action();
 else keys[key]=true;
});
window.addEventListener("keyup",e=>{keys[e.key.toLowerCase()]=false;});
const explorationInfoToggle=$("explorationInfoToggle"),explorationInfo=$("explorationInfo");
explorationInfoToggle.addEventListener("click",()=>{
 const expanded=explorationInfoToggle.getAttribute("aria-expanded")!=="true";
 explorationInfoToggle.setAttribute("aria-expanded",String(expanded));
 explorationInfo.dataset.open=String(expanded);
 explorationInfoToggle.textContent=expanded?"收起地图与任务":"地图与任务";
});
const touchPointerKeys=new Map();
const touchControls=document.querySelector(".touch-controls");
if(touchControls){
 touchControls.querySelectorAll("[data-move]").forEach(button=>{
  const key=button.dataset.move;
  const release=event=>{
   const pointers=touchPointerKeys.get(key);
   if(!pointers||!pointers.delete(event.pointerId))return;
   if(!pointers.size){touchPointerKeys.delete(key);keys[key]=false;}
  };
  button.addEventListener("pointerdown",event=>{
   event.preventDefault();
 if(mode!=="exploration"&&mode!=="combat")return;
   let pointers=touchPointerKeys.get(key);
   if(!pointers){pointers=new Set();touchPointerKeys.set(key,pointers);}
   pointers.add(event.pointerId);keys[key]=true;
   try{button.setPointerCapture(event.pointerId);}catch(_){}
  });
  for(const type of ["pointerup","pointercancel","lostpointercapture"])button.addEventListener(type,release);
 });
 $("breakthroughBtn").addEventListener("click",attemptBreakthrough);
 const actions={interact,attack,skill:castSkill,meditate,cultivate,breakthrough:attemptBreakthrough,pill:usePill};
 touchControls.querySelectorAll("[data-action]").forEach(button=>{
  button.addEventListener("pointerdown",event=>{
   event.preventDefault();
   if(regionActive&&button.dataset.action!=="interact")return;
   if(mode==="combat"){if(button.dataset.action==="flee")returnFromEncounter({retreat:true});else if(button.dataset.action==="pill")useBattlePill();else actions[button.dataset.action]?.();}else if(mode==="exploration")actions[button.dataset.action]?.();
  });
 });
}
window.addEventListener("blur",()=>{Object.keys(keys).forEach(k=>keys[k]=false);touchPointerKeys.clear();});
updateHUD();updateCalendar();requestAnimationFrame(frame);
})();
