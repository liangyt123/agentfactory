import test from "node:test";
import assert from "node:assert/strict";
import {PNG} from "pngjs";
import {DIRECTIONS,validateSpriteSheetBuffer,validateSpriteManifest,validateVectorSpriteSheet} from "../scripts/validate-spritesheets.mjs";

function makeSheet({columns=8,rows=2,frameWidth=8,frameHeight=8,edge=false}={}){
 const png=new PNG({width:columns*frameWidth,height:rows*frameHeight});
 for(let frame=0;frame<columns*rows;frame++){
  const col=frame%columns,row=Math.floor(frame/columns);
  const x=col*frameWidth+(edge?frameWidth-1:2),y=row*frameHeight+2;
  const i=(y*png.width+x)*4;png.data[i]=255;png.data[i+1]=255;png.data[i+2]=255;png.data[i+3]=255;
 }
 return PNG.sync.write(png);
}
function spec(overrides={}){
 const walk=Object.fromEntries(DIRECTIONS.map((d,i)=>[d,[i]]));
 const battle=Object.fromEntries(DIRECTIONS.map((d,i)=>[d,[8+i]]));
 return {id:"player",image:"player.png",frame_width:8,frame_height:8,columns:8,rows:2,alpha_threshold:0,safe_inset_px:1,required_clips:["walk","battle"],clips:{walk:{directions:walk},battle:{directions:battle}},...overrides};
}

test("validates eight directional walk and separate battle-pose frames",()=>{
 assert.deepEqual(validateSpriteSheetBuffer(makeSheet(),spec()),[]);
});
test("rejects opaque pixels spilling to a sprite-cell edge",()=>{
 assert.match(validateSpriteSheetBuffer(makeSheet({edge:true}),spec()).join("\n"),/safe inset/);
});
test("rejects dimensions that do not match the declared cell grid",()=>{
 const bad=spec({columns:4});
 assert.match(validateSpriteSheetBuffer(makeSheet(),bad).join("\n"),/dimensions/);
});
test("requires all eight directions for every declared clip",()=>{
 const bad=spec();delete bad.clips.walk.directions["up-left"];
 assert.match(validateSpriteSheetBuffer(makeSheet(),bad).join("\n"),/missing direction up-left/);
});
test("battle pose cannot silently reuse walking frames",()=>{
 const bad=spec();bad.clips.battle.directions.down=[4];
 assert.match(validateSpriteSheetBuffer(makeSheet(),bad).join("\n"),/reuses a walking frame/);
});
test("validates asset-specific shadow values without imposing a global default",()=>{
 const valid=spec({shadow:{enabled:true,offset:{x:0,y:4},scale:{x:1.2,y:.4},opacity:.25,blur:3}});
 assert.deepEqual(validateSpriteSheetBuffer(makeSheet(),valid),[]);
 const invalid=spec({shadow:{enabled:true,offset:{x:0,y:4},scale:{x:0,y:.4},opacity:2,blur:-1}});
 assert.match(validateSpriteSheetBuffer(makeSheet(),invalid).join("\n"),/shadow has invalid/);
});
test("empty manifest is a valid honest state while reference assets are unavailable",()=>{
 assert.deepEqual(validateSpriteManifest({schema_version:"agentfactory.sprite-sheet-manifest/v1",sheets:[]},"/tmp"),[]);
});

test("validates original SVG sprite sheet cell grid and frame ids",()=>{
 const svg='<svg width="256" height="256">'+Array.from({length:16},(_,i)=>'<g data-frame="'+i+'"></g>').join("")+'</svg>';
 const vectorSpec={id:"player",frame_width:64,frame_height:64,columns:4,rows:4,required_clips:["idle","walk"],clips:{
  idle:{directions:Object.fromEntries(DIRECTIONS.map((d,i)=>[d,[i*2]]))},
  walk:{directions:Object.fromEntries(DIRECTIONS.map((d,i)=>[d,[i*2+1]]))}
 },shadow:{enabled:true,offset:{x:0,y:11},scale:{x:.62,y:.24},opacity:.28,blur:2}};
 assert.deepEqual(validateVectorSpriteSheet(svg,vectorSpec),[]);
 assert.match(validateVectorSpriteSheet(svg.replace('data-frame="15"','data-frame="14"'),vectorSpec).join("\n"),/every sprite cell exactly once/);
});
