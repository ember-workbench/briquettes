import test from "node:test";
import assert from "node:assert/strict";
import { installPullRefresh } from "./static/refresh.mjs";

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
