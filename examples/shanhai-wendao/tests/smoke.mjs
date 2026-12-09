import { chromium } from "playwright";
import http from "node:http";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
const root=path.resolve(path.dirname(fileURLToPath(import.meta.url)),"..");
const types={".html":"text/html",".js":"text/javascript",".css":"text/css",".svg":"image/svg+xml"};
const server=http.createServer((req,res)=>{const pathname=decodeURIComponent(new URL(req.url,"http://localhost").pathname);const target=path.join(root,pathname==="/"?"index.html":pathname.replace(/^\//,""));if(!target.startsWith(root)||!fs.existsSync(target)||fs.statSync(target).isDirectory()){res.writeHead(404);res.end("not found");return;}res.writeHead(200,{"content-type":types[path.extname(target)]||"application/octet-stream"});fs.createReadStream(target).pipe(res);});
const listen=()=>new Promise(resolve=>server.listen(0,"127.0.0.1",()=>resolve(server.address().port)));
const browser=await chromium.launch({headless:true}),errors=[];
try{
 const port=await listen(),page=await browser.newPage({viewport:{width:1440,height:1000}});
 page.on("pageerror",e=>errors.push(e.message));
 await page.goto("http://127.0.0.1:"+port+"/?test=1");
 await page.getByRole("button",{name:/开始修行/}).click();
 await page.waitForFunction(()=>window.__GAME_TEST__&&window.__GAME_TEST__.snapshot().started);
 const before=await page.evaluate(()=>window.__GAME_TEST__.snapshot().player.y);
 await page.keyboard.down("w");await page.waitForTimeout(260);await page.keyboard.up("w");
 const after=await page.evaluate(()=>window.__GAME_TEST__.snapshot().player.y);
 if(!(after<before))throw new Error("keyboard movement did not move player north");
 await page.evaluate(()=>window.__GAME_TEST__.teleport(300,386));await page.keyboard.press("e");await page.waitForFunction(()=>window.__GAME_TEST__.snapshot().dialogOpen);await page.keyboard.press("Enter");
 await page.waitForFunction(()=>window.__GAME_TEST__.snapshot().quest.accepted);
 for(const point of [[510,245],[650,420],[450,490]]){await page.evaluate(p=>window.__GAME_TEST__.teleport(p[0],p[1]),point);await page.waitForTimeout(100);}
 let snap=await page.evaluate(()=>window.__GAME_TEST__.snapshot());
 if(snap.player.herbCount!==3)throw new Error("expected 3 herbs, got "+snap.player.herbCount);
 await page.evaluate(()=>window.__GAME_TEST__.teleport(690,300));await page.keyboard.press("j");await page.waitForTimeout(350);await page.keyboard.press("j");await page.waitForTimeout(350);
 snap=await page.evaluate(()=>window.__GAME_TEST__.snapshot());if(snap.quest.kills<1)throw new Error("sword combat did not defeat a beast");
 await page.evaluate(()=>window.__GAME_TEST__.teleport(795,168));const qiBefore=await page.evaluate(()=>window.__GAME_TEST__.snapshot().player.qi);await page.keyboard.press("r");
 const qiAfter=await page.evaluate(()=>window.__GAME_TEST__.snapshot().player.qi);if(!(qiAfter>qiBefore))throw new Error("spirit spring did not restore qi");
 await page.evaluate(()=>window.__GAME_TEST__.teleport(300,386));await page.keyboard.press("e");await page.waitForFunction(()=>window.__GAME_TEST__.snapshot().dialogOpen);await page.keyboard.press("Enter");
 await page.waitForFunction(()=>window.__GAME_TEST__.snapshot().quest.completed);await page.getByRole("button",{name:"保存修为"}).click();
 const saved=await page.evaluate(()=>window.__GAME_TEST__.snapshot());await page.reload();await page.waitForFunction(()=>window.__GAME_TEST__&&window.__GAME_TEST__.snapshot());
 await page.getByRole("button",{name:/开始修行/}).click();await page.getByRole("button",{name:"读取存档"}).click();
 const restored=await page.evaluate(()=>window.__GAME_TEST__.snapshot());
 if(!restored.quest.completed||restored.player.herbCount!==saved.player.herbCount||restored.player.stones!==saved.player.stones)throw new Error("save/load did not restore completed quest state");
 if(errors.length)throw new Error("browser errors: "+errors.join("; "));
 console.log("PASS: start, keyboard movement, NPC quest, herb collection, sword combat, spirit spring, quest completion, save/load");
}finally{await browser.close();await new Promise(resolve=>server.close(resolve));}
