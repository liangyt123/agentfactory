// Shared sprite-sheet selection for the valley and connected region.
export const SPRITE_DIRECTIONS=Object.freeze({down:0,'down-right':1,right:2,'up-right':3,up:4,'up-left':5,left:6,'down-left':7});
export function movementFacing(dx,dy,previous='down') {
  if(!Number.isFinite(dx)||!Number.isFinite(dy)||(!dx&&!dy))return previous;
  const sector=Math.round(Math.atan2(dy,dx)/(Math.PI/4));
  return ['right','down-right','down','down-left','left','up-left','up','up-right'][((sector%8)+8)%8];
}
export function movementFrame(facing,moving,walkSeconds) {
  const direction=SPRITE_DIRECTIONS[facing]??0;
  const phase=moving&&Number.isFinite(walkSeconds)?Math.floor(Math.max(0,walkSeconds)*5)%2:0;
  return direction*2+phase;
}
