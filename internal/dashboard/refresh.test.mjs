import test from "node:test";
import assert from "node:assert/strict";
import { installPullRefresh, atRefreshTop } from "./static/refresh.mjs";

function fixture(refresh = async () => {}) {
  const listeners = {}, feedback = [];
  let top = true, calls = 0;
  installPullRefresh({ addEventListener: (name, fn) => listeners[name] = fn }, {
    atTop: () => top,
    refresh: async () => { calls++; await refresh(); },
    feedback: (...args) => feedback.push(args),
  });
  const touch = (x, y) => ({ target: {}, touches: [{ clientX: x, clientY: y }], cancelable: true, preventDefault() { this.prevented = true; } });
  const begin = () => listeners.touchstart(touch(0, 0));
  const move = (x, y) => { const event = touch(x, y); listeners.touchmove(event); return event; };
  return { listeners, feedback, begin, move, end: () => listeners.touchend(), setTop: value => top = value, calls: () => calls };
}
test("pull requires a deliberate downward gesture beginning at the top", async () => {
  const f = fixture();
  f.setTop(false); f.begin(); f.setTop(true); f.move(0, 100); await f.end();
  assert.equal(f.calls(), 0, "scrolling to top during a gesture does not arm refresh");
  f.begin(); f.move(0, 40); assert.deepEqual(f.feedback.at(-1), ["Pull to refresh"]); await f.end();
  assert.equal(f.calls(), 0);
  f.begin(); f.move(100, 30); f.move(0, 100); await f.end(); assert.equal(f.calls(), 0);
  f.begin(); f.move(0, -20); f.move(0, 100); await f.end(); assert.equal(f.calls(), 0);
  f.begin(); assert.equal(f.move(0, 90).prevented, true);
  assert.deepEqual(f.feedback.at(-1), ["Release to refresh"]);
  await f.end(); assert.equal(f.calls(), 1); assert.deepEqual(f.feedback.at(-1), [""]);
});
test("loading suppresses overlapping gestures, failures clear loading and allow retry", async () => {
  let reject;
  const f = fixture(() => new Promise((_resolve, fail) => reject = fail));
  f.begin(); f.move(0, 100); const pending = f.end();
  assert.deepEqual(f.feedback.at(-1), ["Refreshing…", true]);
  f.begin(); f.move(0, 100); await f.end(); assert.equal(f.calls(), 1);
  reject(new Error("Unavailable")); await pending;
  assert.match(f.feedback.at(-1)[0], /Refresh failed.*retry.*Unavailable/);
  assert.equal(f.feedback.at(-1)[1], undefined);
  f.begin(); f.move(0, 100); const retry = f.end(); assert.equal(f.calls(), 2);
  reject(new Error("Unavailable")); await retry;
});
test("multitouch and cancellation do not refresh", async () => {
  const f = fixture(); f.begin(); f.move(0, 100); f.listeners.touchcancel(); await f.end();
  f.begin(); f.listeners.touchmove({ touches: [] }); await f.end(); assert.equal(f.calls(), 0);
});

test("pull reveals a resisted gap, holds it during refresh, and closes it afterward", async () => {
  const listeners = {}, positions = [];
  let complete;
  installPullRefresh({ addEventListener: (name, fn) => listeners[name] = fn }, {
    atTop: () => true,
    feedback() {},
    pull: (offset, dragging) => positions.push({ offset, dragging }),
    refresh: () => new Promise(resolve => complete = resolve),
  });
  const touch = y => ({ target: {}, touches: [{ clientX: 0, clientY: y }], cancelable: true, preventDefault() {} });
  listeners.touchstart(touch(0));
  listeners.touchmove(touch(40));
  assert.deepEqual(positions.at(-1), { offset: 20, dragging: true });
  listeners.touchcancel();
  assert.deepEqual(positions.at(-1), { offset: 0, dragging: false });
  listeners.touchstart(touch(0));
  listeners.touchmove(touch(400));
  assert.deepEqual(positions.at(-1), { offset: 120, dragging: true }, "overscroll is bounded");
  const pending = listeners.touchend();
  assert.deepEqual(positions.at(-1), { offset: 64, dragging: false });
  listeners.touchstart(touch(0));
  assert.deepEqual(positions.at(-1), { offset: 64, dragging: false }, "another touch does not collapse the loading gap");
  complete(); await pending;
  assert.deepEqual(positions.at(-1), { offset: 0, dragging: false });
});

test("failed refresh closes the gap and keeps retry feedback", async () => {
  const listeners = {}, offsets = [], messages = [];
  installPullRefresh({ addEventListener: (name, fn) => listeners[name] = fn }, {
    atTop: () => true,
    feedback: message => messages.push(message),
    pull: offset => offsets.push(offset),
    refresh: async () => { throw new Error("Offline"); },
  });
  const touch = y => ({ target: {}, touches: [{ clientX: 0, clientY: y }], cancelable: true, preventDefault() {} });
  listeners.touchstart(touch(0)); listeners.touchmove(touch(100)); await listeners.touchend();
  assert.equal(offsets.at(-1), 0);
  assert.match(messages.at(-1), /Refresh failed.*retry.*Offline/);
});

test('pull refresh requires the outer page and every enclosing scroller to be at top',()=>{
 const terminal={scrollTop:0,scrollHeight:900,clientHeight:300,parentElement:null};
 const main={scrollTop:0,scrollHeight:1000,clientHeight:600,parentElement:null};
 const target={parentElement:terminal};terminal.parentElement=main;
 const page={scrollTop:250};
 assert.equal(atRefreshTop(target,[terminal,main],page),false,'page can scroll upward when terminal is already at top');
 page.scrollTop=0;assert.equal(atRefreshTop(target,[terminal,main],page),true);
 main.scrollTop=20;assert.equal(atRefreshTop(target,[terminal,main],page),false);
 main.scrollTop=0;terminal.scrollTop=10;assert.equal(atRefreshTop(target,[terminal,main],page),false);
 terminal.scrollTop=0;assert.equal(atRefreshTop(target,[terminal,main],page),true);
});
