import test from "node:test";
import assert from "node:assert/strict";
import {
  GAME_CONTENT_SCHEMA, createGameContent, validateGameContent,
  normalizeGameContent, assertValidGameContent
} from "../content-model.mjs";

test("creates a valid empty versioned project", () => {
  const content = createGameContent({id:"qinglan",name:"青岚谷"});
  assert.equal(content.schema, GAME_CONTENT_SCHEMA);
  assert.deepEqual(validateGameContent(content), []);
});

test("keeps reusable definitions separate from scene instances", () => {
  const content = createGameContent({id:"qinglan",name:"青岚谷"});
  content.definitions.npc.push({id:"npc.mentor",name:"玄清道人",type:"npc"});
  content.scenes.push({id:"scene.valley",name:"青岚谷",instances:[
    {id:"instance.mentor.entry",definition_id:"npc.mentor",transform:{x:300,y:386}}
  ]});
  assert.deepEqual(validateGameContent(content), []);
});

test("reports broken references and invalid transforms with paths", () => {
  const content = createGameContent();
  content.scenes.push({id:"scene.one",name:"One",instances:[
    {id:"instance.one",definition_id:"npc.missing",transform:{x:"bad",y:2}}
  ]});
  const errors = validateGameContent(content).join("\n");
  assert.match(errors,/不存在的定义/);
  assert.match(errors,/transform/);
});

test("rejects duplicate definition IDs and duplicate instance IDs", () => {
  const content = createGameContent();
  content.definitions.item.push({id:"item.potion",name:"Potion"});
  content.definitions.skill.push({id:"item.potion",name:"Duplicate"});
  content.scenes.push({id:"scene.one",name:"One",instances:[
    {id:"instance.same",definition_id:"item.potion",transform:{x:1,y:2}},
    {id:"instance.same",definition_id:"item.potion",transform:{x:3,y:4}}
  ]});
  const errors = validateGameContent(content).join("\n");
  assert.match(errors,/ID 重复/);
  assert.match(errors,/实例 ID 重复/);
});

test("normalization is deterministic and does not mutate input", () => {
  const content = createGameContent();
  content.project.extra = {z:1,a:2};
  const normalized = normalizeGameContent(content);
  assert.deepEqual(Object.keys(normalized),Object.keys(normalized).sort());
  assert.deepEqual(Object.keys(content),["schema","project","definitions","scenes","metadata"]);
  assert.deepEqual(validateGameContent(assertValidGameContent(content)),[]);
});

test("rejects unsupported schema versions", () => {
  const content = createGameContent();
  content.schema = "agentfactory.game-content/v0";
  assert.match(validateGameContent(content)[0],/schema/);
});
