import {movementFacing,movementFrame} from "./movement-animation.mjs";

// An isolated, small connected area. Coordinates are local to this region;
// the valley state remains in memory while the player visits it.
const art = typeof Image === "undefined" ? null : Object.fromEntries([
  ["pine","./assets/objects/ancient-pine.png"], ["cedar","./assets/objects/blue-cedar.png"],
  ["ginkgo","./assets/objects/golden-ginkgo.png"], ["rock","./assets/objects/moss-rock.png"],
  ["ground","./assets/ground/stream-clearing.png"], ["stele","./assets/objects/stream-stele.png"]
].map(([name,src])=>{const image=new Image();image.src=src;return [name,image];}));
export function createStreamRegion() {
  return {x:125,y:385,visitedStele:false,facing:"down",walk:0,moving:false};
}
export function moveStreamPlayer(state,dx,dy,dt) {
  const length=Math.hypot(dx,dy);
  if(!length||!Number.isFinite(length)||!Number.isFinite(dt)||dt<0)return {...state,moving:false};
  const x=Math.max(35,Math.min(865,state.x+dx/length*150*dt));
  const y=Math.max(80,Math.min(480,state.y+dy/length*150*dt));
  // The stream has a single crossing at its shallow stone ford.
  if(x>380&&x<485&&!(y>285&&y<355))return {...state,moving:false,facing:movementFacing(dx,dy,state.facing)};
  const moving=Math.hypot(x-state.x,y-state.y)>.001;
  return {...state,x,y,moving,facing:movementFacing(dx,dy,state.facing),walk:(state.walk||0)+(moving?dt:0)};
}
export function drawStreamRegion(ctx,state,sprite) {
  const w=900,h=520;ctx.clearRect(0,0,w,h);
  const ground=art?.ground;
  if(ground?.complete&&ground.naturalWidth)ctx.drawImage(ground,0,0,w,h);
  else {const bg=ctx.createLinearGradient(0,0,0,h);bg.addColorStop(0,'#657d61');bg.addColorStop(.45,'#a5b589');bg.addColorStop(1,'#718460');ctx.fillStyle=bg;ctx.fillRect(0,0,w,h);}
  const water=ctx.createLinearGradient(365,0,505,0);water.addColorStop(0,'#526f69');water.addColorStop(.35,'#7ca59b');water.addColorStop(.7,'#8bb1a4');water.addColorStop(1,'#536f69');ctx.fillStyle=water;ctx.beginPath();ctx.moveTo(395,0);ctx.bezierCurveTo(340,130,480,240,415,520);ctx.lineTo(510,520);ctx.bezierCurveTo(560,250,425,140,480,0);ctx.closePath();ctx.fill();ctx.save();ctx.strokeStyle='#465f5266';ctx.lineWidth=8;ctx.stroke();ctx.restore();
  ctx.strokeStyle='#d5ebe066';ctx.lineWidth=1.2;
  for(let i=0;i<34;i++){const y=12+i*16,x=410+Math.sin(i*2.1)*21;ctx.beginPath();ctx.moveTo(x-6,y);ctx.quadraticCurveTo(x,y-3,x+7,y-1);ctx.stroke();}
  ctx.strokeStyle='#b09d77a8';ctx.lineCap='round';ctx.lineWidth=26;ctx.beginPath();ctx.moveTo(30,410);ctx.quadraticCurveTo(230,340,405,320);ctx.lineTo(505,320);ctx.quadraticCurveTo(660,315,790,230);ctx.stroke();
  for(let x=392;x<500;x+=19){const rock=art?.rock;if(rock?.complete&&rock.naturalWidth)ctx.drawImage(rock,x-11,310+(x%3),25,18);else{ctx.fillStyle='#aeb7a0';ctx.beginPath();ctx.ellipse(x,320,10,6,0,0,Math.PI*2);ctx.fill();}}
  // Tree lines and rocks frame the trail while leaving the ford unobstructed.
  const props=[['pine',48,165,100,150],['cedar',200,175,95,145],['pine',310,140,82,130],['ginkgo',600,165,100,145],['cedar',860,180,100,145],['ginkgo',52,495,85,115],['cedar',295,475,95,125],['pine',600,485,100,145],['ginkgo',855,480,98,130],['rock',300,275,62,45],['rock',640,400,68,48]];
  for(const [name,x,y,width,height] of props){const img=art?.[name];if(img?.complete&&img.naturalWidth)ctx.drawImage(img,x-width/2,y-height,width,height);}
  // A readable landmark and a small in-world discovery.
  const stele=art?.stele;if(stele?.complete&&stele.naturalWidth)ctx.drawImage(stele,744,155,62,88);else{ctx.fillStyle='#5a6257';ctx.fillRect(752,170,44,70);}ctx.textAlign='center';
  ctx.fillStyle='#ead9aa';ctx.font='15px serif';ctx.fillText('听泉古碑',774,158);ctx.fillText('归谷石门',100,445);
  ctx.fillStyle='#27473c';ctx.beginPath();ctx.ellipse(state.x,state.y+7,18,5,0,0,Math.PI*2);ctx.fill();
  if(sprite.complete&&sprite.naturalWidth){const frame=movementFrame(state.facing,state.moving,state.walk);const bob=state.moving?Math.abs(Math.sin(state.walk*5*Math.PI))*1.5:0;const width=(state.facing==="left"||state.facing==="right")?60:50;ctx.drawImage(sprite,(frame%4)*192,Math.floor(frame/4)*192,192,192,state.x-width/2,state.y-55-bob,width,62);}
  ctx.fillStyle='#f7eac9';ctx.font='14px serif';ctx.fillText('行者',state.x,state.y-62);
}
