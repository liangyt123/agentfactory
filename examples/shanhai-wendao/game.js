(() => {
"use strict";
const world=window.ShGameWorld;if(!world)throw new Error("ShGameWorld must load before game.js");const canvas=document.getElementById("game"),WORLD_WIDTH=world.width,WORLD_HEIGHT=world.height,W=Math.min(WORLD_WIDTH,960),H=Math.min(WORLD_HEIGHT,576);canvas.width=W;canvas.height=H;const ctx=canvas.getContext("2d"),TILE=world.tileSize;const camera={x:0,y:0};
ctx.imageSmoothingEnabled=false;
const $=id=>document.getElementById(id),keys=Object.create(null);
const map=world.map,obstacles=world.rocks,trees=world.trees;
const npc={...world.locations.npc,name:"玄清道人"},spring={...world.locations.spring},chest={...world.locations.chest,opened:false};
const herbs=world.locations.herbs.map(h=>({...h,taken:false}));
const enemyProfiles=[
  {name:"雾尾灵狐",kind:"fox",hp:70,maxHp:70,speed:38},
  {name:"山魈",kind:"wolf",hp:90,maxHp:90,speed:31}
];
const enemies=world.locations.enemies.map((location,index)=>({...location,...enemyProfiles[index],alive:true,cooldown:0,hit:0}));
const player={...world.locations.spawn,hp:100,maxHp:100,mp:45,maxMp:60,qi:10,stones:0,pills:1,herbCount:0,facing:"right",attack:0,skill:0,invulnerable:0,walk:0};
const quest={accepted:false,completed:false,kills:0};
let started=false,mode="title",dialogAction=null,last=0,toastTimer=0,particles=[],floating=[],gameTime=0;
const modeTransitions={title:["exploration"],exploration:["dialogue","paused"],dialogue:["exploration"],paused:["exploration"]};
function setMode(next){if(!modeTransitions[mode]?.includes(next))return false;mode=next;document.body.dataset.gameMode=mode;const overlay=$("pauseOverlay");if(overlay)overlay.classList.toggle("hidden",mode!=="paused");return true;}
function toast(message){const n=$("toast");n.textContent=message;n.classList.add("show");toastTimer=2.1;}
function openDialog(name,text,action=null,avatar="玄"){$("dialogueName").textContent=name;$("dialogueText").textContent=text;$("dialogueAvatar").textContent=avatar;$("dialogue").classList.remove("hidden");setMode("dialogue");dialogAction=action;Object.keys(keys).forEach(k=>keys[k]=false);}
function closeDialog(){$("dialogue").classList.add("hidden");setMode("exploration");const action=dialogAction;dialogAction=null;if(action)action();}
$("dialogueNext").addEventListener("click",closeDialog);
$("startBtn").addEventListener("click",()=>{started=true;setMode("exploration");$("startOverlay").classList.add("dismissed");toast("青岚谷 · 祝你道途顺遂");});
$("resumeBtn").addEventListener("click",()=>{if(mode==="paused")setMode("exploration");});
$("saveBtn").addEventListener("click",saveGame);
$("loadBtn").addEventListener("click",()=>{if(loadGame())toast("存档读取成功");else toast("尚无可用存档");});
const SAVE_KEY="shanhai-wendao-save-v2";
function saveGame(){const data={version:2,player:{x:player.x,y:player.y,hp:player.hp,mp:player.mp,qi:player.qi,stones:player.stones,pills:player.pills,herbCount:player.herbCount,facing:player.facing},quest:{...quest},herbs:herbs.map(h=>h.taken),enemies:enemies.map(e=>({id:e.id,x:e.x,y:e.y,alive:e.alive,hp:e.hp})),chest:chest.opened};try{localStorage.setItem(SAVE_KEY,JSON.stringify(data));toast("修行记录已保存");return true;}catch(e){toast("浏览器不允许写入本地存档");return false;}}
function validateSave(d){if(!d||d.version!==2||!d.player||!d.quest)return false;const p=d.player,q=d.quest;const between=(v,min,max)=>Number.isFinite(v)&&v>=min&&v<=max;if(!between(p.x,10,WORLD_WIDTH-10)||!between(p.y,10,WORLD_HEIGHT-10)||world.isBlocked(p.x,p.y,world.playerRadius))return false;if(!between(p.hp,1,player.maxHp)||!between(p.mp,0,player.maxMp)||!between(p.qi,0,100))return false;if(!Number.isInteger(p.stones)||p.stones<0||!Number.isInteger(p.pills)||p.pills<0||p.pills>5||!Number.isInteger(p.herbCount)||p.herbCount<0||p.herbCount>herbs.length)return false;if(!["up","up-left","left","down-left","down","down-right","right","up-right"].includes(p.facing))return false;if(typeof q.accepted!=="boolean"||typeof q.completed!=="boolean"||!Number.isInteger(q.kills)||q.kills<0||q.kills>enemies.length)return false;if(!Array.isArray(d.herbs)||d.herbs.length!==herbs.length||!d.herbs.every(v=>typeof v==="boolean"))return false;if(d.herbs.filter(Boolean).length!==p.herbCount||(!q.accepted&&p.herbCount>0))return false;if(!Array.isArray(d.enemies)||d.enemies.length!==enemies.length)return false;const seen=new Set();let dead=0;for(const current of enemies){const saved=d.enemies.find(e=>e&&e.id===current.id);if(!saved||seen.has(saved.id)||typeof saved.alive!=="boolean"||!between(saved.hp,0,current.maxHp))return false;seen.add(saved.id);if(saved.alive&&saved.hp<=0)return false;if(!saved.alive&&saved.hp!==0)return false;if(!saved.alive)dead++;}if(seen.size!==enemies.length||q.kills!==dead)return false;if(q.completed&&(!q.accepted||p.herbCount<3||q.kills<1))return false;return typeof d.chest==="boolean";}
function loadGame(){try{const raw=localStorage.getItem(SAVE_KEY);if(!raw)return false;const d=JSON.parse(raw);if(!validateSave(d))return false;for(const key of ["x","y","hp","mp","qi","stones","pills","herbCount","facing"])player[key]=d.player[key];player.attack=0;player.skill=0;player.invulnerable=0;player.walk=0;Object.assign(quest,d.quest);herbs.forEach((h,i)=>h.taken=d.herbs[i]);enemies.forEach(e=>{const saved=d.enemies.find(x=>x.id===e.id);e.alive=saved.alive;e.hp=saved.hp;});chest.opened=d.chest;updateHUD();return true;}catch(e){return false;}}
function dist(a,b){return Math.hypot(a.x-b.x,a.y-b.y);}
function blocked(x,y,radius=world.playerRadius){return world.isBlocked(x,y,radius);}
function movePlayer(dx,dy,dt){if(!dx&&!dy)return;const len=Math.hypot(dx,dy);dx/=len;dy/=len;const sx=Math.sign(dx),sy=Math.sign(dy);if(sx&&sy)player.facing=(sy<0?"up":"down")+"-"+(sx<0?"left":"right");else if(sx)player.facing=sx<0?"left":"right";else player.facing=sy<0?"up":"down";const next=world.moveCircle(player.x,player.y,dx*168*dt,dy*168*dt,world.playerRadius);player.x=next.x;player.y=next.y;player.walk+=dt*10;}
function collectNearby(){if(!quest.accepted||quest.completed)return;herbs.forEach(h=>{if(!h.taken&&dist(player,h)<h.interactionRadius){h.taken=true;player.herbCount++;floating.push({x:h.x,y:h.y-12,text:"+ 灵息草",life:1.2});toast("获得灵息草");updateHUD();}});}
function interact(){if(mode!=="exploration")return;if(dist(player,npc)<npc.interactionRadius){if(!quest.accepted){openDialog("玄清道人","近来谷中灵气紊乱，雾尾灵狐与山魈也受了邪气侵染。替我采来三株灵息草，再驱逐一只妖兽，我便为你引气入体。",()=>{quest.accepted=true;updateHUD();toast("接取历练：谷中初试");});}else if(!quest.completed&&player.herbCount>=3&&quest.kills>=1){openDialog("玄清道人","不错，灵草齐备，妖气也已退散。此枚青纹玉佩赠你，愿你守心明性，步步问道。",()=>{quest.completed=true;player.stones+=30;player.qi=Math.min(100,player.qi+15);updateHUD();toast("历练完成 · 获得 30 灵石");});}else if(quest.completed){openDialog("玄清道人","修行不争一时快慢。灵泉仍在，山中尚有机缘，去看看吧。");}else{openDialog("玄清道人","历练尚未完成。灵息草 "+player.herbCount+"/3，驱逐妖兽 "+quest.kills+"/1。记得善用灵泉吐纳。");}return;}if(dist(player,chest)<chest.interactionRadius){if(!chest.opened){chest.opened=true;player.stones+=8;player.pills=Math.min(5,player.pills+1);updateHUD();toast("开启旧木匣 · 灵石 +8，回气散 +1");}else toast("木匣已经空了");return;}if(dist(player,spring)<spring.interactionRadius){meditate();return;}toast("附近没有可交互的事物");}
function meditate(){if(mode!=="exploration")return;if(dist(player,spring)>=spring.interactionRadius){toast("靠近灵泉后再吐纳");return;}player.qi=Math.min(100,player.qi+12);player.mp=Math.min(player.maxMp,player.mp+12);player.hp=Math.min(player.maxHp,player.hp+4);particles.push({x:spring.x,y:spring.y-16,life:1.1,kind:"aura"});updateHUD();toast("灵泉吐纳 · 灵气与灵力恢复");}
function attack(){if(mode!=="exploration"||player.attack>0)return;player.attack=.28;const target=enemies.filter(e=>e.alive&&dist(player,e)<e.interactionRadius).sort((a,b)=>dist(player,a)-dist(player,b))[0];if(target)damageEnemy(target,38,"sword");else particles.push({x:player.x+(player.facing==="left"?-24:player.facing==="right"?24:0),y:player.y+(player.facing==="up"?-24:player.facing==="down"?24:0),life:.22,kind:"slash",facing:player.facing});}
function castSkill(){if(mode!=="exploration"||player.skill>0)return;if(player.mp<18||player.qi<8){toast("灵力或灵气不足 · 去灵泉吐纳");return;}const target=enemies.filter(e=>e.alive&&dist(player,e)<225).sort((a,b)=>dist(player,a)-dist(player,b))[0];if(!target){toast("附近没有可锁定的妖兽");return;}player.mp-=18;player.qi-=8;player.skill=.75;damageEnemy(target,68,"fire");particles.push({x:target.x,y:target.y,life:.65,kind:"burst"});updateHUD();}
function damageEnemy(enemy,amount,kind){enemy.hp=Math.max(0,enemy.hp-amount);enemy.hit=.18;particles.push({x:enemy.x,y:enemy.y-10,life:.55,kind:kind==="fire"?"fire":"slash",facing:player.facing});floating.push({x:enemy.x,y:enemy.y-28,text:"-"+amount,life:.8});if(enemy.hp===0&&enemy.alive){enemy.alive=false;if(!quest.completed)quest.kills++;player.stones+=5;floating.push({x:enemy.x,y:enemy.y-42,text:"+5 灵石",life:1.2});toast(enemy.name+" 已被驱逐");updateHUD();}}
function update(dt){gameTime+=dt;if(mode!=="exploration")return;if(player.invulnerable>0)player.invulnerable-=dt;if(player.attack>0)player.attack-=dt;if(player.skill>0)player.skill-=dt;const dx=(keys.d||keys.arrowright?1:0)-(keys.a||keys.arrowleft?1:0),dy=(keys.s||keys.arrowdown?1:0)-(keys.w||keys.arrowup?1:0);movePlayer(dx,dy,dt);enemies.forEach(e=>{if(!e.alive)return;if(e.hit>0)e.hit-=dt;const d=dist(player,e);if(d<235&&d>30){const next=world.moveCircle(e.x,e.y,(player.x-e.x)/d*e.speed*dt,(player.y-e.y)/d*e.speed*dt,11);e.x=next.x;e.y=next.y;}if(d<34&&e.cooldown<=0){e.cooldown=1.35;if(player.invulnerable<=0){player.hp=Math.max(0,player.hp-7);player.invulnerable=.55;floating.push({x:player.x,y:player.y-30,text:"-7",life:.65});updateHUD();if(player.hp===0){player.hp=55;player.x=250;player.y=390;toast("气血耗尽 · 被送回谷口，恢复部分气血");updateHUD();}}}if(e.cooldown>0)e.cooldown-=dt;});collectNearby();if(toastTimer>0){toastTimer-=dt;if(toastTimer<=0)$("toast").classList.remove("show");}particles=particles.filter(p=>(p.life-=dt)>0);floating=floating.filter(f=>(f.life-=dt)>0);}
function updateHUD(){$("hpText").textContent=Math.ceil(player.hp)+" / "+player.maxHp;$("hpFill").style.width=(player.hp/player.maxHp*100)+"%";$("mpText").textContent=Math.ceil(player.mp)+" / "+player.maxMp;$("mpFill").style.width=(player.mp/player.maxMp*100)+"%";$("qiText").textContent=Math.floor(player.qi)+" / 100";$("qiFill").style.width=player.qi+"%";$("stoneText").textContent=player.stones;$("inventoryStone").textContent=player.stones;$("inventoryHerb").textContent=player.herbCount;$("inventoryPill").textContent=player.pills;$("herbCount").textContent=player.herbCount+" / 3";$("killCount").textContent=quest.kills+" / 1";$("questState").textContent=quest.completed?"已完成":quest.accepted?"进行中":"未接取";$("questTitle").textContent=quest.completed?"谷中初试 · 已完成":"谷中初试";$("questDescription").textContent=quest.completed?"你已平息谷中异动，获得守谷人的认可。":quest.accepted?"采集灵息草，并驱逐一只受邪气侵染的妖兽。":"与玄清道人交谈，了解青岚谷的异动。";$("questHint").textContent=quest.completed?"历练已完成。灵泉仍可帮助你继续修行。":!quest.accepted?"靠近守谷人，按 E 交谈。":player.herbCount>=3&&quest.kills>=1?"返回玄清道人处交付历练。":"探索山谷，靠近灵息草即可采集。";const p=quest.completed?1:quest.accepted?Math.min(player.herbCount,3)/3*.65+Math.min(quest.kills,1)*.35:0;$("questFill").style.width=(p*100)+"%";}
function polygon(points,fill,stroke=null,width=1){ctx.beginPath();ctx.moveTo(points[0][0],points[0][1]);for(let i=1;i<points.length;i++)ctx.lineTo(points[i][0],points[i][1]);ctx.closePath();ctx.fillStyle=fill;ctx.fill();if(stroke){ctx.strokeStyle=stroke;ctx.lineWidth=width;ctx.stroke();}}
function drawGround(){const startCol=Math.max(0,Math.floor(camera.x/TILE)),endCol=Math.min(map[0]?.length||0,Math.ceil((camera.x+W)/TILE)),startRow=Math.max(0,Math.floor(camera.y/TILE)),endRow=Math.min(map.length,Math.ceil((camera.y+H)/TILE));for(let y=startRow;y<endRow;y++)for(let x=startCol;x<endCol;x++){const t=map[y][x],px=x*TILE,py=y*TILE;if(t==="G"){ctx.fillStyle=(x*13+y*7)%5===0?"#496b4d":"#3f6248";ctx.fillRect(px,py,TILE,TILE);ctx.fillStyle="#75916a22";ctx.fillRect(px+(x*17+y*11)%35,py+(x*7+y*19)%34,3,2);}else if(t==="P"){ctx.fillStyle="#887c61";ctx.fillRect(px,py,TILE,TILE);ctx.fillStyle="#b5a27b22";ctx.fillRect(px+5,py+8,15,2);ctx.fillRect(px+27,py+31,12,2);}else if(t==="W"){ctx.fillStyle="#315e64";ctx.fillRect(px,py,TILE,TILE);ctx.strokeStyle="#8ab6aa33";ctx.beginPath();ctx.moveTo(px+5,py+16+(x%3)*5);ctx.quadraticCurveTo(px+23,py+8,px+42,py+17+(y%2)*5);ctx.stroke();}else{ctx.fillStyle="#1d3434";ctx.fillRect(px,py,TILE,TILE);}}ctx.strokeStyle="#d5c58a20";ctx.lineWidth=2;ctx.beginPath();ctx.moveTo(365,600);ctx.bezierCurveTo(385,490,420,440,470,385);ctx.bezierCurveTo(520,325,520,290,500,240);ctx.stroke();ctx.beginPath();ctx.moveTo(470,385);ctx.bezierCurveTo(560,370,600,350,665,335);ctx.stroke();}
function drawRock(o){const r=o.r,x=o.x,y=o.y;if(rockObject.complete&&rockObject.naturalWidth){const size=r*2.45;ctx.drawImage(rockObject,x-size/2,y-size*.78,size,size*.78);return;}ctx.fillStyle="#14241e99";ctx.beginPath();ctx.ellipse(x,y+8,r*.95,r*.42,-.12,0,Math.PI*2);ctx.fill();ctx.fillStyle="#58675a";ctx.strokeStyle="#9aa187";ctx.lineWidth=1.4;ctx.beginPath();ctx.moveTo(x-r*.92,y+r*.05);ctx.lineTo(x-r*.58,y-r*.62);ctx.lineTo(x-r*.08,y-r*.96);ctx.lineTo(x+r*.56,y-r*.68);ctx.lineTo(x+r*.96,y-r*.08);ctx.lineTo(x+r*.73,y+r*.62);ctx.lineTo(x+r*.12,y+r*.83);ctx.lineTo(x-r*.62,y+r*.58);ctx.closePath();ctx.fill();ctx.stroke();ctx.fillStyle="#c1c2a04d";ctx.beginPath();ctx.ellipse(x-r*.22,y-r*.38,r*.32,r*.13,-.45,0,Math.PI*2);ctx.fill();}
function drawTree(x,y,s=1){if(treeObject.complete&&treeObject.naturalWidth){ctx.drawImage(treeObject,x-73*s,y-159*s,146*s,176*s);return;}ctx.fillStyle="#13272288";ctx.beginPath();ctx.ellipse(x,y+15*s,22*s,9*s,0,0,Math.PI*2);ctx.fill();ctx.fillStyle="#5a4933";ctx.fillRect(x-4*s,y-5*s,8*s,22*s);ctx.fillStyle="#294b3d";ctx.beginPath();ctx.arc(x,y-12*s,22*s,0,Math.PI*2);ctx.fill();ctx.fillStyle="#3d6b4e";ctx.beginPath();ctx.arc(x-8*s,y-19*s,15*s,0,Math.PI*2);ctx.fill();ctx.fillStyle="#6f9160";ctx.beginPath();ctx.arc(x+5*s,y-23*s,10*s,0,Math.PI*2);ctx.fill();ctx.fillStyle="#b5c18a33";ctx.beginPath();ctx.arc(x-8*s,y-26*s,5*s,0,Math.PI*2);ctx.fill();}
function drawShrine(){const x=world.locations.shrine.x,y=world.locations.shrine.y;if(shrineObject.complete&&shrineObject.naturalWidth){ctx.drawImage(shrineObject,x-100,y-118,200,160);return;}ctx.fillStyle="#17282599";ctx.beginPath();ctx.ellipse(x,y+40,70,19,0,0,Math.PI*2);ctx.fill();ctx.fillStyle="#8b8a70";ctx.fillRect(x-48,y-3,96,42);ctx.fillStyle="#b2a989";ctx.fillRect(x-44,y-7,88,8);polygon([[x-61,y-8],[x,y-45],[x+61,y-8],[x+50,y-3],[x,y-30],[x-50,y-3]],"#3b5146","#a7a17d",2);polygon([[x-43,y-10],[x,y-38],[x+43,y-10],[x,y-19]],"#7d8b6c");ctx.fillStyle="#ddc78c";ctx.fillRect(x-3,y+4,6,26);ctx.fillStyle="#273c38";ctx.fillRect(x-15,y+5,30,30);ctx.fillStyle="#cdbb8d";ctx.fillRect(x-1,y+9,2,19);}
function drawSpring(){if(springObject.complete&&springObject.naturalWidth)ctx.drawImage(springObject,spring.x-80,spring.y-56,160,112);else{ctx.fillStyle="#132b2e99";ctx.beginPath();ctx.ellipse(spring.x,spring.y+17,55,29,0,0,Math.PI*2);ctx.fill();ctx.fillStyle="#447e7a";ctx.beginPath();ctx.ellipse(spring.x,spring.y,48,23,0,0,Math.PI*2);ctx.fill();ctx.strokeStyle="#a6d1b077";ctx.lineWidth=2;ctx.beginPath();ctx.ellipse(spring.x,spring.y,34,13,0,0,Math.PI*2);ctx.stroke();ctx.strokeStyle="#d1e4bf88";ctx.beginPath();ctx.moveTo(spring.x-18,spring.y-3);ctx.quadraticCurveTo(spring.x,spring.y-12,spring.x+20,spring.y-2);ctx.stroke();}ctx.fillStyle="#d6c38b";ctx.font="12px serif";ctx.textAlign="center";ctx.fillText("灵泉",spring.x,spring.y+42);}
function drawHerb(h){if(h.taken)return;if(herbObject.complete&&herbObject.naturalWidth)ctx.drawImage(herbObject,h.x-36,h.y-78,72,88);else{ctx.fillStyle="#14251d77";ctx.beginPath();ctx.ellipse(h.x,h.y+8,13,5,0,0,Math.PI*2);ctx.fill();ctx.strokeStyle="#9dc58a";ctx.lineWidth=2;ctx.beginPath();ctx.moveTo(h.x,h.y+6);ctx.lineTo(h.x,h.y-12);ctx.stroke();ctx.fillStyle="#8ab77c";ctx.beginPath();ctx.ellipse(h.x-7,h.y-4,8,4,-.6,0,Math.PI*2);ctx.ellipse(h.x+7,h.y-8,8,4,.6,0,Math.PI*2);ctx.fill();ctx.fillStyle="#d9d89a";ctx.beginPath();ctx.arc(h.x,h.y-13,3,0,Math.PI*2);ctx.fill();}ctx.fillStyle="#d6d09a";ctx.font="9px serif";ctx.textAlign="center";ctx.fillText("灵息草",h.x,h.y+21);}
function drawChest(){const x=chest.x,y=chest.y;const sprite=chest.opened?chestOpenObject:chestObject;if(sprite.complete&&sprite.naturalWidth)ctx.drawImage(sprite,x-48,y-72,96,80);else{ctx.fillStyle="#17231e99";ctx.beginPath();ctx.ellipse(x,y+13,22,8,0,0,Math.PI*2);ctx.fill();ctx.fillStyle=chest.opened?"#574936":"#805b36";ctx.fillRect(x-17,y-7,34,19);ctx.fillStyle="#c2a46b";ctx.fillRect(x-18,y-9,36,6);ctx.fillRect(x-3,y-6,6,18);ctx.fillStyle="#e6d08d";ctx.fillRect(x-2,y-1,4,5);}if(!chest.opened){ctx.fillStyle="#d9c28b";ctx.font="9px serif";ctx.textAlign="center";ctx.fillText("旧木匣",x,y+26);}}
const treeObject=new Image();treeObject.src="./assets/objects/ancient-pine.svg";
const rockObject=new Image();rockObject.src="./assets/objects/moss-rock.svg";
const shrineObject=new Image();shrineObject.src="./assets/objects/mountain-shrine.svg";
const springObject=new Image();springObject.src="./assets/objects/spirit-spring.svg";
const chestObject=new Image();chestObject.src="./assets/objects/old-wood-chest.svg";
const chestOpenObject=new Image();chestOpenObject.src="./assets/objects/old-wood-chest-open.svg";
const herbObject=new Image();herbObject.src="./assets/objects/spirit-herb.svg";
const playerSprite=new Image();playerSprite.src="./assets/sprites/player-8way-2frame.png";
const npcSprite=new Image();npcSprite.src="./assets/sprites/npc-xuanqing-8way.svg";
const foxSprite=new Image();foxSprite.src="./assets/sprites/monster-mist-fox-8way.svg";
const wolfSprite=new Image();wolfSprite.src="./assets/sprites/monster-stone-wolf-8way.svg";
const slashVfx=new Image();slashVfx.src="./assets/vfx/sword-crescent.svg";
const fireVfx=new Image();fireVfx.src="./assets/vfx/fire-talisman-burst.svg";
const npcSpriteShadow={offset:{x:0,y:10},scale:{x:0.68,y:0.25},opacity:0.25,blur:2};
function facingFromDelta(dx,dy){if(Math.abs(dx)<0.001&&Math.abs(dy)<0.001)return "down";const sector=Math.round(Math.atan2(dy,dx)/(Math.PI/4));return ["right","down-right","down","down-left","left","up-left","up","up-right"][((sector%8)+8)%8];}
const spriteDirections={"down":0,"down-right":1,"right":2,"up-right":3,"up":4,"up-left":5,"left":6,"down-left":7};
const playerSpriteShadow={offset:{x:0,y:11},scale:{x:0.62,y:0.24},opacity:0.28,blur:2};
function drawPerson(x,y,type,frame=0,facing="down"){
 const isPlayer=type==="player";
 if(type==="npc"&&npcSprite.complete&&npcSprite.naturalWidth){
  const direction=spriteDirections[facing]??0,frameIndex=direction*2,sx=(frameIndex%4)*64,sy=Math.floor(frameIndex/4)*64;
  ctx.save();ctx.globalAlpha=npcSpriteShadow.opacity;ctx.filter="blur("+npcSpriteShadow.blur+"px)";ctx.fillStyle="#17241e";ctx.beginPath();ctx.ellipse(x+npcSpriteShadow.offset.x,y+npcSpriteShadow.offset.y,15*npcSpriteShadow.scale.x,7*npcSpriteShadow.scale.y,0,0,Math.PI*2);ctx.fill();ctx.restore();
  ctx.drawImage(npcSprite,sx,sy,64,64,x-24,y-49,48,60);ctx.fillStyle="#f0e4c5";ctx.font="10px serif";ctx.textAlign="center";ctx.fillText("玄清道人",x,y-53);return;
 }
 if(isPlayer&&playerSprite.complete&&playerSprite.naturalWidth){
  const direction=spriteDirections[facing]??0,frameIndex=direction*2+Math.floor(frame*8)%2,sx=(frameIndex%4)*64,sy=Math.floor(frameIndex/4)*64;
  ctx.save();
  ctx.globalAlpha=playerSpriteShadow.opacity;
  ctx.filter="blur("+playerSpriteShadow.blur+"px)";
  ctx.fillStyle="#17241e";
  ctx.beginPath();
  ctx.ellipse(x+playerSpriteShadow.offset.x,y+playerSpriteShadow.offset.y,15*playerSpriteShadow.scale.x,7*playerSpriteShadow.scale.y,0,0,Math.PI*2);
  ctx.fill();
  ctx.restore();
  ctx.drawImage(playerSprite,sx,sy,64,64,x-24,y-49,48,60);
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
 const x=e.x,y=e.y,flash=e.hit>0,isFox=e.kind==="fox",sprite=isFox?foxSprite:wolfSprite;
 if(sprite.complete&&sprite.naturalWidth){
  const facing=facingFromDelta(player.x-e.x,player.y-e.y),direction=spriteDirections[facing]??0;
  const moving=dist(player,e)>34,frameIndex=direction*2+(moving?Math.floor(gameTime*7)%2:0);
  const sx=(frameIndex%4)*64,sy=Math.floor(frameIndex/4)*64;
  ctx.save();ctx.globalAlpha=isFox ? 0.25 : 0.3;ctx.filter="blur(2px)";ctx.fillStyle="#17241e";ctx.beginPath();ctx.ellipse(x,y+11,16,5,0,0,Math.PI*2);ctx.fill();ctx.restore();
  ctx.drawImage(sprite,sx,sy,64,64,x-26,y-42,52,52);
  if(flash){ctx.save();ctx.globalAlpha=.3;ctx.fillStyle="#fff2d6";ctx.beginPath();ctx.ellipse(x,y,18,13,0,0,Math.PI*2);ctx.fill();ctx.restore();}
 }else{
  ctx.fillStyle="#10221f99";ctx.beginPath();ctx.ellipse(x,y+12,23,8,0,0,Math.PI*2);ctx.fill();
  if(isFox){
   ctx.fillStyle=flash?"#fff2d6":"#b56e4f";ctx.beginPath();ctx.ellipse(x,y,18,12,-.1,0,Math.PI*2);ctx.fill();
   ctx.beginPath();ctx.ellipse(x-18,y-10,9,5,-.8,0,Math.PI*2);ctx.ellipse(x+18,y-10,9,5,.8,0,Math.PI*2);ctx.fill();
   ctx.fillStyle="#d8a978";ctx.beginPath();ctx.ellipse(x+2,y-8,12,9,0,0,Math.PI*2);ctx.fill();
   ctx.strokeStyle="#d89b6b";ctx.lineWidth=5;ctx.beginPath();ctx.moveTo(x-12,y+3);ctx.quadraticCurveTo(x-34,y-8,x-27,y-24);ctx.stroke();
  }else{
   ctx.fillStyle=flash?"#fff2d6":"#687d68";ctx.beginPath();ctx.ellipse(x,y,21,13,0,0,Math.PI*2);ctx.fill();
   ctx.beginPath();ctx.arc(x+14,y-8,10,0,Math.PI*2);ctx.fill();
   ctx.fillStyle="#3d4d40";ctx.beginPath();ctx.moveTo(x+7,y-15);ctx.lineTo(x+10,y-29);ctx.lineTo(x+17,y-15);ctx.fill();
   ctx.fillStyle="#e6b37e";ctx.beginPath();ctx.arc(x+18,y-9,2.5,0,Math.PI*2);ctx.fill();
  }
 }
 ctx.fillStyle="#192b29";ctx.fillRect(x-19,y-29,38,4);ctx.fillStyle="#d57965";ctx.fillRect(x-19,y-29,38*(e.hp/e.maxHp),4);ctx.fillStyle="#d6d0bd";ctx.font="9px serif";ctx.textAlign="center";ctx.fillText(e.name,x,y-34);
}
function drawEffects(){particles.forEach(p=>{const a=Math.max(.05,p.life);ctx.globalAlpha=Math.min(1,a*4);if((p.kind==="slash"&&slashVfx.complete&&slashVfx.naturalWidth)||( (p.kind==="fire"||p.kind==="burst")&&fireVfx.complete&&fireVfx.naturalWidth)){const sprite=p.kind==="slash"?slashVfx:fireVfx;const angles={"right":0,"down-right":Math.PI/4,"down":Math.PI/2,"down-left":Math.PI*3/4,"left":Math.PI,"up-left":-Math.PI*3/4,"up":-Math.PI/2,"up-right":-Math.PI/4};const size=58+(1-Math.min(1,a)) * 34;ctx.save();ctx.translate(p.x,p.y);ctx.rotate(angles[p.facing||player.facing]||0);ctx.drawImage(sprite,-size/2,-size/2,size,size);ctx.restore();}else if(p.kind==="aura"){ctx.strokeStyle="#b5d8c0";ctx.lineWidth=2;ctx.beginPath();ctx.arc(p.x,p.y,30+(1-a)*35,0,Math.PI*2);ctx.stroke();}else if(p.kind==="fire"||p.kind==="burst"){ctx.fillStyle=p.kind==="fire"?"#f5a45e":"#e5d39a";ctx.beginPath();ctx.arc(p.x,p.y,10+(1-a)*25,0,Math.PI*2);ctx.fill();}else{ctx.strokeStyle="#f1dfb2";ctx.lineWidth=3;ctx.beginPath();ctx.arc(p.x,p.y,12+(1-a)*12,-1,1.1);ctx.stroke();}ctx.globalAlpha=1;});floating.forEach(f=>{ctx.globalAlpha=Math.min(1,f.life*1.5);ctx.fillStyle="#f0dfb5";ctx.font="bold 12px serif";ctx.textAlign="center";ctx.fillText(f.text,f.x,f.y-(1-f.life)*20);ctx.globalAlpha=1;});}
function updateCamera(){camera.x=Math.max(0,Math.min(WORLD_WIDTH-W,player.x-W/2));camera.y=Math.max(0,Math.min(WORLD_HEIGHT-H,player.y-H/2));}
function render(){
 ctx.clearRect(0,0,W,H);updateCamera();ctx.save();ctx.beginPath();ctx.rect(0,0,W,H);ctx.clip();ctx.translate(-camera.x,-camera.y);drawGround();
 // Painter-order all world props and actors by their ground-contact Y.
 // Visual height must not decide depth: tree canopies remain above the
 // character only while the trunk's foot is behind the character.
 const depth=[];
 obstacles.forEach(o=>depth.push({y:o.y+o.r*.83,draw:()=>drawRock(o)}));
 trees.forEach(t=>depth.push({y:t[1]+15*t[2],draw:()=>drawTree(t[0],t[1],t[2])}));
 depth.push({y:world.locations.shrine.y+42,draw:drawShrine});
 depth.push({y:spring.y+17,draw:drawSpring});
 depth.push({y:chest.y+13,draw:drawChest});
 herbs.forEach(h=>depth.push({y:h.y+8,draw:()=>drawHerb(h)}));
 depth.push({y:npc.y+10,draw:()=>drawPerson(npc.x,npc.y,"npc",gameTime,facingFromDelta(player.x-npc.x,player.y-npc.y))});
 enemies.forEach(e=>depth.push({y:e.y+11,draw:()=>drawBeast(e)}));
 if(!(player.invulnerable>0&&Math.floor(gameTime*18)%2===0))depth.push({y:player.y+11,draw:()=>drawPerson(player.x,player.y,"player",player.walk,player.facing)});
 depth.sort((a,b)=>a.y-b.y);
 depth.forEach(item=>item.draw());
 drawEffects();
 const near=dist(player,npc)<npc.interactionRadius||dist(player,chest)<chest.interactionRadius||dist(player,spring)<spring.interactionRadius;
 if(mode==="exploration"&&near){ctx.fillStyle="#10221ee8";ctx.fillRect(player.x-27,player.y+25,54,19);ctx.strokeStyle="#cbb77e";ctx.strokeRect(player.x-27,player.y+25,54,19);ctx.fillStyle="#ead7a5";ctx.font="10px serif";ctx.textAlign="center";ctx.fillText("E 交互",player.x,player.y+38);}
 ctx.restore();
}
function frame(now){const dt=Math.min(.04,(now-last)/1000||0);last=now;update(dt);render();requestAnimationFrame(frame);}
window.addEventListener("keydown",e=>{const k=e.key.toLowerCase();if(["arrowup","arrowdown","arrowleft","arrowright"," "].includes(k))e.preventDefault();if(k==="escape"){if(mode==="exploration"){setMode("paused");Object.keys(keys).forEach(key=>keys[key]=false);}else if(mode==="paused")setMode("exploration");else if(mode==="dialogue")closeDialog();return;}if(k==="enter"&&mode==="dialogue"){closeDialog();return;}if(mode!=="exploration")return;if(k==="e"){interact();return;}if(k==="j"){attack();return;}if(k==="k"){castSkill();return;}if(k==="r"){meditate();return;}keys[k]=true;});
window.addEventListener("keyup",e=>{keys[e.key.toLowerCase()]=false;});window.addEventListener("blur",()=>Object.keys(keys).forEach(k=>keys[k]=false));
updateHUD();requestAnimationFrame(frame);
if(new URLSearchParams(location.search).has("test"))window.__GAME_TEST__={snapshot:()=>({started,mode,gameTime,player:{...player},quest:{...quest},herbs:herbs.map(h=>({...h})),enemies:enemies.map(e=>({id:e.id,x:e.x,y:e.y,alive:e.alive,hp:e.hp})),camera:{...camera},playerSpriteReady:playerSprite.complete&&playerSprite.naturalWidth>0,slashVfxReady:slashVfx.complete&&slashVfx.naturalWidth>0,fireVfxReady:fireVfx.complete&&fireVfx.naturalWidth>0,treeObjectReady:treeObject.complete&&treeObject.naturalWidth>0,rockObjectReady:rockObject.complete&&rockObject.naturalWidth>0,shrineObjectReady:shrineObject.complete&&shrineObject.naturalWidth>0,springObjectReady:springObject.complete&&springObject.naturalWidth>0,chestObjectReady:chestObject.complete&&chestObject.naturalWidth>0,chestOpenObjectReady:chestOpenObject.complete&&chestOpenObject.naturalWidth>0,herbObjectReady:herbObject.complete&&herbObject.naturalWidth>0,npcSpriteReady:npcSprite.complete&&npcSprite.naturalWidth>0,foxSpriteReady:foxSprite.complete&&foxSprite.naturalWidth>0,wolfSpriteReady:wolfSprite.complete&&wolfSprite.naturalWidth>0,input:{right:!!(keys.d||keys.arrowright),down:!!(keys.s||keys.arrowdown),left:!!(keys.a||keys.arrowleft),up:!!(keys.w||keys.arrowup)},dialogOpen:!$("dialogue").classList.contains("hidden")})};
})();
