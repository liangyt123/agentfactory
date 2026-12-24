const fs=require('node:fs')
const path=require('node:path')
const read=name=>fs.readFileSync(path.join(__dirname,name),'utf8')
const all=process.argv.includes('--all')
const {scheduleSpecs}=require('./scenes.js')
const shots=all?scheduleSpecs:scheduleSpecs.slice(-1)
const count=shots.reduce((sum,s)=>sum+s.frames,0)
if(process.argv[2]==='--frames'){
 const scene=require('./node.cjs').schedule({scale:4/3})
 const canvas=require('@napi-rs/canvas').createCanvas(1280,720)
 const ctx=canvas.getContext('2d')
 ctx.scale(4/3,4/3)
 ;(async()=>{
  for(const shot of shots)for(let i=0;i<shot.frames;i++){
   scene.draw(ctx,shot.layout,i/shot.frames)
   if(!process.stdout.write(canvas.toBuffer('image/jpeg',96)))
    await new Promise(resolve=>process.stdout.once('drain',resolve))
  }
  scene.destroy()
 })()
}else{
 const script=source=>'<script>'+source.replace(/<\/script/gi,'<\\/script')+'\n</script>'
 const licenses=['konva/LICENSE','animejs/LICENSE.md'].map(n=>read('node_modules/'+n)).join('\n')
 const js=['node_modules/konva/konva.min.js','node_modules/animejs/dist/bundles/anime.umd.min.js','line.js','scenes.js']
 const html=read('preview.html').replace('/*SHOTS*/',JSON.stringify(shots)).replace('<!--libraries-->',()=>js.map(n=>script(read(n))).join('\n'))
 fs.writeFileSync(process.argv[2],html+'\n<!--\n'+licenses+'\n-->')
}
