import test from "node:test";
import assert from "node:assert/strict";
import {createRequire} from "node:module";
import {createShanhaiWendaoEditorModule} from "../editor-module.mjs";
import {GameEditorRegistry,VersionedContentStore,applyGameEdit,createRuntimeSnapshot} from "../../game-editor/extension-api.mjs";
import {WORLD_CONFIG_SCHEMA} from "../editor-model.mjs";
const require=createRequire(import.meta.url);
const world=require("../world.js");
const makeConfig=()=>world.defaultConfig();

test("山海问道 contributes its own world and collision panels",()=>{
 const module=createShanhaiWendaoEditorModule();
 assert.equal(module.id,"shanhai-wendao.rpg");
 assert.equal(module.schemas[0].id,WORLD_CONFIG_SCHEMA);
 assert.deepEqual(module.contributions.navigation.map(x=>x.id),["world","collision"]);
});
test("game-specific module validates the exact world schema",()=>{
 const module=createShanhaiWendaoEditorModule();
 assert.deepEqual(module.validate(makeConfig()),[]);
});
test("module rejects commands belonging to another game domain",()=>{
 const module=createShanhaiWendaoEditorModule();
 assert.throws(()=>module.applyCommand({}, {type:"rts.create-unit"}),/不支持命令/);
});
test("RPG commands edit the actual world config consumed by the game",()=>{
 const module=createShanhaiWendaoEditorModule(),config=makeConfig();
 const moved=module.applyCommand(config,{type:"world.move-object",objectId:"npc",x:310,y:386});
 assert.equal(moved.locations.npc.x,310);
 assert.equal(moved.collisionPolicies.find(p=>p.id==="npc").position.x,310);
 assert.deepEqual(module.validate(moved),[]);
});
test("module validates candidate content before publishing it through shared store",()=>{
 const module=createShanhaiWendaoEditorModule(),registry=new GameEditorRegistry();
 registry.register(module);
 const store=new VersionedContentStore();
 const document={envelope:"agentfactory.editor-document/v1",project_id:"shanhai-wendao",module_id:module.id,schema_id:WORLD_CONFIG_SCHEMA,schema_version:"3",revision:1,payload:makeConfig(),provenance:[]};
 store.seed(document,registry);
 const result=applyGameEdit({document,command:{type:"world.paint-tile",row:2,column:2,tile:"P"},registry,store});
 assert.equal(result.ok,true);
 assert.equal(result.document.payload.map[2][2],"P");
 assert.equal(createRuntimeSnapshot(store,{projectId:"shanhai-wendao",moduleId:module.id,schemaId:WORLD_CONFIG_SCHEMA}).revision,2);
});
test("preview adapter validates and loads the committed game-owned payload",()=>{
 const module=createShanhaiWendaoEditorModule(),config=makeConfig(),loaded=[];
 const adapter=module.createPreviewAdapter({loadWorld:(payload,meta)=>loaded.push({payload,meta})});
 adapter.load({payload:config,revision:7});
 assert.equal(loaded[0].meta.revision,7);
 assert.deepEqual(module.validate(loaded[0].payload),[]);
});


test("map resize is a first-class game-editor command and publishes the resized runtime config",()=>{
 const module=createShanhaiWendaoEditorModule(),config=makeConfig();
 const originalWidth=config.width,originalHeight=config.height;
 const resized=module.applyCommand(config,{type:"world.resize",width:1920,height:960,tileSize:48});
 assert.equal(resized.width,1920);
 assert.equal(resized.height,960);
 assert.equal(resized.map[0].length,40);
 assert.deepEqual(module.validate(resized),[]);
 assert.equal(config.width,originalWidth,"the source draft must remain immutable");
 assert.equal(config.height,originalHeight,"the source draft must remain immutable");
});
