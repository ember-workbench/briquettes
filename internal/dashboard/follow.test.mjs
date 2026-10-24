import test from 'node:test';
import assert from 'node:assert/strict';
import {createOutputFollower} from './static/follow.mjs';

function fixture(reduced=false){
 const state={follow:true};
 const scroll={scrollTop:100,scrollHeight:400,clientHeight:300};
 const frames=new Map();let id=0;
 const follower=createOutputFollower(state,scroll,{requestFrame:fn=>{frames.set(++id,fn);return id;},cancelFrame:id=>frames.delete(id),reducedMotion:()=>reduced});
 const tick=time=>{const pending=[...frames.values()];frames.clear();for(const fn of pending)fn(time);};
 return {state,scroll,frames,follower,tick};
}
test('new output eases to latest while programmatic scroll events preserve following',()=>{
 const {state,scroll,follower,tick}=fixture();scroll.scrollHeight=600;follower.update();
 assert.equal(scroll.scrollTop,100);
 tick(0);tick(100);
 assert(scroll.scrollTop>100 && scroll.scrollTop<300);
 follower.onScroll();assert.equal(state.follow,true);
 tick(300);assert.equal(scroll.scrollTop,300);
 follower.onScroll();assert.equal(state.follow,true);
});
test('user scrolling upward cancels animation and further output stays paused',()=>{
 const {state,scroll,frames,follower,tick}=fixture();scroll.scrollHeight=600;follower.update();tick(0);tick(100);
 scroll.scrollTop=50;follower.onScroll();
 assert.equal(state.follow,false);assert.equal(frames.size,0);
 scroll.scrollHeight=800;follower.update();tick(400);assert.equal(scroll.scrollTop,50);
});
test('explicit pause and selection reset cancel pending scrolling',()=>{
 const {state,scroll,frames,follower,tick}=fixture();scroll.scrollHeight=600;follower.update();follower.pause();
 assert.equal(state.follow,false);assert.equal(frames.size,0);tick(300);assert.equal(scroll.scrollTop,100);
 state.follow=true;follower.update();follower.reset();assert.equal(frames.size,0);
});
test('retargeting growing output completes at the newest position',()=>{
 const {scroll,follower,tick,frames}=fixture();scroll.scrollHeight=600;follower.update();tick(0);tick(100);
 const position=scroll.scrollTop;scroll.scrollHeight=800;follower.update();assert.equal(scroll.scrollTop,position);
 tick(110);tick(400);assert.equal(scroll.scrollTop,500);assert.equal(frames.size,0);
});
test('reduced motion and initial positioning skip animation',()=>{
 for(const reduced of [false,true]){
 const {scroll,follower,frames}=fixture(reduced);scroll.scrollHeight=600;follower.update({immediate:!reduced});
 assert.equal(scroll.scrollTop,300);assert.equal(frames.size,0);
 }
});
test('scrolling back to bottom resumes following',()=>{
 const {state,scroll,follower}=fixture();follower.pause();scroll.scrollTop=100;follower.onScroll();assert.equal(state.follow,true);
});
test('continuous frame-by-frame output still makes scroll progress',()=>{
 const {scroll,follower,tick}=fixture();
 for(let i=0;i<120;i++){
   scroll.scrollHeight+=20;follower.update();tick(i*16);
 }
 assert(scroll.scrollTop>2000,'following advances while output continues arriving');
 tick(2300);assert.equal(scroll.scrollTop,2500);
});
test('retargeting before a new animation starts does not reuse an old timestamp',()=>{
 const {scroll,follower,tick}=fixture();scroll.scrollHeight=600;follower.update();tick(0);tick(300);
 scroll.scrollHeight=800;follower.update();scroll.scrollHeight=1000;follower.update();
 tick(10000);assert.equal(scroll.scrollTop,300,'new animation starts from the current position');
 tick(10300);assert.equal(scroll.scrollTop,700);
});
test('manually reaching latest cancels an older pending animation',()=>{
 const {state,scroll,follower,tick,frames}=fixture();scroll.scrollHeight=800;follower.update();tick(0);tick(100);
 scroll.scrollTop=500;follower.onScroll();assert.equal(state.follow,true);assert.equal(frames.size,0);
 tick(150);assert.equal(scroll.scrollTop,500,'pending animation cannot pull the reader upward again');
});
