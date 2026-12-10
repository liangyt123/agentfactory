(function (root, factory) {
  const api = factory();
  if (typeof module === "object" && module.exports) module.exports = api;
  root.ShGameWorld = api;
})(globalThis, function () {
  "use strict";

  const width = 960;
  const height = 576;
  const tileSize = 48;
  const playerRadius = 12;
  const map = [
    "TTTTTTTTTTTTTTTTTTTT",
    "TGGGGGGGGGGGGGGGGGGT",
    "TGGGGGGGGGGWWWWGGGGT",
    "TGGGGGGGGGGWWWWGGGGT",
    "TGGGGGGGPPPPGGGGGGGT",
    "TGGGGGGPPPPPPGGGGGGT",
    "TGGGGGGPPPPPPGGGGGGT",
    "TGGGGGGPPPPPPGGGGGGT",
    "TGGGGGGPPPPPPGGGGGGT",
    "TGGGGGGGPPPPGGGGGGGT",
    "TGGGGGGGGGGGGGGGGGGT",
    "TTTTTTTTTTTTTTTTTTTT"
  ];

  const rocks = [
    { id: "rock-west-1", x: 125, y: 210, r: 27 },
    { id: "rock-west-2", x: 125, y: 265, r: 25 },
    { id: "rock-east-1", x: 835, y: 250, r: 25 },
    { id: "rock-east-2", x: 870, y: 300, r: 27 },
    { id: "rock-south-west", x: 165, y: 490, r: 26 },
    { id: "rock-south-east", x: 820, y: 510, r: 28 },
    { id: "rock-north-1", x: 420, y: 140, r: 22 },
    { id: "rock-south-1", x: 580, y: 520, r: 22 },
    { id: "rock-east-north", x: 885, y: 175, r: 22 },
    { id: "rock-south-mid", x: 380, y: 515, r: 18 }
  ];

  const trees = [
    [70,90,1.1],[180,92,.9],[300,100,.8],[430,85,.85],[550,85,.9],
    [690,90,1.1],[875,95,1],[75,300,1],[170,280,.85],[120,430,.9],
    [225,520,.8],[355,520,.9],[540,530,.85],[680,510,1],[880,420,1],
    [890,535,.8],[850,205,.72],[620,190,.7],[390,180,.7]
  ];

  const locations = {
    spawn: { x: 235, y: 390 },
    npc: { x: 300, y: 386, interactionRadius: 76 },
    chest: { x: 260, y: 235, interactionRadius: 58 },
    spring: { x: 795, y: 168, interactionRadius: 78 },
    herbs: [{x:510,y:245},{x:650,y:420},{x:450,y:490}],
    enemies: [{x:720,y:300,interactionRadius:88},{x:745,y:455,interactionRadius:88}]
  };

  const colliders = [
    ...rocks.map(c => ({ type: "circle", ...c })),
    ...trees.map(([x,y,s],i) => ({ type: "circle", id: "tree-trunk-"+i, x, y:y+6*s, r:7*s })),
    { type: "rect", id: "shrine", x: 132, y: 144, width: 96, height: 48 },
    { type: "circle", id: "chest", x: 260, y: 237, r: 13 },
    { type: "circle", id: "spring", x: 795, y: 171, r: 25 },
    { type: "circle", id: "npc", x: 300, y: 391, r: 11 }
  ];

  const clamp = (value, min, max) => Math.max(min, Math.min(max, value));

  function circleIntersectsRect(cx, cy, radius, rect) {
    if (radius === 0) return cx >= rect.x && cx <= rect.x + rect.width && cy >= rect.y && cy <= rect.y + rect.height;
    const px = clamp(cx, rect.x, rect.x + rect.width);
    const py = clamp(cy, rect.y, rect.y + rect.height);
    const dx = cx - px, dy = cy - py;
    return dx * dx + dy * dy < radius * radius - 1e-7;
  }

  function isBlocked(x, y, radius = playerRadius) {
    if (![x,y,radius].every(Number.isFinite) || radius < 0) return true;
    if (x - radius < 0 || y - radius < 0 || x + radius > width || y + radius > height) return true;

    const minCol = Math.floor((x-radius)/tileSize);
    const maxCol = Math.floor((x+radius)/tileSize);
    const minRow = Math.floor((y-radius)/tileSize);
    const maxRow = Math.floor((y+radius)/tileSize);
    for (let row=minRow; row<=maxRow; row++) {
      for (let col=minCol; col<=maxCol; col++) {
        const tile = map[row] && map[row][col];
        if (tile === "T" || tile === "W" || tile === undefined) {
          if (circleIntersectsRect(x,y,radius,{x:col*tileSize,y:row*tileSize,width:tileSize,height:tileSize})) return true;
        }
      }
    }

    for (const collider of colliders) {
      if (collider.type === "circle") {
        const dx=x-collider.x, dy=y-collider.y, sum=radius+collider.r;
        if (dx*dx+dy*dy < sum*sum-1e-7) return true;
      } else if (collider.type === "rect" && circleIntersectsRect(x,y,radius,collider)) {
        return true;
      }
    }
    return false;
  }

  function moveCircle(x, y, dx, dy, radius = playerRadius) {
    const distance = Math.max(Math.abs(dx), Math.abs(dy));
    const steps = Math.max(1, Math.ceil(distance / Math.max(2, radius / 2)));
    const sx = dx / steps, sy = dy / steps;
    for (let i=0; i<steps; i++) {
      const nx=x+sx;
      if (!isBlocked(nx,y,radius)) x=nx;
      const ny=y+sy;
      if (!isBlocked(x,ny,radius)) y=ny;
    }
    return {x,y};
  }

  function findPath(start, target, targetRadius = 0, radius = playerRadius, step = 12) {
    if (!start || !target || ![start.x,start.y,target.x,target.y,targetRadius,radius,step].every(Number.isFinite)) return null;
    if (isBlocked(start.x,start.y,radius)) return null;
    const cols = Math.floor((width-2*radius)/step)+1;
    const rows = Math.floor((height-2*radius)/step)+1;
    const point = index => ({x:radius+(index%cols)*step,y:radius+Math.floor(index/cols)*step});
    const baseCol = clamp(Math.round((start.x-radius)/step),0,cols-1);
    const baseRow = clamp(Math.round((start.y-radius)/step),0,rows-1);
    const seeds=[];
    for(let dr=-2;dr<=2;dr++)for(let dc=-2;dc<=2;dc++){
      const col=baseCol+dc,row=baseRow+dr;
      if(col<0||row<0||col>=cols||row>=rows)continue;
      const index=row*cols+col,p=point(index);
      if(isBlocked(p.x,p.y,radius)||Math.hypot(p.x-start.x,p.y-start.y)>step*2.2)continue;
      const reachable=moveCircle(start.x,start.y,p.x-start.x,p.y-start.y,radius);
      if(Math.hypot(reachable.x-p.x,reachable.y-p.y)<=2)seeds.push({index,distance:Math.hypot(p.x-start.x,p.y-start.y)});
    }
    seeds.sort((a,b)=>a.distance-b.distance);
    if(!seeds.length)return null;
    const startIndex=seeds[0].index;
    const parent = new Int32Array(cols*rows);
    parent.fill(-2);
    parent[startIndex] = -1;
    const queue = new Int32Array(cols*rows);
    let head=0,tail=0,goal=-1;
    queue[tail++]=startIndex;
    const directions=[[-1,0],[1,0],[0,-1],[0,1],[-1,-1],[1,-1],[-1,1],[1,1]];
    while(head<tail) {
      const current=queue[head++], p=point(current);
      if (Math.hypot(p.x-target.x,p.y-target.y)<=targetRadius) {goal=current;break;}
      const cx=current%cols, cy=Math.floor(current/cols);
      for(const [dc,dr] of directions) {
        const nc=cx+dc,nr=cy+dr;
        if(nc<0||nr<0||nc>=cols||nr>=rows)continue;
        const next=nr*cols+nc;
        if(parent[next]!==-2)continue;
        const np=point(next);
        if(isBlocked(np.x,np.y,radius))continue;
        if(dc!==0&&dr!==0) {
          const sideA=point(cy*cols+nc),sideB=point(nr*cols+cx);
          if(isBlocked(sideA.x,sideA.y,radius)||isBlocked(sideB.x,sideB.y,radius))continue;
        }
        parent[next]=current;
        queue[tail++]=next;
      }
    }
    if(goal<0)return null;
    const path=[];
    for(let current=goal;current!==-1;current=parent[current])path.push(point(current));
    path.reverse();
    return path;
  }

  function validateMap() {
    const errors=[];
    const widthInTiles=map[0]?.length||0;
    if(!widthInTiles)errors.push("map is empty");
    map.forEach((row,index)=>{
      if(row.length!==widthInTiles)errors.push("map row "+index+" has inconsistent width");
      if(/[^TGWP]/.test(row))errors.push("map row "+index+" contains an unknown tile");
      if(row[0]!=="T"||row[row.length-1]!=="T")errors.push("map row "+index+" is missing a side boundary");
    });
    if(map[0]?.includes("G")||map[0]?.includes("P")||map[0]?.includes("W"))errors.push("north boundary must be solid");
    if(map[map.length-1]?.includes("G")||map[map.length-1]?.includes("P")||map[map.length-1]?.includes("W"))errors.push("south boundary must be solid");
    if(isBlocked(locations.spawn.x,locations.spawn.y,10))errors.push("player spawn is blocked");
    return errors;
  }

  return Object.freeze({width,height,tileSize,playerRadius,map,rocks,trees,colliders,locations,isBlocked,moveCircle,findPath,validateMap});
});
