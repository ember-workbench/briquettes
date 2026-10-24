const PULL_THRESHOLD_PX = 80;
const DIRECTION_SLOP_PX = 10;

// Only a gesture that begins at the top can become a refresh. Scrolling to the
// top during an existing gesture must never arm it.
export function installPullRefresh(target, { atTop, refresh, feedback, blocked = () => false }) {
  let start = null, distance = 0, busy = false;
  const reset = () => { start = null; distance = 0; if (!busy) feedback(""); };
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
    feedback(distance >= PULL_THRESHOLD_PX ? "Release to refresh" : "Pull to refresh");
  }, { passive: false });
  target.addEventListener("touchcancel", reset, { passive: true });
  target.addEventListener("touchend", async () => {
    const ready = start && distance >= PULL_THRESHOLD_PX;
    reset();
    if (!ready || busy) return;
    busy = true;
    feedback("Refreshing…", true);
    try { await refresh(); feedback(""); }
    catch (error) { feedback("Refresh failed · Pull down to retry. " + error.message); }
    finally { busy = false; }
  }, { passive: true });
}
