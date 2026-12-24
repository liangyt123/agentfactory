/* Shared browser and Node scene. Elapsed time is supplied by the video clock. */
function createLine(K, anime, {duration=106000/30, scale=1}={}) {
  if (!(duration>0 && Number.isFinite(duration) && scale>0 && scale<=3)) throw Error('invalid stage')
  const ink='#262121', paper='#fff2d7', red='#b03220', gold='#ffbf53'
  const layers=[]
  function layer(){
    const l=new K.Layer({listening:false})
    l.getCanvas().setPixelRatio(scale)
    l.getCanvas().setSize(960,540)
    layers.push(l)
    return l
  }
  function add(parent,shape){parent.add(shape);return shape}
  const box=(p,x,y,width,height,fill,cornerRadius=0)=>add(p,new K.Rect({x,y,width,height,fill,cornerRadius}))
  const dot=(p,x,y,radius,fill)=>add(p,new K.Circle({x,y,radius,fill}))
  const path=(p,points,stroke,strokeWidth)=>add(p,new K.Line({points,stroke,strokeWidth,lineJoin:'round'}))
  function label(p,text,x,y,fontSize,fill,width,align='center'){
    return add(p,new K.Text({text,x,y,width,fontSize,fill,align,fontStyle:'bold',fontFamily:'"Noto Sans CJK SC", sans-serif'}))
  }
  const base=layer(), moving=layer(), labels=layer()
  add(base,new K.Rect({width:960,height:540,fillLinearGradientStartPoint:{x:0,y:0},
    fillLinearGradientEndPoint:{x:0,y:540},fillLinearGradientColorStops:[0,'#faf0db',1,'#dec29c']}))
  add(base,new K.Shape({sceneFunc(c){
    c.fillStyle='#70472020'
    for(let x=0;x<960;x+=24) for(let y=0;y<470;y+=24)c.fillRect(x,y,1.4,1.4)
  }}))
  label(base,'智能吊挂',45,32,38,ink,175,'left')
  label(base,'衣片流转',226,45,21,red,150,'left')
  label(base,'生产流程  /  动画演示',626,47,18,ink,288,'right')
  path(base,[45,88,915,88],ink,1.6)
  box(base,0,166,960,23,'#6a493340')
  box(base,0,161,960,22,ink)
  box(base,0,164,960,3,'#817969')
  for(let i=0;i<35;i++)dot(base,i*30+9,171,1.5,'#fff1cb')
  const progress=box(moving,0,174,158,4,red)
  const stations=['上料','输送','到站'].map((name,i)=>{
    const x=158+i*320
    path(base,[x,145,x,161],ink,3)
    box(base,x-81,407,162,8,ink,3)
    box(base,x-64,415,128,13,'#79684c',1)
    return {tab:box(labels,x-62,107,124,36,ink,4),
      title:label(labels,name,x-62,116,19,paper,124),
      light:box(labels,x-81,407,162,5,red,2)}
  })
  const train=add(moving,new K.Group({y:171}))
  const panels=[]
  function fabric(p,active){
    const clip=c=>{
      c.beginPath();c.moveTo(-55,34);c.lineTo(55,34);c.quadraticCurveTo(49,69,72,81)
      c.lineTo(72,186);c.quadraticCurveTo(0,193,-72,186);c.lineTo(-72,81)
      c.quadraticCurveTo(-49,69,-55,34);c.closePath()
    }
    for(const back of [true,false]){
      const panel=add(p,new K.Group({x:back?10:0,y:back?5:0,clipFunc:clip}))
      box(panel,-80,30,160,168,active?(back?'#78251a':'#c33c27'):(back?'#8d7a60':'#c2aa88'))
      for(let j=0;j<5;j++){
        add(panel,new K.Rect({x:-80,y:34+j*31,width:160,height:31,fillLinearGradientStartPoint:{x:0,y:0},
          fillLinearGradientEndPoint:{x:0,y:31},fillLinearGradientColorStops:[0,'#280d0944',.28,'#ffffff30',.78,'#ece0cd00',1,'#280d0940']}))
      }
      path(panel,[-65,84,-65,180,65,180,65,84],'#fff0ca88',1.4).dash([3,4])
    }
    if(active){
      box(p,-25,78,50,23,paper,2);label(p,'A 01',-25,82,15,ink,50)
    }
  }
  for(let i=-4;i<=4;i++){
    const car=add(train,new K.Group({x:i*218}))
    for(const x of [-16,16]){
      dot(car,x,0,10,ink);dot(car,x,0,6,i? '#a19073':gold);dot(car,x,0,2,ink)
    }
    box(car,-32,6,64,19,i?'#8c7f6b':red,4)
    box(car,-21,11,42,5,i?'#caba9f':'#ffae61',2)
    const p=add(car,new K.Group({y:23}))
    path(p,[0,0,0,23,-63,23,63,23],ink,4)
    fabric(p,!i)
    for(const x of [-46,46]){box(p,x-6,19,12,24,ink,2);dot(p,x,28,2.6,gold)}
    panels.push({i,car,p})
  }
  const state={x:158,tilt:0}
  const time=anime.createTimeline({autoplay:false})
  time.add(state,{x:[158,798],ease:'inOutSine',duration:duration*.84},duration*.06)
  time.add(state,{tilt:[0,3],duration:duration*.23,ease:'inOutSine'},0)
  time.add(state,{tilt:[3,-3],duration:duration*.49,ease:'inOutSine'},duration*.23)
  time.add(state,{tilt:[-3,0],duration:duration*.28,ease:'outSine'},duration*.72)
  base.drawScene()
  function draw(ctx,elapsed){
    if(!Number.isFinite(elapsed))throw Error('invalid clock')
    time.seek(Math.max(0,Math.min(duration,elapsed)),true)
    train.x(state.x);progress.width(state.x)
    const index=Math.round((state.x-158)/320)
    stations.forEach(({tab,title,light},i)=>{
      tab.fill(i===index?ink:'#38241710');title.fill(i===index?paper:'#715d49')
      light.visible(state.x>=158+i*320-10)
    })
    for(const {i,car,p} of panels){
      const x=state.x+i*218
      car.visible(x> -100&&x<1060)
      p.rotation(state.tilt*(1+.08*Math.sin(i)))
    }
    moving.drawScene();labels.drawScene()
    for(const l of layers)ctx.drawImage(l.getCanvas()._canvas,0,0,960,540)
    return {x:state.x,tilt:state.tilt,index}
  }
  return {draw,destroy(){time.cancel();layers.forEach(l=>l.destroy())}}
}
if(typeof module!=='undefined')module.exports=createLine
