// Both entry pages load this script before they render their content.
(() => {
  const Appearance = Object.freeze({ System: 'system', Light: 'light', Dark: 'dark' });
  const storageKey = 'briquettes.appearance';
  const systemDark = window.matchMedia?.('(prefers-color-scheme: dark)');
  const root = document.documentElement;
  const themeColor = document.querySelector('meta[name="theme-color"]');
  const subscribers = new Set();

  function savedChoice() {
    try {
      const value = window.localStorage.getItem(storageKey);
      if (value === Appearance.Light || value === Appearance.Dark) {
        return value;
      }
    } catch {
      // The browser can block access to storage.
    }
    return Appearance.System;
  }

  let choice = savedChoice();

  function resolvedTheme() {
    if (choice !== Appearance.System) {
      return choice;
    }
    return systemDark?.matches ? Appearance.Dark : Appearance.Light;
  }

  function apply() {
    const theme = resolvedTheme();
    root.dataset.theme = theme;
    root.dataset.appearance = choice;
    root.style.colorScheme = theme;
    if (themeColor) {
      themeColor.content = getComputedStyle(root).getPropertyValue('--bg').trim();
    }
    for (const notify of subscribers) {
      notify();
    }
  }

  function select(value) {
    choice = value;
    try {
      window.localStorage.setItem(storageKey, value);
    } catch {
      // Apply the choice to this document even when it cannot be saved.
    }
    apply();
  }

  window.briquettesAppearance = Object.freeze({
    get state() {
      return {
        systemSelected: choice === Appearance.System,
        nextIsLight: resolvedTheme() === Appearance.Dark,
      };
    },
    useSystem() {
      select(Appearance.System);
    },
    toggle() {
      select(resolvedTheme() === Appearance.Dark ? Appearance.Light : Appearance.Dark);
    },
    subscribe(notify) {
      subscribers.add(notify);
      return () => subscribers.delete(notify);
    },
  });

  systemDark?.addEventListener?.('change', () => {
    if (choice === Appearance.System) {
      apply();
    }
  });
  apply();
})();
