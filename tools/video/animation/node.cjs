const K=require('konva').default
const anime=require('animejs')
const canvas=require('@napi-rs/canvas')
const createLine=require('./line.js')
K.autoDrawEnabled=false
K.setCanvasBackend({name:'napi',createCanvas:()=>canvas.createCanvas(300,300),createImage:()=>new canvas.Image()})
module.exports=opts=>createLine(K,anime,opts)
module.exports.schedule=opts=>require('./scenes.js').createSchedule(K,anime,createLine,opts)
