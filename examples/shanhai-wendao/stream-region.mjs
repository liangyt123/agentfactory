// An isolated, small connected area. Coordinates are local to this region;
// the valley state remains in memory while the player visits it.
const art = typeof Image === "undefined" ? null : Object.fromEntries([
  ["pine","./assets/objects/ancient-pine.png"], ["cedar","./assets/objects/blue-cedar.png"],
  ["ginkgo","./assets/objects/golden-ginkgo.png"], ["rock","./assets/objects/moss-rock.png"]
].map(([name,src])=>{const image=new Image();image.src=src;return [name,image];}));
export function createStreamRegion() {
  return {x:125,y:385,visitedStele:false};
}
export function moveStreamPlayer(state,dx,dy,dt) {
  const length=Math.hypot(dx,dy);
  if(!length||!Number.isFinite(dt)||dt<0)return state;
  const x=Math.max(35,Math.min(865,state.x+dx/length*150*dt));
  const y=Math.max(80,Math.min(480,state.y+dy/length*150*dt));
  // The stream has a single crossing at its shallow stone ford.
  if(x>380&&x<485&&!(y>285&&y<355))return state;
  return {...state,x,y};
}
export function drawStreamRegion(ctx,state,sprite) {
  const w=900,h=520;ctx.clearRect(0,0,w,h);
  const bg=ctx.createLinearGradient(0,0,0,h);bg.addColorStop(0,'#526d62');bg.addColorStop(.45,'#98a87d');bg.addColorStop(1,'#6e855e');ctx.fillStyle=bg;ctx.fillRect(0,0,w,h);
  ctx.fillStyle='#879b7a';ctx.beginPath();ctx.moveTo(0,140);ctx.lineTo(130,40);ctx.lineTo(240,135);ctx.lineTo(360,22);ctx.lineTo(500,145);ctx.lineTo(650,35);ctx.lineTo(900,150);ctx.lineTo(900,0);ctx.lineTo(0,0);ctx.fill();
  ctx.fillStyle='#638c87';ctx.beginPath();ctx.moveTo(395,0);ctx.bezierCurveTo(340,130,480,240,415,520);ctx.lineTo(510,520);ctx.bezierCurveTo(560,250,425,140,480,0);ctx.closePath();ctx.fill();
  ctx.strokeStyle='#d8e6d055';ctx.lineWidth=2;for(let y=25;y<520;y+=44){ctx.beginPath();ctx.moveTo(425,y);ctx.lineTo(465,y-5);ctx.stroke();}
  ctx.strokeStyle='#cdbb92';ctx.lineCap='round';ctx.lineWidth=28;ctx.beginPath();ctx.moveTo(30,410);ctx.quadraticCurveTo(230,340,405,320);ctx.lineTo(505,320);ctx.quadraticCurveTo(660,315,790,230);ctx.stroke();
  ctx.fillStyle='#d8d3b4';for(let x=392;x<500;x+=20){ctx.beginPath();ctx.ellipse(x,320+(x%3)*2,12,8,0,0,Math.PI*2);ctx.fill();}
  for(let i=0;i<34;i++){const x=(i*173+40)%900,y=100+(i*79)%385;if(x>370&&x<520)continue;ctx.fillStyle=i%3?'#435f4d':'#b8a96d';ctx.beginPath();ctx.ellipse(x,y,5+i%4,3,0,0,Math.PI*2);ctx.fill();}
  // Tree lines and rocks frame the trail while leaving the ford unobstructed.
  const props=[['pine',48,165,100,150],['cedar',200,175,95,145],['pine',310,140,82,130],['ginkgo',600,165,100,145],['cedar',860,180,100,145],['ginkgo',120,480,95,125],['cedar',295,475,95,125],['pine',600,485,100,145],['ginkgo',855,480,98,130],['rock',300,275,62,45],['rock',640,400,68,48]];
  for(const [name,x,y,width,height] of props){const img=art?.[name];if(img?.complete&&img.naturalWidth)ctx.drawImage(img,x-width/2,y-height,width,height);}
  // A readable landmark and a small in-world discovery.
  ctx.fillStyle='#5a6257';ctx.fillRect(752,170,44,70);ctx.fillStyle='#d2c496';ctx.fillRect(758,176,32,58);ctx.fillStyle='#3d5348';ctx.font='18px serif';ctx.textAlign='center';ctx.fillText('碑',774,210);
  ctx.fillStyle='#ead9aa';ctx.font='15px serif';ctx.fillText('听泉古碑',774,158);ctx.fillText('归谷石门',100,445);
  ctx.fillStyle='#27473c';ctx.beginPath();ctx.ellipse(state.x,state.y+7,18,5,0,0,Math.PI*2);ctx.fill();
  if(sprite.complete&&sprite.naturalWidth)ctx.drawImage(sprite,0,0,192,192,state.x-25,state.y-55,50,62);
  ctx.fillStyle='#f7eac9';ctx.font='14px serif';ctx.fillText('行者',state.x,state.y-62);
}
