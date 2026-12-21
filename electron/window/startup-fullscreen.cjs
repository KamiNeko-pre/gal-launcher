/**
 * Plan T12 / FS-01..04: the launcher may start fullscreen.
 *
 * The plan is explicit that this is a launcher-machine preference, not a
 * per-game setting, and that it defaults to off. It also requires the previous
 * window geometry to survive a fullscreen round trip, because losing the
 * window size on every F11 would be its own bug.
 */
const DEFAULT_STATE = Object.freeze({
  startFullscreen: false,
  // Remembered so leaving fullscreen restores the user's real window rather
  // than the fullscreen geometry.
  restoreBounds: null,
  wasMaximized: false
});

/**
 * Decides what the window should do at startup, given the stored preference.
 * A fresh install gets the normal window.
 */
function startupFullscreenPreference(stored) {
  if (!stored || typeof stored !== "object") return { fullscreen: false, reason: "default-off" };
  if (stored.startFullscreen === true) return { fullscreen: true, reason: "preference" };
  return { fullscreen: false, reason: "preference-off" };
}

/**
 * Captures the geometry to restore. Called before entering fullscreen, because
 * once the window is fullscreen the real bounds are already gone.
 */
function captureRestoreState(window) {
  if (!window || typeof window.getNormalBounds !== "function") return { ...DEFAULT_STATE };
  const bounds = window.getNormalBounds();
  return {
    startFullscreen: false,
    restoreBounds: bounds && Number.isFinite(bounds.width) && bounds.width > 0
      ? { x: bounds.x, y: bounds.y, width: bounds.width, height: bounds.height }
      : null,
    wasMaximized: typeof window.isMaximized === "function" ? Boolean(window.isMaximized()) : false
  };
}

/**
 * Restores what captureRestoreState recorded. Returns whether anything was
 * actually applied, so the caller can report honestly instead of pretending.
 */
function applyRestoreState(window, state) {
  if (!window) return { restored: false, maximized: false };
  const bounds = state?.restoreBounds;
  let restored = false;
  if (bounds && Number.isFinite(bounds.width) && bounds.width > 0 && typeof window.setBounds === "function") {
    try {
      window.setBounds(bounds);
      restored = true;
    } catch {
      restored = false;
    }
  }
  // A maximized window must not be un-maximized by a bounds restore.
  let maximized = false;
  if (state?.wasMaximized && typeof window.maximize === "function") {
    try {
      window.maximize();
      maximized = true;
    } catch {
      maximized = false;
    }
  }
  return { restored, maximized };
}

module.exports = {
  DEFAULT_STATE,
  applyRestoreState,
  captureRestoreState,
  startupFullscreenPreference
};
