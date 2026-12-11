import test from 'node:test';
import assert from 'node:assert/strict';
import {createStreamRegion,moveStreamPlayer} from '../stream-region.mjs';

test('stream region keeps independent, bounded movement with a ford',()=>{
  const start=createStreamRegion();
  assert.deepEqual(moveStreamPlayer(start,0,0,1),start);
  assert.equal(moveStreamPlayer({x:375,y:250},1,0,.1).x,375,'stream blocks crossing away from ford');
  assert.ok(moveStreamPlayer({x:375,y:320},1,0,.1).x>380,'ford permits crossing');
  assert.equal(moveStreamPlayer({x:860,y:400},1,0,1).x,865);
  assert.deepEqual(start,{x:125,y:385,visitedStele:false},'movement does not mutate source state');
});

test('diagonal movement uses the same speed as cardinal movement',()=>{
  const start=createStreamRegion(), straight=moveStreamPlayer(start,1,0,.1), diagonal=moveStreamPlayer(start,1,1,.1);
  assert.ok(Math.abs(Math.hypot(straight.x-start.x,straight.y-start.y)-Math.hypot(diagonal.x-start.x,diagonal.y-start.y))<1e-8);
});
