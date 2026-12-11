import test from 'node:test';
import assert from 'node:assert/strict';
import {createStreamRegion,moveStreamPlayer} from '../stream-region.mjs';

test('stream region keeps independent, bounded movement with a ford',()=>{
  const start=createStreamRegion();
  assert.deepEqual(moveStreamPlayer(start,0,0,1),start);
  assert.equal(moveStreamPlayer({x:375,y:250},1,0,.1).x,375,'stream blocks crossing away from ford');
  assert.ok(moveStreamPlayer({x:375,y:320},1,0,.1).x>380,'ford permits crossing');
  assert.equal(moveStreamPlayer({x:860,y:400},1,0,1).x,865);
  assert.deepEqual(start,createStreamRegion(),'movement does not mutate source state');
});

test('diagonal movement uses the same speed as cardinal movement',()=>{
  const start=createStreamRegion(), straight=moveStreamPlayer(start,1,0,.1), diagonal=moveStreamPlayer(start,1,1,.1);
  assert.ok(Math.abs(Math.hypot(straight.x-start.x,straight.y-start.y)-Math.hypot(diagonal.x-start.x,diagonal.y-start.y))<1e-8);
});

import {movementFacing,movementFrame} from '../movement-animation.mjs';
test('direction and stride advance at human-readable cadence only while moving',()=>{
  assert.equal(movementFacing(1,-1),'up-right');
  assert.equal(movementFacing(0,0,'left'),'left');
  assert.equal(movementFrame('right',true,.01),movementFrame('right',true,.19));
  assert.notEqual(movementFrame('right',true,.19),movementFrame('right',true,.21));
  assert.equal(movementFrame('right',false,3.5),movementFrame('right',false,0));
  const moving=moveStreamPlayer(createStreamRegion(),1,0,.25);
  assert.equal(moving.facing,'right');assert.equal(moving.moving,true);assert.equal(moving.walk,.25);
  const stopped=moveStreamPlayer(moving,0,0,.2);assert.equal(stopped.moving,false);assert.equal(stopped.walk,moving.walk);
});
