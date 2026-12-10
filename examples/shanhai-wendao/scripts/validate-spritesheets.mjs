#!/usr/bin/env node
import fs from "node:fs";
import path from "node:path";
import {fileURLToPath} from "node:url";
import {PNG} from "pngjs";

export const DIRECTIONS=Object.freeze(["up","up-right","right","down-right","down","down-left","left","up-left"]);
const validPoint=p=>p&&Number.isFinite(p.x)&&Number.isFinite(p.y);
const isRecord=v=>v!==null&&typeof v==="object"&&!Array.isArray(v);

export function validateSpriteSheetBuffer(buffer,spec){
  const errors=[];
  if(!isRecord(spec)||typeof spec.id!=="string"||!spec.id.trim())return ["sprite sheet requires a stable id"];
  for(const key of ["frame_width","frame_height","columns","rows"]){
    if(!Number.isInteger(spec[key])||spec[key]<=0)errors.push(spec.id+"."+key+" must be a positive integer");
  }
  if(!Number.isInteger(spec.alpha_threshold)||spec.alpha_threshold<0||spec.alpha_threshold>255)errors.push(spec.id+".alpha_threshold must be 0..255");
  if(!Number.isInteger(spec.safe_inset_px)||spec.safe_inset_px<0)errors.push(spec.id+".safe_inset_px must be a non-negative integer");
  if(errors.length)return errors;
  let png;
  try{png=PNG.sync.read(buffer);}catch(error){return [spec.id+" image cannot be decoded: "+error.message];}
  if(png.width!==spec.frame_width*spec.columns||png.height!==spec.frame_height*spec.rows){
    errors.push(spec.id+" image dimensions must exactly equal frame_width*columns by frame_height*rows");
    return errors;
  }
  const total=spec.columns*spec.rows,inset=spec.safe_inset_px,threshold=spec.alpha_threshold;
  const nonEmpty=new Set();
  for(let frame=0;frame<total;frame++){
    const col=frame%spec.columns,row=Math.floor(frame/spec.columns);
    let minX=spec.frame_width,minY=spec.frame_height,maxX=-1,maxY=-1;
    for(let y=0;y<spec.frame_height;y++)for(let x=0;x<spec.frame_width;x++){
      const alpha=png.data[((row*spec.frame_height+y)*png.width+(col*spec.frame_width+x))*4+3];
      if(alpha<=threshold)continue;
      minX=Math.min(minX,x);minY=Math.min(minY,y);maxX=Math.max(maxX,x);maxY=Math.max(maxY,y);
    }
    if(maxX<0)continue;
    nonEmpty.add(frame);
    if(minX<inset||minY<inset||maxX>=spec.frame_width-inset||maxY>=spec.frame_height-inset){
      errors.push(spec.id+" frame "+frame+" opaque pixels cross the declared "+inset+"px safe inset");
    }
  }
  if(spec.require_nonempty_frames===true&&nonEmpty.size!==total){
    errors.push(spec.id+" has empty frames but require_nonempty_frames is enabled");
  }
  if(!isRecord(spec.clips))errors.push(spec.id+".clips must be an object");
  else{
    const required=Array.isArray(spec.required_clips)?spec.required_clips:[];
    for(const clipName of required)if(!isRecord(spec.clips[clipName]))errors.push(spec.id+" is missing required clip "+clipName);
    for(const [clipName,clip] of Object.entries(spec.clips)){
      if(!isRecord(clip)||!isRecord(clip.directions)){errors.push(spec.id+"."+clipName+" must define directional frame lists");continue;}
      for(const direction of DIRECTIONS){
        const frames=clip.directions[direction];
        if(!Array.isArray(frames)||frames.length===0){errors.push(spec.id+"."+clipName+" is missing direction "+direction);continue;}
        for(const frame of frames)if(!Number.isInteger(frame)||frame<0||frame>=total)errors.push(spec.id+"."+clipName+"."+direction+" references invalid frame "+frame);
      }
    }
    const walk=spec.clips.walk?.directions,battle=spec.clips.battle?.directions;
    if(walk&&battle){
      for(const direction of DIRECTIONS){
        const a=new Set(walk[direction]||[]),b=battle[direction]||[];
        if(b.some(frame=>a.has(frame)))errors.push(spec.id+" battle pose reuses a walking frame for "+direction);
      }
    }
  }
  if(spec.shadow!==undefined&&spec.shadow!==null){
    const shadow=spec.shadow;
    if(!isRecord(shadow)||typeof shadow.enabled!=="boolean")errors.push(spec.id+".shadow must declare enabled");
    else if(shadow.enabled){
      if(!validPoint(shadow.offset)||!validPoint(shadow.scale)||shadow.scale.x<=0||shadow.scale.y<=0||
        !Number.isFinite(shadow.opacity)||shadow.opacity<0||shadow.opacity>1||
        !Number.isFinite(shadow.blur)||shadow.blur<0)errors.push(spec.id+".shadow has invalid per-asset offset, scale, opacity or blur");
    }
  }
  return [...new Set(errors)];
}

export function validateVectorSpriteSheet(svg,spec){
  const errors=[];
  const root=svg.match(/<svg\\b[^>]*>/);
  const width=root?.[0].match(/\\bwidth="(\\d+)"/),height=root?.[0].match(/\\bheight="(\\d+)"/);
  if(!width||!height||Number(width[1])!==spec.frame_width*spec.columns||Number(height[1])!==spec.frame_height*spec.rows)errors.push(spec.id+" SVG dimensions do not match the declared cell grid");
  const frames=[...svg.matchAll(/data-frame="(\\d+)"/g)].map(m=>Number(m[1]));
  const total=spec.columns*spec.rows;
  if(frames.length!==total||new Set(frames).size!==total||frames.some(n=>!Number.isInteger(n)||n<0||n>=total))errors.push(spec.id+" SVG must declare every sprite cell exactly once with data-frame");
  if(!isRecord(spec.clips))errors.push(spec.id+".clips must be an object");
  else{
    for(const name of spec.required_clips||[])if(!isRecord(spec.clips[name]))errors.push(spec.id+" is missing required clip "+name);
    for(const [name,clip] of Object.entries(spec.clips)){
      if(!isRecord(clip)||!isRecord(clip.directions)){errors.push(spec.id+"."+name+" must define directional frame lists");continue;}
      for(const direction of DIRECTIONS){
        const indexes=clip.directions[direction];
        if(!Array.isArray(indexes)||!indexes.length)errors.push(spec.id+"."+name+" is missing direction "+direction);
        else for(const index of indexes)if(!Number.isInteger(index)||index<0||index>=total)errors.push(spec.id+"."+name+"."+direction+" references invalid frame "+index);
      }
    }
  }
  if(spec.shadow?.enabled&&(!validPoint(spec.shadow.offset)||!validPoint(spec.shadow.scale)||spec.shadow.scale.x<=0||spec.shadow.scale.y<=0||!Number.isFinite(spec.shadow.opacity)||spec.shadow.opacity<0||spec.shadow.opacity>1||!Number.isFinite(spec.shadow.blur)||spec.shadow.blur<0))errors.push(spec.id+".shadow has invalid per-asset offset, scale, opacity or blur");
  return [...new Set(errors)];
}

export function validateSpriteManifest(manifest,manifestDirectory){
  if(!isRecord(manifest)||manifest.schema_version!=="agentfactory.sprite-sheet-manifest/v1"||!Array.isArray(manifest.sheets)){
    return ["sprite manifest schema or sheets collection is invalid"];
  }
  const errors=[],seen=new Set();
  for(const spec of manifest.sheets){
    if(!spec||typeof spec.id!=="string"||seen.has(spec.id)){errors.push("sprite sheet id is empty or duplicated");continue;}
    seen.add(spec.id);
    if(typeof spec.image!=="string"||!spec.image.trim()){errors.push(spec.id+" image path is missing");continue;}
    const imagePath=path.resolve(manifestDirectory,spec.image);
    if(!imagePath.startsWith(path.resolve(manifestDirectory)+path.sep)){errors.push(spec.id+" image path escapes the manifest directory");continue;}
    if(!fs.existsSync(imagePath)){errors.push(spec.id+" image is missing: "+spec.image);continue;}
    const extension=path.extname(imagePath).toLowerCase();
    if(extension===".svg")errors.push(...validateVectorSpriteSheet(fs.readFileSync(imagePath,"utf8"),spec));
    else errors.push(...validateSpriteSheetBuffer(fs.readFileSync(imagePath),spec));
  }
  return errors;
}

if(process.argv[1]&&path.resolve(process.argv[1])===fileURLToPath(import.meta.url)){
  const manifestPath=path.resolve(process.argv[2]||"assets/sprite-sheet-manifest.json");
  try{
    const manifest=JSON.parse(fs.readFileSync(manifestPath,"utf8"));
    const errors=validateSpriteManifest(manifest,path.dirname(manifestPath));
    if(errors.length){process.stderr.write(errors.join("\n")+"\n");process.exitCode=1;}
    else process.stdout.write("PASS: sprite-sheet manifest and per-frame contracts ("+manifest.sheets.length+" registered sheets).\n");
  }catch(error){process.stderr.write(error.message+"\n");process.exitCode=1;}
}
