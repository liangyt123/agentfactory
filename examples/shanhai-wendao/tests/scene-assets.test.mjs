import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import {fileURLToPath} from "node:url";
import {PNG} from "pngjs";

const root=path.resolve(path.dirname(fileURLToPath(import.meta.url)),"..");
const manifest=JSON.parse(fs.readFileSync(path.join(root,"assets/sprite-sheet-manifest.json"),"utf8"));

test("scene asset manifest is versioned and has unique, complete object contracts",()=>{
  assert.equal(manifest.schema_version,"agentfactory.sprite-sheet-manifest/v1");
  assert.ok(Array.isArray(manifest.objects)&&manifest.objects.length>=6);
  const ids=new Set();
  for(const item of manifest.objects){
    assert.ok(item.id&&!ids.has(item.id),"asset IDs must be unique");
    ids.add(item.id);
    assert.ok(item.image,"each scene asset needs an image path");
    assert.ok(item.anchor&&Number.isFinite(item.anchor.x)&&Number.isFinite(item.anchor.y));
    assert.ok(item.scale&&Number.isFinite(item.scale.x)&&item.scale.x>0&&Number.isFinite(item.scale.y)&&item.scale.y>0);
    assert.ok(fs.existsSync(path.join(root,"assets",item.image)),item.id+" image must exist");
    if(item.opened_image)assert.ok(fs.existsSync(path.join(root,"assets",item.opened_image)),item.id+" opened state must exist");
    const imagePath=path.join(root,"assets",item.image);
    if(item.image.endsWith(".svg")){
      const svg=fs.readFileSync(imagePath,"utf8"),viewBox=svg.match(/viewBox="0 0 ([0-9.]+) ([0-9.]+)"/);
      assert.ok(viewBox,item.id+" SVG needs an explicit viewBox");
      assert.ok(item.anchor.x<=Number(viewBox[1])&&item.anchor.y<=Number(viewBox[2]),item.id+" anchor must remain inside its source canvas");
    }else{
      const image=PNG.sync.read(fs.readFileSync(imagePath));
      assert.ok(item.anchor.x<=image.width&&item.anchor.y<=image.height,item.id+" anchor must remain inside its source canvas");
      assert.ok(image.data.some((_,index)=>index%4===3&&image.data[index]>48),item.id+" PNG needs visible opaque art");
    }
  }
});

test("runtime and editor both consume the shared manifest registry",()=>{
  const runtime=fs.readFileSync(path.join(root,"game.js"),"utf8");
  const editor=fs.readFileSync(path.join(root,"editor.js"),"utf8");
  const registry=fs.readFileSync(path.join(root,"scene-assets.mjs"),"utf8");
  assert.match(runtime,/loadSceneAssets/);
  assert.match(runtime,/sceneAssets\.draw\(/);
  assert.match(runtime,/sceneAssets\.depthY\(/);
  assert.match(editor,/loadSceneAssets/);
  assert.match(editor,/sceneAssets\.objects\.get/);
  assert.match(registry,/sprite-sheet-manifest\.json/);
  assert.match(registry,/image\.decode\(\)/);
});
