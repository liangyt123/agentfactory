const fs=require('node:fs')
const path=require('node:path')
const read=name=>fs.readFileSync(path.join(__dirname,name),'utf8')
const count=106
if(process.argv[2]==='--frames'){
 const scene=require('./node.cjs')({scale:4/3})
 const canvas=require('@napi-rs/canvas').createCanvas(1280,720)
 const ctx=canvas.getContext('2d')
 ctx.scale(4/3,4/3)
 ;(async()=>{
  for(let i=0;i<count;i++){
   scene.draw(ctx,i*1000/30)
   if(!process.stdout.write(canvas.toBuffer('image/jpeg',96)))
    await new Promise(resolve=>process.stdout.once('drain',resolve))
  }
  scene.destroy()
 })()
}else{
 const script=source=>'<script>'+source.replace(/<\/script/gi,'<\\/script')+'\n</script>'
 const licenses=['konva/LICENSE','animejs/LICENSE.md'].map(n=>read('node_modules/'+n)).join('\n')
 const js=['node_modules/konva/konva.min.js','node_modules/animejs/dist/bundles/anime.umd.min.js','line.js']
 const html=read('preview.html').replace('<!--libraries-->',()=>js.map(n=>script(read(n))).join('\n'))
 fs.writeFileSync(process.argv[2],html+'\n<!--\n'+licenses+'\n-->')
}
