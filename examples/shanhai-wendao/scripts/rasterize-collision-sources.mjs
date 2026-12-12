import fs from "node:fs";
import path from "node:path";
import {fileURLToPath} from "node:url";
import {chromium} from "playwright";

const root=path.resolve(path.dirname(fileURLToPath(import.meta.url)),"..");
const spriteManifest=JSON.parse(fs.readFileSync(path.join(root,"assets/sprite-sheet-manifest.json"),"utf8"));
const sourceNames=[
 ["ancient-pine-trunk","ancient-pine"], ["golden-ginkgo-trunk","golden-ginkgo"],
 ["blue-cedar-trunk","blue-cedar"], ["moss-rock","moss-rock"],
 ["mountain-shrine","mountain-shrine"], ["old-wood-chest","old-wood-chest"],
 ["spirit-spring","spirit-spring"]
];
const output=path.join(root,"assets/collision-sources");
const browser=await chromium.launch({headless:true,...(process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH?{executablePath:process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH}:{})});
try{
 const page=await browser.newPage();
 for(const [maskId,objectId] of sourceNames){
  const asset=spriteManifest.objects.find(item=>item.id===objectId);
  if(!asset)throw new Error(objectId+": missing visible image contract");
  const source=fs.readFileSync(path.join(root,"assets",asset.image));
  const extension=path.extname(asset.image).toLowerCase(),mime=extension===".png"?"image/png":"image/svg+xml";
  const width=asset.scale.x,height=asset.scale.y;
  const dataUrl="data:"+mime+";base64,"+source.toString("base64");
  const png=await page.evaluate(async({dataUrl,width,height})=>{
   const image=new Image();image.src=dataUrl;await image.decode();
   const canvas=document.createElement("canvas");canvas.width=width;canvas.height=height;
   const context=canvas.getContext("2d",{willReadFrequently:true});context.clearRect(0,0,width,height);context.drawImage(image,0,0,width,height);
   return canvas.toDataURL("image/png").split(",")[1];
  },{dataUrl,width,height});
  fs.mkdirSync(output,{recursive:true});fs.writeFileSync(path.join(output,maskId+".png"),Buffer.from(png,"base64"));
 }
 process.stdout.write("Rasterized "+sourceNames.length+" object silhouettes from the same PNG art used by the game.\n");
}finally{await browser.close();}
