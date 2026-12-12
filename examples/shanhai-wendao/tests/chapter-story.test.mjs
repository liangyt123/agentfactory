import test from "node:test";
import assert from "node:assert/strict";
import {VALLEY_STORY_ARCS,createChapterStoryProgress,isChapterStoryProgress} from "../chapter-story.mjs";

test("chapter starts with a valid three-resident story chain",()=>{
 const progress=createChapterStoryProgress();
 assert.equal(VALLEY_STORY_ARCS.length,3);
 assert.equal(new Set(VALLEY_STORY_ARCS.map(arc=>arc.residentId)).size,3);
 assert.equal(new Set(VALLEY_STORY_ARCS.map(arc=>arc.portrait)).size,3);
 assert.equal(isChapterStoryProgress(progress),true);
});

test("personal story completions require their real acceptance and unlock sequence",()=>{
 const progress=createChapterStoryProgress();
 progress.hunter.complete=true;
 assert.equal(isChapterStoryProgress(progress),false);
 const next=createChapterStoryProgress();
 next.herbalist.accepted=true;next.herbalist.complete=true;
 next.hunter.accepted=true;next.hunter.wolfDefeated=true;next.hunter.complete=true;
 next.courier.accepted=true;next.courier.visitedGate=true;next.courier.complete=true;
 assert.equal(isChapterStoryProgress(next),true);
 next.courier.visitedGate=false;
 assert.equal(isChapterStoryProgress(next),false);
});
