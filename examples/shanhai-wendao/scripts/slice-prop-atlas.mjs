import fs from "node:fs";
import path from "node:path";
import {fileURLToPath} from "node:url";
import {PNG} from "pngjs";

const root=path.resolve(path.dirname(fileURLToPath(import.meta.url)),"..");
const atlas=PNG.sync.read(fs.readFileSync(path.join(root,"assets/objects/qinglan-props-atlas.png")));
if(atlas.width!==1536||atlas.height!==1024)throw new Error("Qinglan prop atlas must be exactly 1536×1024");
const files=["ancient-pine","moss-rock","mountain-shrine","old-wood-chest","spirit-spring","old-wood-chest-open"];
for(let index=0;index<files.length;index++){
 const x=(index%3)*512,y=Math.floor(index/3)*512,frame=new PNG({width:512,height:512});
 for(let row=0;row<512;row++){
  const source=((y+row)*atlas.width+x)*4,target=row*512*4;
  atlas.data.copy(frame.data,target,source,source+512*4);
 }
 fs.writeFileSync(path.join(root,"assets/objects",files[index]+".png"),PNG.sync.write(frame));
}
const trees=PNG.sync.read(fs.readFileSync(path.join(root,"assets/objects/tree-species-atlas.png")));
if(trees.width%3||trees.height!==trees.width/3)throw new Error("Tree species atlas must contain three square cells");
const treeNames=["mountain-pine","golden-ginkgo","blue-cedar"],size=trees.width/3;
for(let index=0;index<treeNames.length;index++){
 const frame=new PNG({width:size,height:size}),sourceX=index*size;
 for(let row=0;row<size;row++)trees.data.copy(frame.data,row*size*4,(row*trees.width+sourceX)*4,(row*trees.width+sourceX+size)*4);
 fs.writeFileSync(path.join(root,"assets/objects",treeNames[index]+".png"),PNG.sync.write(frame));
}
process.stdout.write("Sliced six watercolor props and three forest tree variants from the authored atlases.\n");
