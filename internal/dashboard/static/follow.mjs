import { isAtBottom } from "./state.mjs";

const FOLLOW_DURATION_MS = 240;
const POSITION_TOLERANCE_PX = 1;

// Own programmatic scrolling so its scroll events cannot pause live following.
export function createOutputFollower(state, scroll, {
  requestFrame = requestAnimationFrame,
  cancelFrame = cancelAnimationFrame,
  reducedMotion = () => matchMedia("(prefers-reduced-motion: reduce)").matches,
} = {}) {
  let frame = null, started = null, lastTime = null, from = 0, target = 0, written = null;
  const stop = () => {
    if (frame !== null) cancelFrame(frame);
    frame = null;
    started = null;
    lastTime = null;
  };
  const write = (top) => {
    scroll.scrollTop = top;
    written = scroll.scrollTop;
  };
  function step(time) {
    frame = null;
    if (!state.follow) return;
    if (started === null) started = time;
    lastTime = time;
    const progress = reducedMotion() ? 1 : Math.min((time - started) / FOLLOW_DURATION_MS, 1);
    const eased = 1 - (1 - progress) ** 3;
    write(from + (target - from) * eased);
    if (progress < 1) frame = requestFrame(step);
    else started = null;
  }
  function update({ immediate = false } = {}) {
    if (!state.follow) return;
    const next = Math.max(0, scroll.scrollHeight - scroll.clientHeight);
    if (immediate || reducedMotion()) {
      stop();
      target = next;
      write(next);
      return;
    }
    if (frame !== null) {
      if (target !== next) {
        from = scroll.scrollTop;
        target = next;
        // Keep the pending frame and elapsed time since the last movement.
        // Restarting at zero on every target would stall continuous output.
        started = lastTime;
      }
      return;
    }
    if (Math.abs(next - scroll.scrollTop) <= POSITION_TOLERANCE_PX) return;
    from = scroll.scrollTop;
    target = next;
    started = null;
    lastTime = null;
    frame = requestFrame(step);
  }
  function pause() {
    stop();
    state.follow = false;
    written = null;
  }
  function onScroll() {
    if (isAtBottom(scroll)) {
      stop();
      state.follow = true;
      return;
    }
    if (written !== null && Math.abs(scroll.scrollTop - written) <= POSITION_TOLERANCE_PX) return;
    pause();
  }
  function reset() {
    stop();
    written = null;
  }
  return { update, pause, onScroll, reset };
}
