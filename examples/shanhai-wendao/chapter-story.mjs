export const VALLEY_STORY_ARCS=Object.freeze([
  Object.freeze({id:"herbalist",residentId:"resident-liuqing",title:"药香里的异脉",name:"柳青",role:"灵草医师",zone:"西谷药圃",portrait:0}),
  Object.freeze({id:"hunter",residentId:"resident-shenlie",title:"桥下的爪痕",name:"沈猎户",role:"巡山猎户",zone:"竹影溪桥",portrait:1}),
  Object.freeze({id:"courier",residentId:"resident-guxingzhou",title:"东境来书",name:"顾行舟",role:"传信弟子",zone:"东境古道",portrait:2})
]);

export function createChapterStoryProgress(){
  return {
    herbalist:{accepted:false,complete:false,startingHerbs:0},
    hunter:{accepted:false,complete:false,wolfDefeated:false},
    courier:{accepted:false,visitedGate:false,complete:false}
  };
}

export function isChapterStoryProgress(value){
  if(!value||typeof value!=="object")return false;
  const {herbalist,hunter,courier}=value;
  return Boolean(herbalist&&typeof herbalist.accepted==="boolean"&&typeof herbalist.complete==="boolean"&&Number.isInteger(herbalist.startingHerbs)&&herbalist.startingHerbs>=0&&herbalist.startingHerbs<=99&&(!herbalist.complete||herbalist.accepted)&&hunter&&typeof hunter.accepted==="boolean"&&typeof hunter.complete==="boolean"&&typeof hunter.wolfDefeated==="boolean"&&(!hunter.complete||hunter.accepted&&hunter.wolfDefeated)&&(!hunter.accepted||herbalist.complete)&&courier&&typeof courier.accepted==="boolean"&&typeof courier.visitedGate==="boolean"&&typeof courier.complete==="boolean"&&(!courier.accepted||hunter.complete)&&(!courier.visitedGate||courier.accepted)&&(!courier.complete||courier.visitedGate));
}
