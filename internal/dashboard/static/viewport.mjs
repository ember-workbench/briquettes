// Keep a message anchored even when earlier entries change height or leave the window.
export function capturePosition(scroll, entries) {
  const top = scroll.getBoundingClientRect().top;
  const articles = [...entries.children].filter(node => node.dataset.outputId);
  const anchor = articles.find(node => node.getBoundingClientRect().bottom > top);
  return {
    top: scroll.scrollTop,
    id: anchor?.dataset.outputId,
    offset: anchor ? anchor.getBoundingClientRect().top - top : 0,
  };
}
export function restorePosition(scroll, entries, position) {
  if (!position) return;
  const anchor = [...entries.children].find(node => node.dataset.outputId === position.id);
  scroll.scrollTop = anchor
    ? scroll.scrollTop + anchor.getBoundingClientRect().top - scroll.getBoundingClientRect().top - position.offset
    : position.top;
}

const STORAGE_KEY = "briquettes:reading-positions";

// iOS's layout viewport does not shrink with the keyboard. Keep modal bounds
// inside the visible viewport as Safari pans to the focused field.
export function bindDialogViewport(viewport, style) {
  if (!viewport) return;
  const update = () => {
    style.setProperty("--dialog-viewport-height", `${viewport.height}px`);
    style.setProperty("--dialog-viewport-top", `${viewport.offsetTop}px`);
  };
  viewport.addEventListener("resize", update);
  viewport.addEventListener("scroll", update);
  update();
  // Listeners share the page's lifetime.
}
export function createReadingPositions(storage) {
  let positions = new Map();
  try { positions = new Map(JSON.parse(storage?.getItem(STORAGE_KEY) || "[]")); } catch {}
  return {
    get(repository, job) { return positions.get(JSON.stringify([repository, job])); },
    set(repository, job, value) {
      if (!job) return;
      const key = JSON.stringify([repository, job]);
      positions.delete(key);
      positions.set(key, value);
      try { storage?.setItem(STORAGE_KEY, JSON.stringify([...positions])); } catch {}
    },
  };
}
