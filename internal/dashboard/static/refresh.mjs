const PULL_THRESHOLD_PX = 80;
const DIRECTION_SLOP_PX = 10;
const PULL_RESISTANCE = 0.5;
const MAX_PULL_OFFSET_PX = 120;
const REFRESH_HOLD_OFFSET_PX = 64;

// A nested area reaching its top does not put the surrounding page at its top.
// Let the browser scroll the remaining ancestors before claiming a refresh.
export function atRefreshTop(target, scrollers, page) {
  for (let node = target; node; node = node.parentElement) {
    if (scrollers.includes(node) && node.scrollHeight > node.clientHeight && node.scrollTop > 0) return false;
  }
  return (page?.scrollTop ?? 0) <= 0;
}

// Only a gesture that begins at the top can become a refresh. Scrolling to the
// top during an existing gesture must never arm it.
export function installPullRefresh(target, { atTop, refresh, feedback, pull = () => {}, blocked = () => false }) {
  let start = null, distance = 0, busy = false;
  const reset = () => {
    start = null; distance = 0;
    if (!busy) { feedback(""); pull(0, false); }
  };
  target.addEventListener("touchstart", event => {
    reset();
    if (busy || blocked() || event.touches.length !== 1 || !atTop(event.target)) return;
    start = { x: event.touches[0].clientX, y: event.touches[0].clientY };
  }, { passive: true });
  target.addEventListener("touchmove", event => {
    if (!start) return;
    if (event.touches.length !== 1 || !atTop(event.target)) { reset(); return; }
    const dx = event.touches[0].clientX - start.x;
    const dy = event.touches[0].clientY - start.y;
    if (dy < 0 || Math.abs(dx) > Math.max(DIRECTION_SLOP_PX, dy)) { reset(); return; }
    distance = dy;
    if (distance < DIRECTION_SLOP_PX) return;
    if (event.cancelable) event.preventDefault();
    pull(Math.min(distance * PULL_RESISTANCE, MAX_PULL_OFFSET_PX), true);
    feedback(distance >= PULL_THRESHOLD_PX ? "Release to refresh" : "Pull to refresh");
  }, { passive: false });
  target.addEventListener("touchcancel", reset, { passive: true });
  target.addEventListener("touchend", async () => {
    const ready = start && distance >= PULL_THRESHOLD_PX;
    if (!ready || busy) { reset(); return; }
    start = null; distance = 0;
    busy = true;
    pull(REFRESH_HOLD_OFFSET_PX, false);
    feedback("Refreshing…", true);
    try { await refresh(); feedback(""); }
    catch (error) { feedback("Refresh failed · Pull down to retry. " + error.message); }
    finally { busy = false; pull(0, false); }
  }, { passive: true });
}
