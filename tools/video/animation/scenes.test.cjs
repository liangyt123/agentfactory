const test=require('node:test')
const assert=require('node:assert/strict')
const {createCanvas}=require('@napi-rs/canvas')
const {scheduleSpecs}=require('./scenes.js')
const scene=require('./node.cjs').schedule
test('four layouts keep consistent timing across cuts and reverse seeks',()=>{
 const s=scene(),c=createCanvas(960,540),g=c.getContext('2d')
 const snap=()=>require('node:crypto').createHash('sha256').update(c.toBuffer('image/png')).digest('hex')
 const snapshots=new Map()
 for(const {layout} of scheduleSpecs){
  const start=s.draw(g,layout,0)
  const middle=s.draw(g,layout,.5)
  snapshots.set(layout,snap())
  const end=s.draw(g,layout,.99)
  if(layout==='hang'){
   assert.deepEqual([start.index,middle.index,end.index],[0,1,2])
  }else{
   assert.deepEqual(start,[0,0,0]);assert.deepEqual(end,[1,1,1])
   assert.ok(middle[0]>0&&middle[2]===0)
  }
 }
 assert.equal(new Set(snapshots.values()).size,4)
 for(const [name,bytes] of snapshots){
  s.draw(g,name,.5);assert.equal(snap(),bytes)
 }
 assert.throws(()=>s.draw(g,'flow',NaN))
 assert.throws(()=>s.draw(g,'unknown',0))
 s.destroy()
})
test('invalid timing and text overflow fail closed',()=>{
 for(const overrides of [{title:'超长标题'.repeat(20)},{items:[['order','A','B',0],['roll','C','D',.7],['machine','E','F',.3]]}]){
  const s=scene({specs:[{...scheduleSpecs[0],...overrides}]})
  assert.throws(()=>s.draw(createCanvas(960,540).getContext('2d'),'dashboard',0))
 }
})
