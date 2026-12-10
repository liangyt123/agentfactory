import test from "node:test";
import assert from "node:assert/strict";
import { acceptQuest, canCompleteQuest, completeQuest, createQuestState, isQuestState, recordQuestObjective, transitionQuest } from "../quest-model.mjs";

const ids=["shrine","spring"];

test("quest state starts locked and validates its declared objectives",()=>{
  const state=createQuestState(ids);
  assert.deepEqual(state,{accepted:false,completed:false,objectives:{shrine:false,spring:false}});
  assert.equal(isQuestState(state,ids),true);
  assert.equal(canCompleteQuest(state,ids),false);
});

test("objectives cannot progress before acceptance",()=>{
  const state=createQuestState(ids);
  assert.equal(recordQuestObjective(state,"shrine",ids),state);
  assert.equal(state.objectives.shrine,false);
});

test("accepted quests record each objective idempotently",()=>{
  const accepted=acceptQuest(createQuestState(ids),ids);
  const one=recordQuestObjective(accepted,"shrine",ids);
  const repeated=recordQuestObjective(one,"shrine",ids);
  assert.deepEqual(one.objectives,{shrine:true,spring:false});
  assert.deepEqual(repeated,one);
  assert.equal(canCompleteQuest(one,ids),false);
  assert.equal(recordQuestObjective(one,"unknown",ids),one);
});

test("a quest completes only after every required objective is recorded",()=>{
  const accepted=acceptQuest(createQuestState(ids),ids);
  const first=recordQuestObjective(accepted,"shrine",ids);
  const ready=recordQuestObjective(first,"spring",ids);
  assert.equal(canCompleteQuest(ready,ids),true);
  const completed=completeQuest(ready,ids);
  assert.equal(completed.completed,true);
  assert.equal(isQuestState(completed,ids),true);
  assert.equal(completeQuest(completed,ids),completed);
});

test("invalid or incomplete quest states cannot be completed",()=>{
  assert.throws(()=>acceptQuest({accepted:false,completed:false,objectives:{}},ids),TypeError);
  assert.throws(()=>createQuestState(["same","same"]),TypeError);
  const accepted=acceptQuest(createQuestState(ids),ids);
  assert.equal(completeQuest(accepted,ids),accepted);
  assert.equal(isQuestState({...accepted,completed:true},ids),false);
});


test("the guardian finale remains locked until the spring afterglow chain is completed",()=>{
  const guardianObjectives=["guardian-defeated"];
  const locked=createQuestState(guardianObjectives);
  assert.equal(locked.accepted,false);
  assert.equal(recordQuestObjective(locked,"guardian-defeated",guardianObjectives),locked);
  const accepted=acceptQuest(locked,guardianObjectives);
  const defeated=recordQuestObjective(accepted,"guardian-defeated",guardianObjectives);
  assert.equal(canCompleteQuest(defeated,guardianObjectives),true);
  const completed=completeQuest(defeated,guardianObjectives);
  assert.equal(completed.completed,true);
  assert.equal(recordQuestObjective(completed,"guardian-defeated",guardianObjectives),completed);
});

test("named quest events reject duplicate, unknown and out-of-order transitions without mutation", () => {
  const locked = createQuestState(ids);
  const before = structuredClone(locked);
  assert.deepEqual(transitionQuest(locked, { type: "RECORD_OBJECTIVE", objectiveId: "shrine" }, ids), {
    accepted: false, state: locked, reason: "duplicate_or_out_of_order"
  });
  assert.deepEqual(locked, before);
  const accepted = transitionQuest(locked, { type: "ACCEPT" }, ids);
  assert.equal(accepted.accepted, true);
  assert.equal(transitionQuest(accepted.state, { type: "ACCEPT" }, ids).reason, "duplicate_or_out_of_order");
  assert.equal(transitionQuest(accepted.state, { type: "RECORD_OBJECTIVE", objectiveId: "missing" }, ids).reason, "unknown_objective");
  assert.equal(transitionQuest(accepted.state, { type: "COMPLETE" }, ids).reason, "duplicate_or_out_of_order");
  assert.equal(transitionQuest(accepted.state, { type: "UNLOCK_ALL" }, ids).reason, "unknown_event");
});

test("quest event sequence is deterministic and completion is idempotent", () => {
  let state = createQuestState(ids);
  state = transitionQuest(state, { type: "ACCEPT" }, ids).state;
  state = transitionQuest(state, { type: "RECORD_OBJECTIVE", objectiveId: "shrine" }, ids).state;
  state = transitionQuest(state, { type: "RECORD_OBJECTIVE", objectiveId: "spring" }, ids).state;
  const completed = transitionQuest(state, { type: "COMPLETE" }, ids);
  assert.equal(completed.accepted, true);
  assert.equal(isQuestState(completed.state, ids), true);
  assert.equal(transitionQuest(completed.state, { type: "COMPLETE" }, ids).reason, "duplicate_or_out_of_order");
});
