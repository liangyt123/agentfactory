import test from "node:test";
import assert from "node:assert/strict";
import {
  EDITOR_DOCUMENT_ENVELOPE, createEditorDocument,
  validateEditorEnvelope, validateWithGameModule,
  normalizeEditorDocument, cloneEditorDocument
} from "../content-model.mjs";

const rpgModule = {
  id:"qinglan.rpg",
  schemas:[{id:"qinglan.world",version:"2"}],
  validate(payload) {
    return Array.isArray(payload.map) && payload.map.every(row=>typeof row==="string")
      ? [] : ["RPG world map must be an array of strings"];
  }
};
const rtsModule = {
  id:"ironfront.rts",
  schemas:[{id:"ironfront.tech-tree",version:"1"}],
  validate(payload) {
    return Array.isArray(payload.technologies) ? [] : ["RTS technologies must be an array"];
  }
};

test("shell creates and validates an opaque versioned document envelope",()=>{
  const doc=createEditorDocument({projectId:"qinglan",moduleId:rpgModule.id,schemaId:"qinglan.world",schemaVersion:"2",payload:{map:["GG","PP"]}});
  assert.equal(doc.envelope,EDITOR_DOCUMENT_ENVELOPE);
  assert.deepEqual(validateEditorEnvelope(doc),[]);
});

test("game module owns its schema and payload validation",()=>{
  const rpg=createEditorDocument({projectId:"qinglan",moduleId:rpgModule.id,schemaId:"qinglan.world",schemaVersion:"2",payload:{map:["GG"]}});
  const rts=createEditorDocument({projectId:"ironfront",moduleId:rtsModule.id,schemaId:"ironfront.tech-tree",schemaVersion:"1",payload:{technologies:["mining"]}});
  assert.deepEqual(validateWithGameModule(rpg,rpgModule),[]);
  assert.deepEqual(validateWithGameModule(rts,rtsModule),[]);
});

test("shell does not assume RPG concepts and rejects module/schema mismatch",()=>{
  const rts=createEditorDocument({projectId:"ironfront",moduleId:rtsModule.id,schemaId:"ironfront.tech-tree",schemaVersion:"1",payload:{technologies:[]}});
  assert.deepEqual(validateWithGameModule(rts,rpgModule),["找不到匹配的游戏编辑模块或 schema validator"]);
});

test("game validation errors are returned without shell interpreting payload",()=>{
  const doc=createEditorDocument({projectId:"qinglan",moduleId:rpgModule.id,schemaId:"qinglan.world",schemaVersion:"2",payload:{npc:[{id:"npc1"}]}});
  assert.deepEqual(validateWithGameModule(doc,rpgModule),["RPG world map must be an array of strings"]);
});

test("unknown payload fields survive clone and normalization",()=>{
  const payload={map:["GG"],future_feature:{enabled:true,opaque:["x"]}};
  const doc=createEditorDocument({projectId:"qinglan",moduleId:rpgModule.id,schemaId:"qinglan.world",schemaVersion:"2",payload});
  const copied=cloneEditorDocument(doc);
  assert.deepEqual(copied.payload.future_feature,payload.future_feature);
  assert.deepEqual(normalizeEditorDocument(doc).payload.future_feature,payload.future_feature);
  assert.deepEqual(validateWithGameModule(copied,rpgModule),[]);
});

test("envelope rejects invalid revision and missing identifiers",()=>{
  const doc=createEditorDocument({projectId:"",moduleId:"m",schemaId:"s",schemaVersion:"1",payload:{}});
  doc.revision=0;
  const errors=validateEditorEnvelope(doc).join("\n");
  assert.match(errors,/project_id/);
  assert.match(errors,/revision/);
});
