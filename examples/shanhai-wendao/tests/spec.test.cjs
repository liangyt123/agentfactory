const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const root=path.resolve(__dirname,"..");
const spec=JSON.parse(fs.readFileSync(path.join(root,"game-spec.json"),"utf8"));

test("game spec declares a single-player exploration mode and explicit quality gates",()=>{
  assert.equal(spec.game_id,"shanhai-wendao");
  assert.ok(spec.game_modes.includes("single_player_exploration"));
  assert.ok(spec.systems.includes("data-driven multi-objective quest progression"));
  assert.ok(spec.systems.includes("touchscreen controls for movement, interaction, combat and resource actions"));
  assert.ok(spec.systems.includes("stacked inventory with consumables and equipment slots"));
  assert.ok(spec.systems.includes("equipment-derived attack, defense and resource ceilings"));
  assert.ok(spec.systems.includes("experience rewards and cultivation realm breakthroughs"));
  assert.ok(spec.systems.includes("realm-gated active and passive cultivation techniques with spirit-stone learning costs"));
  assert.ok(spec.systems.includes("explicit realm breakthrough ritual at the mountain shrine, separate from experience accumulation"));
  assert.ok(spec.systems.includes("consumable recovery pills"));
  assert.ok(spec.systems.includes("sealed multi-phase final boss encounter with three telegraphed attack patterns and recovery windows"));
  assert.deepEqual(spec.quality_gates.map(g=>g.id),[
    "spec_contract","map_geometry","scene_editor","asset_silhouette_collision","collision_rules","browser_playthrough","state_and_save","visual_layout","source_fidelity_ledger","observable_outcome_comparison"
  ]);
  assert.equal(spec.reference_fidelity.status,"incomplete_transcript_only");
  assert.equal(spec.reference_fidelity.evidence_status.video_frames,"missing");
  assert.equal(spec.reference_fidelity.evidence_ledger,"tutorial-evidence.md");
  assert.equal(spec.reference_fidelity.acceptance_standard,"ACCEPTANCE.md");
  assert.ok(fs.existsSync(path.join(root,"ACCEPTANCE.md")),"final acceptance standard must be versioned with the game");
  const gates=Object.fromEntries(spec.quality_gates.map(g=>[g.id,g]));
  assert.equal(gates.source_fidelity_ledger.execution_status,"partial");
  assert.equal(gates.observable_outcome_comparison.execution_status,"blocked_missing_video_frames");
  assert.ok(spec.reference_fidelity.known_gaps.some(g=>g.id==="eight-direction-sprite-sheet"));
  assert.ok(spec.reference_fidelity.known_gaps.some(g=>g.id==="object-collider-anchor-policy"));
  for(const gate of spec.quality_gates){
    assert.ok(gate.required_checks.length>0,gate.id+" must have executable checks");
    assert.ok(gate.failure_artifact,gate.id+" must define a failure artifact");
  }
});

test("required browser assets and test layers exist",()=>{
  for(const file of ["index.html","style.css","world.js","game.js","chapter-story.mjs","combat-model.mjs","progression.mjs","quest-model.mjs","inventory.mjs","crafting.mjs","techniques.mjs","meditation.mjs","breakthrough.mjs","tests/chapter-story.test.mjs","tests/menu-flow.mjs","tests/breakthrough.test.mjs","tests/meditation.test.mjs","tests/techniques.test.mjs","tests/crafting.test.mjs","tests/combat-model.test.mjs","tests/progression.test.mjs","tests/quest-model.test.mjs","tests/inventory.test.mjs","README.md","tutorial-evidence.md","ACCEPTANCE.md","ASSET-COLLISION.md","assets/seal.svg","assets/character-lineup.png","assets/valley-residents.png","assets/valley-residents-full.png","assets/shanhai-title-screen.png","assets/icons/hud-icons.svg","assets/collision-manifest.json","assets/collision-data.js","scripts/build-colliders.mjs","tests/collider-generator.test.mjs","tests/world.test.cjs","tests/smoke.mjs","editor.html","editor.css","editor.js","editor-model.mjs","editor-model.test.mjs","editor-module.mjs","tests/editor-module.test.mjs","tests/editor-smoke.mjs"]){
    assert.ok(fs.existsSync(path.join(root,file)),file+" must exist");
  }
  const html=fs.readFileSync(path.join(root,"index.html"),"utf8");
  const editor=fs.readFileSync(path.join(root,"editor.html"),"utf8");
  assert.match(html,/editor.html/,"game must expose the scene editor");
  assert.ok(editor.indexOf("world.js")<editor.indexOf("editor.js"),"editor must use the same world runtime contract as the game");
  const productionRequest=fs.readFileSync(path.join(root,"production-request.md"),"utf8");
  assert.match(productionRequest,/exact packed pixel mask/,"production request must preserve image silhouette as the runtime collision source");
  assert.match(productionRequest,/mask_image/,"production request must support per-asset manual collision mattes");
  const collisionData=fs.readFileSync(path.join(root,"assets/collision-data.js"),"utf8");
  assert.match(collisionData,/ShGameCollisionData/,"generated collision data bootstrap must exist");
  assert.ok(html.indexOf("collision-data.js")<html.indexOf("world.js"),"generated masks must load before world collision rules");
  const game=fs.readFileSync(path.join(root,"game.js"),"utf8");
  assert.ok(game.includes('draw:()=>drawObject("moss-rock",o.id') && game.includes("function render()"),"every rock collider must enter the depth-sorted visible renderer");
  assert.ok(game.includes("function startEncounter(enemy)") && game.includes('battle.classList.toggle("hidden",mode!=="combat")'),"combat must start from live exploration state and switch to the visible battle scene");
  assert.ok(!game.includes("window.__GAME_TEST__"),"browser playthroughs must not depend on a test-only game-state interface");
  assert.ok(game.includes("qingluan-warden")&&game.includes("spirit-flare")&&game.includes("guardianQuest"),"the final guardian must be a real quest-gated multi-pattern encounter");
  assert.ok(game.includes("TECHNIQUE_CATALOG")&&game.includes("learnTechnique")&&game.includes("activeTechnique"),"realm-gated techniques must be connected to the live game");
  assert.ok(game.includes("practiceMeditation")&&game.includes("advanceMeditationCooldown"),"active cultivation practice must use the tested meditation model");
  assert.ok(game.includes("performBreakthrough")&&game.includes("breakthroughBtn"),"realm changes must require the explicit shrine breakthrough ritual");
  assert.ok(game.includes('const ritualHint=$("breakthroughStatus")'),"the interface must show the current shrine ritual and breakthrough readiness");
  assert.ok(game.includes("shanhai-wendao-save-v12"),"the current progression and guardian state must use the version 12 save schema");
  const editorModule=fs.readFileSync(path.join(root,"editor-module.mjs"),"utf8");
  assert.ok(editorModule.includes('case "world.resize"'),"map resizing must be available through the AgentFactory editor command contract");
  assert.ok(html.indexOf("world.js")<html.indexOf("game.js"),"world rules must load before the game runtime");
});
