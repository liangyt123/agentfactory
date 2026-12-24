const fs=require('fs'),{createCanvas,loadImage}=require('@napi-rs/canvas')
let lineScene
const plan=JSON.parse(fs.readFileSync(process.env.PLAN))
const window={},document={querySelector:()=>createCanvas(960,540)},S=require(process.cwd()+'/sub.json')
let src=fs.readFileSync(__dirname+'/commerce_canvas.html','utf8').split('<script>')[1].split('</script>')[0].replace('let im=new Image;im.src=p;await im.decode();','let im=await loadImage(p);').replace("C.toDataURL('image/jpeg',.93).split(',')[1]","C.toBuffer('image/jpeg',94)").replaceAll('Impact, sans-serif','DejaVu Sans').replace("font='sans-serif'","font='Noto Sans CJK SC'")
function render(n,H){
 const shot=plan.shots.find(s=>s.start<=Math.round(n*1000/30)&&Math.round(n*1000/30)<s.end)
 const key=shot.layout,u=(n*1000/30-shot.start)/(shot.end-shot.start),t=u*(shot.end-shot.start)/1000
 if(shot.kind==='footage'){
  const a=shot.asset
  if(a.usage!=='industry_example'){g.drawImage(H,0,0,960,540);return}
  if(H.width<620){
   g.drawImage(I['paper.png'],0,0)
   const w=Math.min(H.width-40,400)
   g.drawImage(H,Math.max(0,(H.width-w)/2),0,w,540,0,0,w,540)
   const x=w+42
   txt('物流设备  /  行业案例',x,108,23,red)
   line(x,128,919,128)
   txt(key==='agv'?'AGV 智能搬运':'智能吊挂',x,234,48)
   txt(key==='agv'?'沿预设路线运输物料':'衣片沿轨道流转',x,292,26)
   rect(x,327,Math.round(410*ease(u)),4,red)
  }else{
   g.drawImage(H,0,0,960,540)
   rect(25,22,171,45,'#100c0adb');txt('行业案例',43,54,24,iv)
  }
  rect(0,391,960,46,'#151210e6')
  g.save();g.fillStyle=iv;g.font='17px "Noto Sans CJK SC"';g.textAlign='center'
  g.fillText(a.author+'  ·  '+(a.provider||'Wikimedia Commons')+'  ·  '+a.license+'  ·  剪辑及裁切',480,420,916)
  g.restore();return
 }
 if(shot.kind==='host'){
  let x=480,w=468+Math.min(24,t*(shot.example.motion>2?7:4))
  photo(key==='origin'?0:1,0,0,960,540,1.12,.02)
  rect(0,0,960,540,'#140f0ce0')
  g.drawImage(H,x-w/2,-w*.286,w,w*960/544)
  for(let side of [-1,1]){
   let a=x+side*w/2,b=a-side*53,shade=g.createLinearGradient(a,0,b,0)
   shade.addColorStop(0,'#170f0d');shade.addColorStop(1,'#170f0d00');rect(Math.min(a,b),0,53,540,shade)
  }
  const pair={origin:['1976',t>.97?'11 个裁缝':'',t>1.7?'8 台缝纫机':''],era:['50 年后','江南裁缝铺'],rank:['连续 31 年','国内销量第一'],honors:['中国企业','500 强',t>1.26?'世界品牌 500 强':''],turn:t>.94?['AI','重回牌桌']:null,manual:['过去','人工排产'],wait:['人等料','工位空转'],payoff:t>1?['生产周期','制造成本']:null}[key]
  if(pair){
   g.globalAlpha=ease(t*4)
   txt(pair[0],125,230,Math.min(52,209/pair[0].length),'#ffda98','center')
   txt(pair[1],125,286,28,iv,'center')
   if(pair[2])txt(pair[2],834,268,Math.min(30,208/pair[2].length),iv,'center')
   if(key==='turn'&&u>.66){g.globalAlpha=ease((u-.66)*4);txt('怎么排产？',830,265,30,iv,'center')}
   if(key==='payoff'){txt('缩短',832,230,36,iv,'center');txt('降低',832,286,32,iv,'center')}
  }
 }else if(key==='jacket'){g.drawImage(I['paper.png'],0,0);card(225,247,308,343,0,-.1,t+.2);card(650,245,371,361,1,.08,t);txt('→',437,264,63,red)}
 else if(key==='swap'){photo(4,0,0,960,540,1.07+.055*u);rect(0,0,960,540,'#170c0ac0');txt('AI 如何给订单排产？',480,130,33,iv,'center');for(let i=0;i<2;i++){g.globalAlpha=ease((t+.1-i*1.76)*4);box(113+i*449,211,285,112,i?red:iv);txt(i?'料等人':'人等料',255+i*449,291,68,i?iv:ink,'center')}txt('→',480,286,63,iv,'center')}
 else if(key==='dashboard'||key==='board'){board(t,key==='board'?1:0)}
 else if(key==='empty'){photo(2,0,0,960,540,1.07+.055*u);rect(0,0,960,540,'#140c0aa0');txt('工位已空，布料未到',480,277,52,iv,'center')}
 else if(key==='flow'){paper('PRODUCTION LINE','智能排产  /  流程演示');for(let i=0;i<3;i++){let x=169+310*i;g.globalAlpha=ease((t-[0,2.2,3][i]+.12)*3);if(i)txt('→',x-155,290,42,red,'center');dot(x,268,111,i===2?red:ink);txt(['实时接单','匹配产能','调拨物料'][i],x,282,36,iv,'center')}}
 else if(key==='hang'){
  if(!lineScene)lineScene=require('./animation/node.cjs')()
  lineScene.draw(g,Math.max(0,Math.min(1,u))*106000/30)
 }
 else if(key==='agv'){track(3,u);txt('流程演示',862,63,21,iv,'center')}
 else throw Error('unknown layout '+key)
}
src=render.toString()+'\n'+src
eval(src+';window.draw=draw')
window.input=n=>{
 const shot=plan.shots.find(s=>s.start<=Math.round(n*1000/30)&&Math.round(n*1000/30)<s.end)
 if(shot.kind==='footage')return process.env.CLIPS+'/'+plan.shots.indexOf(shot)+'/'+(n-Math.round(shot.start*.03))+'.jpg'
 return 'host/'+n+'.jpg'
}
;(async()=>{
 if(plan.issues.length)throw Error("unapproved plan")
 await window.ready
 if(process.env.PROOF){
  for(let shot of plan.shots){
   let n=Math.round((shot.start+shot.end)*.015)
   fs.writeFileSync(process.env.PROOF+'/'+plan.shots.indexOf(shot)+'.jpg',await window.draw(n))
  }
 }else for(let n=0;n<1871;n++){
  if(!process.stdout.write(await window.draw(n)))await new Promise(r=>process.stdout.once('drain',r))
 }
 if(lineScene)lineScene.destroy()
})()
