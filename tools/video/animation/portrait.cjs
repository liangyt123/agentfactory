// Render a trusted component directly on its shot clock. No mixed movie input.
const fs = require('node:fs')
const {createCanvas} = require('@napi-rs/canvas')
const {scheduleSpecs} = require('./scenes.js')
const [name,frames,width,dir] = process.argv.slice(2)
const spec = scheduleSpecs.find(s => s.layout === name)
if (!spec || !(+frames > 0 && +frames <= 1800)) throw Error('invalid component or duration')
const scale = +width / 960
const canvas = createCanvas(+width, Math.round(540*scale))
const ctx = canvas.getContext('2d')
ctx.scale(scale,scale)
const renderer = require('./node.cjs').schedule({scale,specs:[{...spec,frames:+frames}]})
try {
  for(let i=0;i<+frames;i++) {
    renderer.draw(ctx,name,i/Math.max(1,+frames-1))
    fs.writeFileSync(dir+'/'+i+'.png',canvas.toBuffer('image/png'))
  }
} finally {renderer.destroy()}
