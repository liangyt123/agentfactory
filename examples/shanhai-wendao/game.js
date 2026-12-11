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
const sceneAssets = await loadSceneAssets();
(() => {
"use strict";
const world=window.ShGameWorld;if(!world)throw new Error("ShGameWorld must load before game.js");const canvas=document.getElementById("game"),WORLD_WIDTH=world.width,WORLD_HEIGHT=world.height,W=Math.min(WORLD_WIDTH,960),H=Math.min(WORLD_HEIGHT,576);canvas.width=W;canvas.height=H;const ctx=canvas.getContext("2d"),TILE=world.tileSize;const camera={x:0,y:0};
ctx.imageSmoothingEnabled=false;
const $=id=>document.getElementById(id),keys=Object.create(null);
const map=world.map,obstacles=world.rocks,trees=world.trees;
const npc={...world.locations.npc,name:"玄清道人"},spring={...world.locations.spring},chest={...world.locations.chest,opened:false};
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
const player={...world.locations.spawn,hp:100,maxHp:100,mp:45,maxMp:60,qi:10,stones:0,facing:"right",attack:0,skill:0,invulnerable:0,walk:0,moving:false,motionState:"idle"};
let inventory=createStartingInventory(),inventoryFilter="all",inventorySort="default";
const cultivation=createProgressionState();
let techniques=createTechniqueState(),meditation=createMeditationState();
function derivedCombatStats(){const gear=equipmentStats(inventory),realm=realmStats(cultivation.realm),arts=techniqueStats(techniques,cultivation.realm);return {maxHp:realm.maxHp+gear.maxHp,maxMp:realm.maxMp+gear.maxMp+arts.maxMp,attack:38+gear.attack,defense:gear.defense+arts.defense,firePower:68+gear.firePower};}
function refreshDerivedStats({restoreGrowth=false}={}){const previousHp=player.maxHp,previousMp=player.maxMp,stats=derivedCombatStats();player.maxHp=stats.maxHp;player.maxMp=stats.maxMp;player.hp=Math.min(player.maxHp,player.hp+(restoreGrowth?Math.max(0,player.maxHp-previousHp):0));player.mp=Math.min(player.maxMp,player.mp+(restoreGrowth?Math.max(0,player.maxMp-previousMp):0));}
function herbCount(){return countItem(inventory,"spirit-herb");}
function pillCount(){return countItem(inventory,"recovery-pill");}
const SPRING_QUEST_OBJECTIVES=["shrine","spring"];
const SIDE_QUEST_OBJECTIVES=["meditation"];
const GUARDIAN_QUEST_OBJECTIVES=["guardian-defeated"];
const springQuest=createQuestState(SPRING_QUEST_OBJECTIVES);
const sideQuest=createQuestState(SIDE_QUEST_OBJECTIVES);
const guardianQuest=createQuestState(GUARDIAN_QUEST_OBJECTIVES);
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
 return true;
}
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
function openDialog(name,text,action=null,avatar="玄"){$("dialogueName").textContent=name;$("dialogueText").textContent=text;$("dialogueAvatar").textContent=avatar;$("dialogue").classList.remove("hidden");setMode("dialogue");dialogAction=action;Object.keys(keys).forEach(k=>keys[k]=false);}
function closeDialog(){$("dialogue").classList.add("hidden");setMode("exploration");const action=dialogAction;dialogAction=null;if(action)action();}
$("dialogueNext").addEventListener("click",closeDialog);
$("startBtn").addEventListener("click",()=>{started=true;setMode("exploration");$("startOverlay").classList.add("dismissed");toast("青岚谷 · 祝你道途顺遂");});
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
const SAVE_KEY="shanhai-wendao-save-v10";
const LEGACY_SAVE_KEYS=["shanhai-wendao-save-v9","shanhai-wendao-save-v8","shanhai-wendao-save-v7","shanhai-wendao-save-v6","shanhai-wendao-save-v5","shanhai-wendao-save-v4","shanhai-wendao-save-v3","shanhai-wendao-save-v2"];
function saveGame(){
 const data={version:10,calendarSeconds,cultivation:{...cultivation},techniques:{learned:[...techniques.learned],active:techniques.active},meditation:{...meditation},springQuest:{...springQuest,objectives:{...springQuest.objectives}},sideQuest:{...sideQuest,objectives:{...sideQuest.objectives}},guardianQuest:{...guardianQuest,objectives:{...guardianQuest.objectives}},inventory:{items:inventory.items.map(item=>({...item})),equipment:{...inventory.equipment}},player:{x:player.x,y:player.y,hp:player.hp,mp:player.mp,qi:player.qi,stones:player.stones,facing:player.facing},quest:{...quest},herbs:herbs.map(h=>h.taken),enemies:enemies.map(e=>({id:e.id,x:e.x,y:e.y,alive:e.alive,hp:e.hp})),chest:chest.opened};
 try{localStorage.setItem(SAVE_KEY,JSON.stringify(data));toast("修行记录已保存");return true;}
 catch(e){toast("浏览器不允许写入本地存档");return false;}
}
function validateSave(d){
 if(!d||![2,3,4,5,6,7,8,9,10].includes(d.version)||!d.player||!d.quest)return false;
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
 const maxHp=base.maxHp+gear.maxHp,maxMp=base.maxMp+gear.maxMp+arts.maxMp;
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
 if(player.moving)player.walk+=dt*10;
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
function interact(){
 if(mode!=="exploration")return;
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
function attack(){
 if(mode!=="exploration"||player.attack>0)return;
 player.attack=SWORD_ATTACK_SECONDS;
 swordReady=SWORD_ATTACK_SECONDS+SWORD_READY_SECONDS;
 swordFacing=player.facing;
 const target=enemies.filter(e=>e.alive&&!e.dormant&&dist(player,e)<e.interactionRadius).sort((a,b)=>dist(player,a)-dist(player,b))[0];
 if(target)damageEnemy(target,derivedCombatStats().attack,"sword");
 else{
  const angle=spriteDirections[swordFacing]*(-Math.PI/4)+Math.PI/2;
  particles.push({x:player.x+Math.cos(angle)*24,y:player.y+Math.sin(angle)*24,life:.22,kind:"slash",facing:swordFacing});
 }
}
function castSkill(){if(mode!=="exploration"||player.skill>0)return;const technique=activeTechnique(techniques,cultivation.realm);if(!technique){toast("当前功法状态无效");return;}if(player.mp<technique.mpCost||player.qi<technique.qiCost){toast("灵力或灵气不足 · 去灵泉吐纳");return;}const target=enemies.filter(e=>e.alive&&!e.dormant&&dist(player,e)<225).sort((a,b)=>dist(player,a)-dist(player,b))[0];if(!target){toast("附近没有可锁定的妖兽");return;}player.mp-=technique.mpCost;player.qi-=technique.qiCost;player.skill=.75;damageEnemy(target,Math.round(derivedCombatStats().firePower*technique.powerMultiplier),"fire");particles.push({x:target.x,y:target.y,life:.65,kind:"burst"});updateHUD();}
function grantExperience(amount,source=player){const result=awardExperience(cultivation,amount);Object.assign(cultivation,result.state);if(result.breakthroughs.length)refreshDerivedStats({restoreGrowth:true});floating.push({x:source.x,y:source.y-42,text:"修为 +"+amount,life:1.1});updateHUD();return result;}
function damageEnemy(enemy,amount,kind){
 if(!enemy?.alive||enemy.dormant)return;
 const resolvedDamage=resolvePlayerDamage(amount,enemy);if(resolvedDamage===null)return;
 enemy.hp=Math.max(0,enemy.hp-resolvedDamage);enemy.hit=.18;
 particles.push({x:enemy.x,y:enemy.y-10,life:.55,kind:kind==="fire"?"fire":"slash",facing:player.facing});
 floating.push({x:enemy.x,y:enemy.y-28,text:"-"+resolvedDamage+(enemy.recovery>0?" · 破绽":""),life:.8});
 if(enemy.hp===0&&enemy.alive){
  enemy.alive=false;enemy.moving=false;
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
  updateHUD();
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
 if(mode!=="exploration")return;
 gameTime+=dt;
 calendarSeconds+=dt;
 updateCalendar();
 meditation=advanceMeditationCooldown(meditation,dt);
 updatePracticeUI();
 if(player.invulnerable>0)player.invulnerable-=dt;
 player.attack=Math.max(0,player.attack-dt);swordReady=Math.max(0,swordReady-dt);if(player.skill>0)player.skill-=dt;
 const dx=(keys.d||keys.arrowright?1:0)-(keys.a||keys.arrowleft?1:0),dy=(keys.s||keys.arrowdown?1:0)-(keys.w||keys.arrowup?1:0);
 movePlayer(dx,dy,dt);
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
  Object.assign(enemy,{windup:attack.windup,cooldown:attack.cooldown,recovery:attack.recovery,attackType:attack.attackType,nextAttackType:attack.nextAttackType});
  if(attack.started)enemy.moving=false;
  if(attack.hit&&player.invulnerable<=0){
   const resolvedProfile=enemyAttackProfile(enemy.kind,attack.resolvedType,enemy.phase);
   const incomingDamage=Math.max(1,resolvedProfile.damage-derivedCombatStats().defense);
   player.hp=Math.max(0,player.hp-incomingDamage);player.invulnerable=.55;
   floating.push({x:player.x,y:player.y-30,text:"-"+incomingDamage,life:.65});
   if(player.hp===0)respawnPlayer();else updateHUD();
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
 renderInventory();renderAlchemy();renderTechniques();
}
function polygon(points,fill,stroke=null,width=1){ctx.beginPath();ctx.moveTo(points[0][0],points[0][1]);for(let i=1;i<points.length;i++)ctx.lineTo(points[i][0],points[i][1]);ctx.closePath();ctx.fillStyle=fill;ctx.fill();if(stroke){ctx.strokeStyle=stroke;ctx.lineWidth=width;ctx.stroke();}}
const terrainPalette={
 G:{base:"#3f5e45",light:"#9aab702b",shade:"#243c2c38"},
 P:{base:"#85755a",light:"#cbb18a44",shade:"#4e463a49"},
 W:{base:"#31575d",light:"#9ac2b437",shade:"#1c3f4d6a"},
 T:{base:"#203b34",light:"#6e896142",shade:"#14292255"}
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
map.forEach((row,y)=>Array.from(row).forEach((kind,x)=>{
 const variants=terrainTiles[kind];
 const variant=((Math.imul(x,73856093)^Math.imul(y,19349663))>>>0)%variants.length;
 terrainContext.drawImage(variants[variant],x*TILE,y*TILE);
}));
function drawGround(){ctx.drawImage(terrainLayer,0,0);}
const minimap=$("minimap");
const mapContext=minimap.getContext("2d");
const mapScale=Math.min(minimap.width/WORLD_WIDTH,minimap.height/WORLD_HEIGHT);
const mapOffsetX=(minimap.width-WORLD_WIDTH*mapScale)/2;
const mapOffsetY=(minimap.height-WORLD_HEIGHT*mapScale)/2;
const minimapBase=document.createElement("canvas");
minimapBase.width=minimap.width;minimapBase.height=minimap.height;
const minimapBaseContext=minimapBase.getContext("2d");
minimapBaseContext.drawImage(terrainLayer,mapOffsetX,mapOffsetY,WORLD_WIDTH*mapScale,WORLD_HEIGHT*mapScale);
function drawMapMarker(point,color,radius){
 mapContext.beginPath();
 mapContext.arc(mapOffsetX+point.x*mapScale,mapOffsetY+point.y*mapScale,radius,0,Math.PI*2);
 mapContext.fillStyle=color;
 mapContext.fill();
}
function drawMinimap(){
 mapContext.clearRect(0,0,minimap.width,minimap.height);
 mapContext.drawImage(minimapBase,0,0);
 mapContext.strokeStyle="#e9d69e88";
 mapContext.strokeRect(mapOffsetX+camera.x*mapScale,mapOffsetY+camera.y*mapScale,W*mapScale,H*mapScale);
 drawMapMarker(npc,"#e9c979",3);
 enemies.filter(enemy=>enemy.alive&&!enemy.dormant).forEach(enemy=>drawMapMarker(enemy,"#c7a2e7",2.5));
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
const playerSprite=new Image();playerSprite.src="./assets/sprites/player-8way-2frame.png";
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
  drawObject("npc","npc",x,y,1,"default",(spriteDirections[facing]??0)*2);
  ctx.fillStyle="#f0e4c5";ctx.font="10px serif";ctx.textAlign="center";ctx.fillText("玄清道人",x,y-53);return;
 }
 if(isPlayer&&playerSprite.complete&&playerSprite.naturalWidth){
  const swinging=player.attack>0, armed=swordReady>0;
  const direction=spriteDirections[swinging?swordFacing:facing]??0;
  const frameIndex=direction*2+(armed||!player.moving?0:Math.floor(frame*8)%2);
  const sx=(frameIndex%4)*64,sy=Math.floor(frameIndex/4)*64;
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
   ctx.drawImage(playerSprite,sx,sy,64,64,-24,-60,48,60);
   ctx.restore();
   ctx.save();
   ctx.translate(x+Math.cos(bearing)*(8+7*reach),y-18+Math.sin(bearing)*6);
   drawSword(bearing+swordAngle(progress));
  }else ctx.drawImage(playerSprite,sx,sy,64,64,x-24,y-49,48,60);
  ctx.restore();
  ctx.fillStyle="#d5e4cb";ctx.font="10px serif";ctx.textAlign="center";ctx.fillText("林砚",x,y-53);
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
 drawObject(boss||e.kind==="wolf"?"stone-wolf":"mist-fox",e.id,x,y,boss?1.42:1,"default",frame);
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
 ctx.strokeStyle="#f4d17c";
 ctx.beginPath();ctx.arc(player.x,player.y,world.playerRadius,0,Math.PI*2);ctx.stroke();
 ctx.restore();
}
function render(){
 ctx.clearRect(0,0,W,H);updateCamera();ctx.save();ctx.beginPath();ctx.rect(0,0,W,H);ctx.clip();ctx.translate(-camera.x,-camera.y);drawGround();
 // Painter-order all world props and actors by their ground-contact Y.
 // Visual height must not decide depth: tree canopies remain above the
 // character only while the trunk's foot is behind the character.
 const depth=[];
 obstacles.forEach(o=>{const scale=o.r*2.45/112;depth.push({y:objectDepth("moss-rock",o.id,o.y,scale),draw:()=>drawObject("moss-rock",o.id,o.x,o.y,scale)});});
 trees.forEach(([x,y,scale],i)=>{const id="tree-trunk-"+i;depth.push({y:objectDepth("ancient-pine",id,y,scale),draw:()=>drawObject("ancient-pine",id,x,y,scale)});});
 depth.push({y:objectDepth("mountain-shrine","shrine",world.locations.shrine.y),draw:drawShrine});
 depth.push({y:objectDepth("spirit-spring","spring",spring.y),draw:drawSpring});
 depth.push({y:objectDepth("old-wood-chest","chest",chest.y),draw:drawChest});
 herbs.forEach(h=>depth.push({y:objectDepth("spirit-herb",h.id,h.y),draw:()=>drawHerb(h)}));
 depth.push({y:objectDepth("npc","npc",npc.y),draw:()=>drawPerson(npc.x,npc.y,"npc",gameTime,facingFromDelta(player.x-npc.x,player.y-npc.y))});
 enemies.forEach(e=>depth.push({y:objectDepth(e.kind==="fox"?"mist-fox":"stone-wolf",e.id,e.y),draw:()=>drawBeast(e)}));
 if(!(player.invulnerable>0&&Math.floor(gameTime*18)%2===0))depth.push({y:player.y+11,draw:()=>drawPerson(player.x,player.y,"player",player.walk,player.facing)});
 depth.sort((a,b)=>a.y-b.y);
 depth.forEach(item=>item.draw());
 drawEffects();
 if(collisionOverlay.getAttribute("aria-pressed")==="true")drawCollisionOverlay();
 const near=dist(player,npc)<npc.interactionRadius||dist(player,chest)<chest.interactionRadius||dist(player,spring)<spring.interactionRadius||dist(player,shrine)<shrine.interactionRadius;
 if(mode==="exploration"&&near){ctx.fillStyle="#10221ee8";ctx.fillRect(player.x-27,player.y+25,54,19);ctx.strokeStyle="#cbb77e";ctx.strokeRect(player.x-27,player.y+25,54,19);ctx.fillStyle="#ead7a5";ctx.font="10px serif";ctx.textAlign="center";ctx.fillText("E 交互",player.x,player.y+38);}
 ctx.restore();
}
function frame(now){const dt=Math.min(.04,(now-last)/1000||0);last=now;update(dt);render();drawMinimap();requestAnimationFrame(frame);}
const keyboardActions=Object.freeze({__proto__:null,e:interact,j:attack,k:castSkill,r:meditate,t:cultivate,q:usePill});
const menuPanels=document.querySelectorAll(".hud-panel");
window.addEventListener("keydown",event=>{
 const key=event.key.toLowerCase();
 if(Array.from(menuPanels).some(panel=>panel.matches(":popover-open")))return;
 if(key==="escape"){
  if(mode==="exploration"){setMode("paused");Object.keys(keys).forEach(name=>keys[name]=false);}
  else if(mode==="paused")setMode("exploration");
  else if(mode==="dialogue")closeDialog();
  return;
 }
 if(key==="enter"&&mode==="dialogue"){
  event.preventDefault();
  closeDialog();
  return;
 }
 if(mode!=="exploration")return;
 if(["arrowup","arrowdown","arrowleft","arrowright"].includes(key))event.preventDefault();
 const action=keyboardActions[key];
 if(typeof action==="function")action();
 else keys[key]=true;
});
window.addEventListener("keyup",e=>{keys[e.key.toLowerCase()]=false;});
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
   if(mode!=="exploration")return;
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
   if(mode==="exploration")actions[button.dataset.action]?.();
  });
 });
}
window.addEventListener("blur",()=>{Object.keys(keys).forEach(k=>keys[k]=false);touchPointerKeys.clear();});
updateHUD();updateCalendar();requestAnimationFrame(frame);
if(new URLSearchParams(location.search).has("test"))window.__GAME_TEST__={snapshot:()=>({started,mode,gameTime,sceneAssetsReady:true,treeObjectReady:true,rockObjectReady:true,shrineObjectReady:true,springObjectReady:true,chestObjectReady:true,chestOpenObjectReady:true,herbObjectReady:true,player:{...player,herbCount:herbCount(),pills:pillCount()},questLifecycle:deriveQuestLifecycle({accepted:quest.accepted,completed:quest.completed,objectivesComplete:herbCount()>=3&&quest.kills>=1}),inventory:{items:inventory.items.map(item=>({...item})),equipment:{...inventory.equipment}},equipmentStats:equipmentStats(inventory),combatStats:derivedCombatStats(),cultivation:{...cultivation,realmName:REALM_STAGES[cultivation.realm],nextXp:experienceRequired(cultivation.realm),lifecycle:deriveCultivationLifecycle({realm:cultivation.realm,maxRealm:REALM_STAGES.length-1,xp:cultivation.xp,requiredXp:experienceRequired(cultivation.realm),atRitualSite:dist(player,shrine)<shrine.interactionRadius,resourcesAvailable:herbCount()>=3&&pillCount()>=1&&player.stones>=30})},techniques:{learned:[...techniques.learned],active:techniques.active},meditation:{...meditation},breakthroughReady:cultivation.realm<REALM_STAGES.length-1&&cultivation.xp>=experienceRequired(cultivation.realm),techniqueStats:techniqueStats(techniques,cultivation.realm),quest:{...quest},springQuest:{...springQuest,objectives:{...springQuest.objectives}},sideQuest:{...sideQuest,objectives:{...sideQuest.objectives}},guardianQuest:{...guardianQuest,objectives:{...guardianQuest.objectives}},herbs:herbs.map(h=>({...h})),enemies:enemies.map(e=>({id:e.id,x:e.x,y:e.y,alive:e.alive,hp:e.hp,dormant:e.dormant,moving:e.moving,lifecycle:deriveEnemyLifecycle(e),spriteFrame:beastSpriteFrame(e)})),enemyTelegraphs:enemies.map(e=>({id:e.id,windup:e.windup,cooldown:e.cooldown,recovery:e.recovery,pattern:e.attackType||e.nextAttackType,phase:e.phase})),camera:{...camera},playerSpriteReady:playerSprite.complete&&playerSprite.naturalWidth>0,slashVfxReady:slashVfx.complete&&slashVfx.naturalWidth>0,fireVfxReady:fireVfx.complete&&fireVfx.naturalWidth>0,npcSpriteReady:sceneAssets.images.get("npc").complete&&sceneAssets.images.get("npc").naturalWidth>0,foxSpriteReady:sceneAssets.images.get("mist-fox").complete&&sceneAssets.images.get("mist-fox").naturalWidth>0,wolfSpriteReady:sceneAssets.images.get("stone-wolf").complete&&sceneAssets.images.get("stone-wolf").naturalWidth>0,input:{right:!!(keys.d||keys.arrowright),down:!!(keys.s||keys.arrowdown),left:!!(keys.a||keys.arrowleft),up:!!(keys.w||keys.arrowup)},dialogOpen:!$("dialogue").classList.contains("hidden")})};
})();
