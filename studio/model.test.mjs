import test from "node:test";
import assert from "node:assert/strict";
import {createStarterProject,paintTile,validateProject,recordTemplate} from "./model.mjs";

const hash = ch => ch.repeat(64);
function completeProject() {
  const p=createStarterProject("jade-valley","Jade Valley");
  p.assets=[
    {id:"ground",path:"assets/ground.png",kind:"tile",width:48,height:48,sha256:hash("a"),collision:{mode:"none",anchor:{x:0,y:0},offset:{x:0,y:0}}},
    {id:"elder",path:"assets/elder.png",kind:"character",width:64,height:96,sha256:hash("b"),collision:{mode:"alpha_mask",alpha_threshold:96,anchor:{x:.5,y:.9},offset:{x:0,y:0}}}
  ];
  p.scenes[0].tiles.G.asset_id="ground";
  p.entities=[{id:"player",scene_id:"first-scene",kind:"player",asset_id:"elder",x:100,y:100},{id:"elder-npc",scene_id:"first-scene",kind:"npc",asset_id:"elder",x:150,y:100,dialogue_id:"elder-talk",quest_id:"first-trial"}];
  p.dialogues=[{id:"elder-talk",start:"start-node",nodes:[{id:"start-node",text:"Welcome",options:[{text:"Accept",next:"end-node"}]},{id:"end-node",text:"Good luck",options:[]}]}];
  p.items=[{id:"spirit-herb",name:"Spirit Herb",kind:"material",stack_limit:99}];
  p.quests=[{id:"first-trial",npc_id:"elder-npc",prerequisites:[],objectives:[{kind:"collect",target_id:"spirit-herb",count:3}],rewards:[]}];
  p.acceptance=[{id:"first-trial-flow",steps:[{action:"interact",target_id:"elder-npc"},{action:"collect",target_id:"spirit-herb"},{action:"save"},{action:"load"}],assertions:[{path:"state.quest.first-trial.completed",equals:true}]}];
  return p;
}

test("starter project is an editable draft and clearly fails final validation",()=>{
  const p=createStarterProject();
  assert.equal(p.scenes.length,1);
  assert.equal(p.scenes[0].layers[0].rows.length,12);
  assert.ok(validateProject(p).some(e=>e.includes("至少需要一个场景")));
});

test("complete linked project passes validation",()=>{
  assert.deepEqual(validateProject(completeProject()),[]);
});

test("tile painting changes one cell and rejects unknown/out-of-range tiles",()=>{
  const p=createStarterProject();
  paintTile(p,"first-scene","ground",2,3,"W");
  assert.equal(p.scenes[0].layers[0].rows[2][3],"W");
  assert.throws(()=>paintTile(p,"first-scene","ground",99,0,"W"));
  assert.throws(()=>paintTile(p,"first-scene","ground",0,0,"X"));
});

test("templates create stable editable records",()=>{
  assert.equal(recordTemplate("quests","trial").id,"trial");
  const scene=recordTemplate("scenes","scene-two");
  assert.equal(scene.layers[0].rows.length,scene.height/scene.tile_size);
  assert.equal(scene.layers[0].rows[0].length,scene.width/scene.tile_size);
  assert.equal(recordTemplate("assets","tree").collision.mode,"alpha_mask");
  assert.equal(recordTemplate("acceptance","smoke").steps[0].action,"interact");
});

test("validator rejects unsafe asset paths, broken references and quest cycles",()=>{
  const unsafe=completeProject(); unsafe.assets[0].path="../outside.png";
  assert.ok(validateProject(unsafe).some(e=>e.includes("路径不安全")));
  const broken=completeProject(); broken.entities[1].dialogue_id="missing";
  assert.ok(validateProject(broken).some(e=>e.includes("对话引用不存在")));
  const cycle=completeProject();
  cycle.quests.push({id:"second-trial",npc_id:"elder-npc",prerequisites:["first-trial"],objectives:[{kind:"collect",target_id:"spirit-herb",count:1}],rewards:[]});
  cycle.quests[0].prerequisites=["second-trial"];
  assert.ok(validateProject(cycle).some(e=>e.includes("任务前置条件存在环")));
});

test("entity appearance overrides are optional and independent of asset collision",()=>{
  const p=completeProject(), entity=p.entities[1];
  entity.display_anchor={x:.25,y:.5};
  entity.shadow={enabled:false,offset:{x:40,y:16},scale:{x:.75,y:.2},opacity:.5,blur:4};
  assert.deepEqual(validateProject(JSON.parse(JSON.stringify(p))),[]);
  assert.deepEqual(p.assets[1].collision.anchor,{x:.5,y:.9});
  entity.display_anchor.x=2; entity.shadow.scale.x=0;
  assert.ok(validateProject(p).some(error=>error.includes("显示锚点无效")));
  assert.ok(validateProject(p).some(error=>error.includes("阴影参数无效")));
});
