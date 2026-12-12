import fs from "node:fs";
import path from "node:path";
import {fileURLToPath} from "node:url";
import {PNG} from "pngjs";

const root=path.resolve(path.dirname(fileURLToPath(import.meta.url)),"..");
function vividFringe(r,g,b){const high=Math.max(r,g,b),low=Math.min(r,g,b);return high>135&&(high-low)>42&&((r>g*1.28&&r>b*1.22)||(r>145&&g>125&&b<r*.78)||(g>b*1.12&&g>r*1.18)||(b>r*1.22&&g>r*1.18));}
function cutout(sourcePath,outputDir,names,columns){
 const image=PNG.sync.read(fs.readFileSync(sourcePath)),cellWidth=Math.floor(image.width/columns);
 for(let col=0;col<columns;col++){
  const x0=col*cellWidth,w=col===columns-1?image.width-x0:cellWidth;
  const frame=new PNG({width:w,height:image.height});
  for(let y=0;y<image.height;y++)for(let x=0;x<w;x++)image.data.copy(frame.data,(y*w+x)*4,(y*image.width+x0+x)*4,(y*image.width+x0+x)*4+4);
  const visited=new Uint8Array(w*image.height),queue=[];
  const seed=(x,y)=>{const k=y*w+x,i=k*4;if(!visited[k]&&frame.data[i+3]>0&&vividFringe(frame.data[i],frame.data[i+1],frame.data[i+2])){visited[k]=1;queue.push(k);}};
  for(let x=0;x<w;x++){seed(x,0);seed(x,image.height-1);}for(let y=0;y<image.height;y++){seed(0,y);seed(w-1,y);}
  for(let head=0;head<queue.length;head++){const k=queue[head],x=k%w,y=Math.floor(k/w),i=k*4;frame.data[i+3]=0;if(x>0)seed(x-1,y);if(x+1<w)seed(x+1,y);if(y>0)seed(x,y-1);if(y+1<image.height)seed(x,y+1);}
  const distance=new Uint8Array(w*image.height),edge=[];
  for(let y=0;y<image.height;y++)for(let x=0;x<w;x++){const k=y*w+x;if(frame.data[k*4+3]===0){distance[k]=1;edge.push(k);}}
  for(let head=0;head<edge.length;head++){const k=edge[head],x=k%w,y=Math.floor(k/w),next=distance[k]+1;if(next>18)continue;for(const n of [x>0?k-1:-1,x+1<w?k+1:-1,y>0?k-w:-1,y+1<image.height?k+w:-1])if(n>=0&&!distance[n]){distance[n]=next;edge.push(n);}}
  for(let k=0;k<distance.length;k++){const i=k*4;if(distance[k]>0&&distance[k]<13&&frame.data[i+3]>0&&vividFringe(frame.data[i],frame.data[i+1],frame.data[i+2]))frame.data[i+3]=0;}
  let minX=w,minY=image.height,maxX=-1,maxY=-1;
  for(let y=0;y<image.height;y++)for(let x=0;x<w;x++)if(frame.data[(y*w+x)*4+3]>18){minX=Math.min(minX,x);minY=Math.min(minY,y);maxX=Math.max(maxX,x);maxY=Math.max(maxY,y);}
  if(maxX<minX)throw new Error(names[col]+" cutout is empty");
  const margin=12,left=Math.max(0,minX-margin),top=Math.max(0,minY-margin),right=Math.min(w,maxX+margin+1),bottom=Math.min(image.height,maxY+margin+1),trimmed=new PNG({width:right-left,height:bottom-top});
  for(let y=top;y<bottom;y++)frame.data.copy(trimmed.data,(y-top)*trimmed.width*4,(y*w+left)*4,(y*w+right)*4);
  fs.mkdirSync(outputDir,{recursive:true});fs.writeFileSync(path.join(outputDir,names[col]+".png"),PNG.sync.write(trimmed));
 }
}
cutout(path.join(root,"assets/character-lineup.png"),path.join(root,"assets/battle"),["hanli","qingyi","xuanqing"],3);
cutout(path.join(root,"assets/battle/beast-atlas.png"),path.join(root,"assets/battle"),["mist-fox","mountain-wolf","sealed-guardian"],3);
process.stdout.write("Prepared six alpha-clean, individually trimmed battle portraits.\n");
