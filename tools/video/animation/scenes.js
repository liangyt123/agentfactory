/* The component clock is always relative to the start of its own shot. */
const scheduleSpecs=[
 {layout:'dashboard',title:'订单看板',topic:'一件红色羽绒服',frames:179,
  items:[['order','订单','已接单',.45],['machine','排产','待排产',.568],['roll','仓储','查库存',.69]]},
 {layout:'board',title:'人工排产',topic:'计划员要核对什么？',frames:117,
  items:[['machine','车间','哪里有空？',0],['roll','布料','哪批先到？',.376],['order','订单','哪单最急？',.709]]},
 {layout:'flow',title:'智能排产',topic:'同一笔订单',frames:135,
  items:[['order','接单','实时接单',.08],['machine','产能','匹配工位',.515],['roll','物料','调拨布料',.728]]},
 {layout:'hang',title:'智能吊挂',frames:106}
]
function createSchedule(K,A,line,options={}){
 const {scale=1,specs=scheduleSpecs}=options
 const paper='#faefd8',ink='#292222',red='#ad301e',gold='#f1b755',warm='#e8ceaa'
 const font='"Noto Sans CJK SC", sans-serif'
 function make(s){
  const duration=s.frames*1000/30
  if(s.layout==='hang')return line(K,A,{scale,duration})
  if(!['dashboard','board','flow'].includes(s.layout)||s.items.length!==3)throw Error('unsupported layout')
  const layer=new K.Layer({listening:false})
  layer.getCanvas().setPixelRatio(scale);layer.getCanvas().setSize(960,540)
  const put=(p,o)=>{p.add(o);return o}
  const group=(p,x,y)=>put(p,new K.Group({x,y}))
  const rect=(p,x,y,width,height,fill,cornerRadius=0)=>put(p,new K.Rect({x,y,width,height,fill,cornerRadius}))
  const dot=(p,x,y,radius,fill)=>put(p,new K.Circle({x,y,radius,fill}))
  const rule=(p,points,stroke=ink,strokeWidth=2)=>put(p,new K.Line({points,stroke,strokeWidth,lineCap:'round',lineJoin:'round'}))
  const label=(p,text,x,y,size,fill=ink,align='left',w=210)=>{
   const o=put(p,new K.Text({text,x,y,width:w,fontFamily:font,fontStyle:'bold',fontSize:size,fill,align,wrap:'none'}))
   if(o.measureSize(text).width>w)throw Error('text overflow: '+text)
   return o
  }
  const shape=(p,points,fill)=>put(p,new K.Line({points,closed:true,stroke:ink,strokeWidth:2,lineJoin:'round',fill}))
  function icon(p,key,x,y,z){
   const v=group(p,x,y);v.scale({x:z,y:z})
   if(key==='order'){
    shape(v,[-14,-43,14,-43,41,-26,50,24,33,29,26,-1,26,43,-26,43,-26,-1,-33,29,-50,24,-41,-26],red)
    for(let j=-21;j<43;j+=15)rule(v,[-25,j,0,j+3,25,j],'#782616',2)
    rect(v,-14,-48,28,15,'#721f14',4)
    rule(v,[0,-43,0,42],paper,2);rect(v,-2,-34,5,10,gold)
    for(const i of [-1,1])rule(v,[12*i,15,20*i,25],ink,2)
   }else if(key==='machine'){
    rect(v,-46,27,96,12,ink,2)
    shape(v,[-41,-30,33,-30,41,-23,41,26,15,26,15,-5,-20,-5,-20,5,-41,5],warm)
    dot(v,26,-15,7,red);dot(v,26,-15,2,paper)
    rect(v,-19,-43,16,13,red,2)
    rule(v,[-31,5,-31,23],ink,2);rule(v,[-40,21,-28,21])
    rect(v,-43,23,53,5,red);rect(v,20,6,15,4,ink)
   }else if(key==='roll'){
    for(const [x,y,c] of [[-6,-23,red],[-28,14,'#c88850'],[12,15,red]]){
     shape(v,[x,y-15,x+27,y-24,x+35,y+5,x,y+15],c)
     dot(v,x,y,16,ink);dot(v,x,y,14,paper);dot(v,x,y,9,c);dot(v,x,y,5,ink)
    }
   }else throw Error('unsupported illustration')
   return v
  }
  put(layer,new K.Rect({width:960,height:540,fillLinearGradientStartPoint:{x:0,y:0},fillLinearGradientEndPoint:{x:0,y:540},fillLinearGradientColorStops:[0,paper,1,'#e0c49d']}))
  put(layer,new K.Shape({sceneFunc(c){c.fillStyle='#7047201f';for(let x=0;x<960;x+=24)for(let y=0;y<470;y+=24)c.fillRect(x,y,1.3,1.3)}}))
  label(layer,s.title,45,32,38)
  label(layer,s.topic,227,45,21,red,'left',375)
  label(layer,'生产流程  /  动画演示',625,47,18,ink,'right',289)
  rule(layer,[45,88,915,88])
  const timeline=A.createTimeline({autoplay:false})
  const dash=s.layout==='dashboard',manual=s.layout==='board'
  let ticket
  const intro={v:0}
  if(dash){
   ticket=group(layer,0,0)
   timeline.add(intro,{v:[0,1],duration:duration*.139,ease:'outCubic'},0)
   rect(ticket,48,126,277,290,'#d2b18b',5);rect(ticket,44,121,277,290,ink,5)
   label(ticket,'生产单',65,142,22,paper)
   rule(ticket,[64,179,300,179],'#b49c7c',1).dash([5,6])
   dot(ticket,182,268,71,paper);icon(ticket,'order',182,268,1.21)
   label(ticket,s.topic,51,360,23,paper,'center',262)
  }
  if(manual){

   for(let i=0;i<3;i++)rule(layer,[312,176+i*99,375,176+i*99,420,276,585,276],'#987960',2).dash([5,6])
   dot(layer,421,276,9,red)
   rect(layer,594,161,304,214,'#47312333',9);rect(layer,590,154,304,214,ink,9)
   label(layer,'计划员',605,186,21,gold,'center',274)
   label(layer,'逐项核对',597,231,45,paper,'center',290)
   rule(layer,[641,305,843,305],'#725748',1)
  }
  if(!dash&&!manual)rule(layer,[172,244,788,244],'#baa689',6)
  let prior=-1
  const nodes=s.items.map(([id,name,status,at],i)=>{
   if(!Number.isFinite(at)||at<0||at>=.9||at<=prior)throw Error('invalid cue')
   prior=at
   const state={v:0}
   timeline.add(state,{v:[0,1],duration:Math.min(420,duration*.1),ease:'outCubic'},at*duration)
   let reveal,graphic,connector,tick
   if(dash){
    const p=group(layer,352,124+i*98)
    state.enter=0
    timeline.add(state,{enter:[0,1],duration:duration*.10,ease:'outCubic'},duration*(.075+.102*i))
    state.row=p
    rect(p,0,0,560,84,paper,4)
    icon(p,id,61,43,.63);label(p,name,121,28,27)
    rule(p,[239,17,239,68],'#d4bd96',1)
    reveal=group(p,277,0)
    label(reveal,status,0,28,26,red);dot(reveal,242,42,7,red)
    tick=rect(p,0,80,1,4,red)
   }else if(manual){
    const p=group(layer,61,135+i*99)
    rect(p,0,0,252,82,paper,4);icon(p,id,54,41,.66)
    label(p,name,118,26,27)
    connector=rule(layer,[312,176+i*99,375,176+i*99,420,276,586,276],red,3)
    reveal=group(layer,61,135+i*99);rect(reveal,97,0,155,82,red,4)
    label(reveal,status,97,29,23,paper,'center',155)
    tick=rect(layer,641+i*70,320,61,7,gold,2)
   }else{
    const x=172+308*i
    if(i)connector=rule(layer,[x-205,244,x-205,244],red,6)
    dot(layer,x,244,89,ink);dot(layer,x,244,86,paper)
    graphic=icon(layer,id,x,244,1)
    reveal=group(layer,x,244)
    put(reveal,new K.Circle({radius:89,stroke:red,strokeWidth:5}))
    dot(reveal,62,-63,20,red);rule(reveal,[53,-63,60,-56,72,-70],paper,4)
    label(reveal,status,-128,116,29,ink,'center',256)
   }
   return {state,reveal,connector,tick,graphic}
  })
  function draw(ctx,ms){
   if(!Number.isFinite(ms))throw Error('invalid clock')
   timeline.seek(Math.min(duration,Math.max(0,ms)),true)
   if(dash){ticket.x(-25*(1-intro.v));ticket.opacity(.65+.35*intro.v)}
   nodes.forEach(({state,reveal,connector,tick,graphic},i)=>{
    const v=state.v
    reveal.opacity(v)
    if(dash){state.row.opacity(state.enter);state.row.x(352+38*(1-state.enter));tick.width(560*v);reveal.x(277+18*(1-v))}
    else if(manual){tick.opacity(v);connector.opacity(v)}
    else{
     graphic.opacity(.42+.58*v)
     if(connector){const start=172+308*i-218;connector.points([start,244,start+128*v,244])}
    }
   })
   layer.drawScene()
   ctx.drawImage(layer.getCanvas()._canvas,0,0,960,540)
   return nodes.map(n=>n.state.v)
  }
  return {draw,destroy(){timeline.cancel();layer.destroy()}}
 }
 const instances=new Map()
 return {draw(ctx,layout,u){
   if(!Number.isFinite(u))throw Error('invalid progress')
   const spec=specs.find(s=>s.layout===layout)
   if(!spec)throw Error('unknown scene')
   if(!instances.has(layout))instances.set(layout,make(spec))
   return instances.get(layout).draw(ctx,spec.frames*1000/30*Math.min(1,Math.max(0,u)))
 },destroy(){instances.forEach(o=>o.destroy());instances.clear()}}
}
if(typeof module!=='undefined')module.exports={createSchedule,scheduleSpecs}
