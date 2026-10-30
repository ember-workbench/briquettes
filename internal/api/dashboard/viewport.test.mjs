import test from "node:test";
import assert from "node:assert/strict";
import { capturePosition, restorePosition, createReadingPositions, bindDialogViewport } from "./static/viewport.mjs";

test("modal bounds follow the visible viewport when a keyboard opens and Safari pans", () => {
  const listeners = new Map(), values = new Map();
  const viewport = { height: 844, offsetTop: 0, addEventListener: (name, callback) => listeners.set(name, callback) };
  bindDialogViewport(viewport, { setProperty: (name, value) => values.set(name, value) });
  assert.equal(values.get("--dialog-viewport-height"), "844px");
  viewport.height = 350; listeners.get("resize")();
  viewport.offsetTop = 120; listeners.get("scroll")();
  assert.equal(values.get("--dialog-viewport-height"), "350px");
  assert.equal(values.get("--dialog-viewport-top"), "120px");
  bindDialogViewport(undefined, {});
});

test("restoration anchors the visible message after entries above it change height", () => {
  const scroll = { scrollTop: 250, getBoundingClientRect: () => ({ top: 100 }) };
  let precedingHeight = 200;
  const article = { dataset: { outputId: "message" }, getBoundingClientRect: () => ({ top: 100 + precedingHeight - scroll.scrollTop, bottom: 400 + precedingHeight - scroll.scrollTop }) };
  const entries = { children: [article] };
  const position = capturePosition(scroll, entries);
  assert.deepEqual(position, { top: 250, id: "message", offset: -50 });
  precedingHeight = 350; restorePosition(scroll, entries, position); assert.equal(scroll.scrollTop, 400);
  restorePosition(scroll, entries, position); assert.equal(scroll.scrollTop, 400, "layout notifications do not accumulate drift");
  entries.children = []; restorePosition(scroll, entries, position); assert.equal(scroll.scrollTop, 250);
});
test("positions survive a page reload in session storage and separate repositories", () => {
  const values = new Map(), storage = { getItem: key => values.get(key), setItem: (key, value) => values.set(key, value) };
  const first = createReadingPositions(storage);
  first.set("repo", "execution", { follow: false, position: { id: "message", offset: -20, top: 100 } });
  first.set("other", "execution", { follow: true });
  const reloaded = createReadingPositions(storage);
  assert.equal(reloaded.get("repo", "execution").position.id, "message");
  assert.equal(reloaded.get("repo", "execution").follow, false);
  assert.equal(reloaded.get("other", "execution").follow, true);
  for (let i = 0; i < 35; i++) reloaded.set("repo", String(i), { follow: true });
  assert.equal(reloaded.get("repo", "execution").position.id, "message");
  assert.equal(JSON.parse([...values.values()][0]).length, 37);
});
test("unavailable or invalid session storage does not prevent navigation", () => {
  const positions = createReadingPositions({ getItem() { throw Error(); }, setItem() { throw Error(); } });
  positions.set("repo", "execution", { follow: false }); assert.equal(positions.get("repo", "execution").follow, false);
});
