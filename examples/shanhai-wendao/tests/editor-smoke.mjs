import { chromium } from "playwright";
import assert from "node:assert/strict";
import fs from "node:fs";
import http from "node:http";
import path from "node:path";
import { fileURLToPath } from "node:url";

const root=path.resolve(path.dirname(fileURLToPath(import.meta.url)),"..");
const types={".html":"text/html",".js":"text/javascript",".mjs":"text/javascript",".css":"text/css",".svg":"image/svg+xml",".json":"application/json"};
const server=http.createServer((req,res)=>{
  const pathname=decodeURIComponent(new URL(req.url,"http://localhost").pathname);
  const target=path.resolve(root,pathname==="/"?"index.html":"."+pathname);
  if(!target.startsWith(root+path.sep)&&target!==root){res.writeHead(403);res.end("forbidden");return;}
  if(!fs.existsSync(target)||fs.statSync(target).isDirectory()){res.writeHead(404);res.end("not found");return;}
  res.writeHead(200,{"content-type":types[path.extname(target)]||"application/octet-stream"});
  fs.createReadStream(target).pipe(res);
});
const port=await new Promise(resolve=>server.listen(0,"127.0.0.1",()=>resolve(server.address().port)));
const browser=await chromium.launch({headless:true});
const context=await browser.newContext({viewport:{width:1800,height:1100}});
const page=await context.newPage();
const errors=[];
page.on("pageerror",error=>errors.push(error.message));
try{
  await page.goto("http://127.0.0.1:"+port+"/editor.html",{waitUntil:"networkidle"});
  await page.locator("#worldCanvas").waitFor();
  assert.match(await page.title(),/场景工坊/);
  assert.equal(await page.locator("#validationCount").textContent(),"通过 · 可应用");

  await page.getByRole("button",{name:/P · 石径/}).click();
  await page.locator("#worldCanvas").click({position:{x:5*48+24,y:5*48+24}});
  const draft=await page.evaluate(()=>JSON.parse(localStorage.getItem("shanhai-wendao-world-config-v2-draft")));
  assert.equal(draft.map[5][5],"P","map paint must update the persisted editor draft");
  await page.reload({waitUntil:"networkidle"});
  assert.equal(await page.locator("#saveState").textContent(),"已恢复未应用草稿","editor must recover an interrupted local draft");
  await page.locator("#worldWidth").fill("1008");
  await page.locator("#worldHeight").fill("624");
  await page.getByRole("button",{name:"应用地图尺寸"}).click();
  assert.equal(await page.locator("#validationCount").textContent(),"通过 · 可应用");
  await page.getByRole("button",{name:"保存并应用"}).click();
  const applied=await page.evaluate(()=>JSON.parse(localStorage.getItem("shanhai-wendao-world-config-v2")));
  assert.equal(applied.map[5][5],"P","save must publish the edited map for the runtime");
  assert.equal(applied.width,1008,"editor must persist resized world dimensions");
  assert.equal(applied.height,624,"editor must persist resized world dimensions");

  await page.goto("http://127.0.0.1:"+port+"/index.html",{waitUntil:"networkidle"});
  assert.equal(await page.evaluate(()=>window.ShGameWorld.map[5][5]),"P","game runtime must load the editor's applied map");
  assert.equal(await page.evaluate(()=>window.ShGameWorld.width),1008,"game world must consume the edited width");
  assert.equal(await page.locator("#game").evaluate(el=>el.width),1008,"game canvas must resize to the edited world");
  assert.ok(await page.locator('a[href="./editor.html"]').count(),"game page must link to the scene editor");

  await page.goto("http://127.0.0.1:"+port+"/editor.html",{waitUntil:"networkidle"});
  await page.getByRole("button",{name:"碰撞调校"}).click();
  await page.getByRole("button",{name:/rock-west-1/}).click();
  await page.locator("#offsetX").fill("2");
  await page.getByRole("button",{name:"应用碰撞设置"}).click();
  await page.getByRole("button",{name:/玄清道人/}).click();
  await page.locator("#objectX").fill("310");
  await page.locator("#objectY").fill("386");
  await page.getByRole("button",{name:"应用对象位置"}).click();
  await page.getByRole("button",{name:"保存并应用"}).click();
  const savedWorld=await page.evaluate(()=>JSON.parse(localStorage.getItem("shanhai-wendao-world-config-v2")));
  const collision=savedWorld.collisionPolicies.find(p=>p.id==="rock-west-1");
  assert.equal(collision.offset.x,2,"collision offset must persist per object");
  assert.equal(savedWorld.locations.npc.x,310,"object placement must update the game entity");
  assert.equal(savedWorld.collisionPolicies.find(p=>p.id==="npc").position.x,310,"object placement must move its collider with it");

  await page.goto("http://127.0.0.1:"+port+"/index.html",{waitUntil:"networkidle"});
  assert.equal(await page.evaluate(()=>window.ShGameWorld.collisionPolicies.find(p=>p.id==="rock-west-1").offset.x),2,"runtime collider must use the saved per-object offset");
  assert.equal(await page.evaluate(()=>window.ShGameWorld.locations.npc.x),310,"game runtime must use the edited NPC position");
  assert.equal(await page.evaluate(()=>window.ShGameWorld.collisionPolicies.find(p=>p.id==="npc").position.x),310,"game runtime must keep the NPC collider aligned");
  assert.deepEqual(errors,[],"editor and game must not throw browser runtime errors");
  process.stdout.write("PASS: editor map painting, local draft, applied config, runtime reload, per-object collision tuning, navigation.\n");
}finally{
  await context.close();await browser.close();await new Promise(resolve=>server.close(resolve));
}
