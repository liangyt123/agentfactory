import assert from "node:assert/strict";
import fs from "node:fs";
import http from "node:http";
import path from "node:path";
import {fileURLToPath} from "node:url";
import {chromium} from "playwright";

const root=path.resolve(path.dirname(fileURLToPath(import.meta.url)),"..");
const mime={".html":"text/html",".js":"text/javascript",".mjs":"text/javascript",".css":"text/css",".png":"image/png",".svg":"image/svg+xml",".json":"application/json"};
const server=http.createServer((request,response)=>{
 const pathname=decodeURIComponent(new URL(request.url,"http://localhost").pathname);
 const file=path.resolve(root,pathname==="/"?"index.html":"."+pathname);
 if(!file.startsWith(root+path.sep)&&file!==root){response.writeHead(403);response.end("forbidden");return;}
 fs.readFile(file,(error,content)=>{if(error){response.writeHead(404);response.end("not found");return;}response.writeHead(200,{"content-type":mime[path.extname(file)]||"application/octet-stream"});response.end(content);});
});
const port=await new Promise(resolve=>server.listen(0,"127.0.0.1",()=>resolve(server.address().port)));
const browser=await chromium.launch({headless:true,...(process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH?{executablePath:process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH}:{})});
const page=await browser.newPage({viewport:{width:1440,height:900}}),errors=[];
page.on("pageerror",error=>errors.push(error.message));
page.on("console",message=>{if(message.type()==="error")errors.push(message.text());});
try{
 await page.goto(`http://127.0.0.1:${port}/editor.html`,{waitUntil:"networkidle"});
 await page.getByRole("button",{name:"碰撞调校"}).click();
 await page.getByRole("button",{name:/苔石 · rock-west-1/}).click();
 assert.equal(await page.locator("#collisionShape").inputValue(),"mask","object editor should select its alpha-image collision policy");
 assert.equal(await page.locator("#maskFields").isVisible(),true,"image silhouette help should be shown");
 await page.screenshot({path:path.join(root,"artifacts","collision-mask-editor.png")});
 await page.locator("#anchorPointX").fill("58");
 await page.locator("#offsetY").fill("1");
 await page.getByRole("button",{name:"应用碰撞设置"}).click();
 await page.getByRole("button",{name:"保存并应用"}).click();
 const saved=await page.evaluate(()=>JSON.parse(localStorage.getItem("shanhai-wendao-world-config-v3")));
 const rock=saved.collisionPolicies.find(item=>item.id==="rock-west-1");
 assert.equal(rock.shape,"mask");assert.equal(rock.anchorPoint.x,58);assert.equal(rock.offset.y,1);
 await page.reload({waitUntil:"networkidle"});
 await page.getByRole("button",{name:"碰撞调校"}).click();
 await page.getByRole("button",{name:/苔石 · rock-west-1/}).click();
 assert.equal(await page.locator("#collisionShape").inputValue(),"mask","reloaded editor should restore the saved mask settings");
 assert.equal(await page.locator("#anchorPointX").inputValue(),"58");
 assert.deepEqual(errors,[],"real editor interactions should not emit browser errors");
 console.log("PASS: real browser image-mask editor, anchor/offset edits, save and reload.");
}catch(error){await page.screenshot({path:path.join(root,"artifacts","collision-editor-failure.png"),fullPage:true}).catch(()=>{});throw error;}
finally{await browser.close();await new Promise(resolve=>server.close(resolve));}
