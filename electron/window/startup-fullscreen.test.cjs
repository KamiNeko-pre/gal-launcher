const test = require("node:test");
const assert = require("node:assert/strict");
const {
  DEFAULT_STATE,
  applyRestoreState,
  captureRestoreState,
  startupFullscreenPreference
} = require("./startup-fullscreen.cjs");

// A window stand-in that records what was asked of it.
function fakeWindow(overrides = {}) {
  const calls = [];
  const win = {
    normal: { x: 100, y: 80, width: 1440, height: 900 },
    maximized: false,
    getNormalBounds() { return this.normal; },
    isMaximized() { return this.maximized; },
    setBounds(bounds) { calls.push(["setBounds", bounds]); },
    maximize() { calls.push(["maximize"]); this.maximized = true; },
    ...overrides
  };
  win.calls = calls;
  return win;
}

// FS-01: default off, stored as a launcher preference, never per game.
test("fullscreen at startup is off unless the stored preference says otherwise", () => {
  assert.deepEqual(startupFullscreenPreference(undefined), { fullscreen: false, reason: "default-off" });
  assert.deepEqual(startupFullscreenPreference(null), { fullscreen: false, reason: "default-off" });
  assert.deepEqual(startupFullscreenPreference({}), { fullscreen: false, reason: "preference-off" });
  assert.deepEqual(startupFullscreenPreference({ startFullscreen: false }), { fullscreen: false, reason: "preference-off" });
  assert.deepEqual(startupFullscreenPreference({ startFullscreen: true }), { fullscreen: true, reason: "preference" });
  // A junk value must not enable it.
  assert.equal(startupFullscreenPreference({ startFullscreen: "yes" }).fullscreen, false);
  assert.equal(startupFullscreenPreference({ startFullscreen: 1 }).fullscreen, false);
  assert.equal(DEFAULT_STATE.startFullscreen, false);
});

// FS-02: the real window geometry has to be captured BEFORE fullscreen erases it.
test("leaving fullscreen restores the previous size and position", () => {
  const win = fakeWindow();
  const state = captureRestoreState(win);
  assert.deepEqual(state.restoreBounds, { x: 100, y: 80, width: 1440, height: 900 });
  assert.equal(state.wasMaximized, false);

  const result = applyRestoreState(win, state);
  assert.equal(result.restored, true);
  assert.deepEqual(win.calls[0], ["setBounds", { x: 100, y: 80, width: 1440, height: 900 }]);
});

test("a maximized window stays maximized across a fullscreen round trip", () => {
  const win = fakeWindow({ maximized: true });
  const state = captureRestoreState(win);
  assert.equal(state.wasMaximized, true);
  const result = applyRestoreState(win, state);
  assert.equal(result.maximized, true);
  assert.ok(win.calls.some(([name]) => name === "maximize"));
});

test("a window with no recorded geometry reports honestly instead of pretending", () => {
  const win = fakeWindow({ getNormalBounds: () => null });
  const state = captureRestoreState(win);
  assert.equal(state.restoreBounds, null);
  const result = applyRestoreState(win, state);
  assert.equal(result.restored, false);
  assert.equal(result.maximized, false);
});

test("zero-sized bounds are not restored", () => {
  const win = fakeWindow({ getNormalBounds: () => ({ x: 0, y: 0, width: 0, height: 0 }) });
  const state = captureRestoreState(win);
  assert.equal(state.restoreBounds, null);
  assert.equal(applyRestoreState(win, state).restored, false);
});

test("a window that throws on restore does not take the app down", () => {
  const win = fakeWindow({ setBounds() { throw new Error("window is gone"); } });
  const state = captureRestoreState(fakeWindow());
  const result = applyRestoreState(win, state);
  assert.equal(result.restored, false);
});

test("a missing window is handled by both helpers", () => {
  assert.equal(applyRestoreState(null, { restoreBounds: { width: 100 } }).restored, false);
  assert.deepEqual(captureRestoreState(null), { ...DEFAULT_STATE });
});

// FS-03: an ordinary second launch must not reset the window to fullscreen when
// the preference is off -- it must behave exactly like a fresh install.
test("turning the preference back off restores normal startup behaviour", () => {
  assert.equal(startupFullscreenPreference({ startFullscreen: true }).fullscreen, true);
  assert.equal(startupFullscreenPreference({ startFullscreen: false }).fullscreen, false);
});
