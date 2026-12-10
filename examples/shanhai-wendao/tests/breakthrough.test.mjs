import test from "node:test";
import assert from "node:assert/strict";
import { createStartingInventory, countItem, addItem } from "../inventory.mjs";
import { canAttemptBreakthrough, performBreakthrough } from "../breakthrough.mjs";

function readyInventory() {
  let inventory=createStartingInventory({herbCount:3,pillCount:1});
  inventory=addItem(inventory,"iron-ore",1);
  return inventory;
}
const ready={realm:0,xp:100};

test("breakthrough requires the ritual site, required cultivation, materials and spirit stones",()=>{
 const inventory=readyInventory();
 assert.equal(canAttemptBreakthrough(ready,inventory,30),true);
 assert.equal(performBreakthrough(ready,inventory,30,false).reason,"location");
 assert.equal(performBreakthrough({realm:0,xp:99},inventory,30,true).reason,"experience");
 assert.equal(performBreakthrough(ready,inventory,29,true).reason,"stones");
 assert.equal(performBreakthrough(ready,createStartingInventory(),30,true).reason,"materials");
});

test("successful breakthrough atomically consumes ingredients and advances one realm",()=>{
 const inventory=readyInventory();
 const result=performBreakthrough(ready,inventory,50,true);
 assert.equal(result.ok,true);
 assert.deepEqual(result.progression,{realm:1,xp:0});
 assert.equal(result.spiritStones,20);
 assert.equal(countItem(result.inventory,"spirit-herb"),0);
 assert.equal(countItem(result.inventory,"recovery-pill"),0);
 assert.deepEqual(ready,{realm:0,xp:100});
 assert.equal(countItem(inventory,"spirit-herb"),3,"input inventory must remain unchanged");
});

test("breakthrough failures never mutate inventory or resources",()=>{
 const inventory=readyInventory();
 const before=structuredClone(inventory);
 const result=performBreakthrough(ready,inventory,10,true);
 assert.equal(result.ok,false);
 assert.equal(result.reason,"stones");
 assert.deepEqual(inventory,before);
});
