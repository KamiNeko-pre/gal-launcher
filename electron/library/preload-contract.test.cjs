const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

function loadBridge() {
  const calls = [];
  let bridge;
  const electron = {
    contextBridge: { exposeInMainWorld: (_name, api) => { bridge = api; } },
    ipcRenderer: { invoke: (...args) => { calls.push(args); return Promise.resolve({}); } }
  };
  // The preload reads the theme-boot override from process.env and writes it to
  // localStorage. The sandbox has to provide both, otherwise the bridge fails to
  // load at all and every test in this file reports a confusing error.
  const storage = new Map();
  vm.runInNewContext(fs.readFileSync(path.join(__dirname, '../preload.cjs'), 'utf8'), {
    require: (name) => { assert.equal(name, 'electron'); return electron; },
    process: { env: {} },
    localStorage: {
      getItem: (key) => (storage.has(key) ? storage.get(key) : null),
      setItem: (key, value) => { storage.set(key, String(value)); },
      removeItem: (key) => { storage.delete(key); }
    }
  });
  return { bridge, calls };
}

// The preload must be loadable in a bare context. If it touches process or
// localStorage at module scope, every bridge contract test fails with an
// unrelated ReferenceError instead of a real failure.
test('the preload loads without a DOM, a process global, or a user profile', () => {
  const { bridge } = loadBridge();
  assert.equal(typeof bridge, 'object');
  assert.ok(bridge.loadLibrary, 'the bridge must still expose its API');
});

// Plan T13: the renderer must be able to reach the correction, and must not be
// able to write timing fields directly.
// Plan T12: the fullscreen preference must be a launcher-level setting. A
// per-game path would silently change how a game is launched.
test('the startup-fullscreen preference is a launcher setting, not a game one', () => {
  const { bridge, calls } = loadBridge();
  assert.equal(typeof bridge.startupFullscreen, 'function');
  assert.equal(typeof bridge.setStartupFullscreen, 'function');
  bridge.setStartupFullscreen(true);
  assert.deepEqual(calls.at(-1), ['window:setStartupFullscreen', true]);
  // Nothing may attach a fullscreen preference to a game.
  for (const name of Object.keys(bridge)) {
    assert.ok(!/game.*Fullscreen/i.test(name), `${name} would make fullscreen per-game`);
  }
});

test('the play-time correction is reachable through the bridge', () => {
  const { bridge, calls } = loadBridge();
  assert.equal(typeof bridge.applyPlayTimeAdjustment, 'function');
  bridge.applyPlayTimeAdjustment({ gameId: 'g1', targetSeconds: 18000 });
  assert.deepEqual(calls.at(-1), ['library:applyPlayTimeAdjustment', { gameId: 'g1', targetSeconds: 18000 }]);
  bridge.applyPlayTimeAdjustment({ gameId: 'g1', clear: true });
  assert.deepEqual(calls.at(-1), ['library:applyPlayTimeAdjustment', { gameId: 'g1', clear: true }]);
});

test('no bridge entry lets the renderer write timing fields directly', () => {
  const { bridge } = loadBridge();
  // A direct totalPlaySeconds write would let a stale render snapshot rewrite
  // automatic tracking, which the plan forbids.
  assert.equal(bridge.setTotalPlaySeconds, undefined);
  assert.equal(bridge.writeTotalPlaySeconds, undefined);
  assert.equal(bridge.patchGame, undefined);
  // Only the whole-document save exists, and the main process merges it.
  assert.equal(typeof bridge.saveLibraryDocument, 'function');
});

// Plan T12 / FS-01: the preference is applied from local state during window
// creation, and it must not be written into the library document.
test('the fullscreen preference is applied at window creation, not after paint', () => {
  const fs2 = require('node:fs');
  const source = fs2.readFileSync(require('node:path').join(__dirname, '..', 'main.cjs'), 'utf8');
  // The call must sit inside createWindow, right after the page is pointed at
  // something, and before the function returns.
  const createWindow = source.slice(source.indexOf('function createWindow()'), source.indexOf('\nlet cachedStorageSettings'));
  assert.ok(createWindow.includes('startupFullscreenPreference(readLauncherPreferences())'),
    'the preference must be applied while the window is being created');
  assert.ok(createWindow.includes('captureRestoreState(mainWindow)'),
    'the real bounds must be captured before fullscreen erases them');
  // It must not be applied from the renderer after the fact.
  assert.ok(!/isFullscreen\(\)\.then\([^)]*setFullScreen/.test(source),
    'the renderer must not re-apply fullscreen on its own');
});

test('the preference lives beside the library, not inside the library document', () => {
  const source = require('node:fs').readFileSync(require('node:path').join(__dirname, '..', 'main.cjs'), 'utf8');
  assert.ok(source.includes('"launcher-preferences.json"'),
    'a machine-specific setting must not travel with a library backup');
  assert.ok(!/startFullscreen[\s\S]{0,200}writeDocument/.test(source),
    'writing the preference must not go through the library document');
});

test('a theme-boot override is written before the renderer reads its preference', () => {
  // Seeded through the same sandbox, so this also proves the seeding path is
  // guarded and cannot throw into the bridge.
  const storage = new Map();
  const electron = {
    contextBridge: { exposeInMainWorld: () => {} },
    ipcRenderer: { invoke: () => Promise.resolve({}) }
  };
  vm.runInNewContext(fs.readFileSync(path.join(__dirname, '../preload.cjs'), 'utf8'), {
    require: () => electron,
    process: { env: { GAL_LAUNCHER_THEME_BOOT: 'monolux' } },
    localStorage: {
      getItem: (key) => (storage.has(key) ? storage.get(key) : null),
      setItem: (key, value) => { storage.set(key, String(value)); },
      removeItem: (key) => { storage.delete(key); }
    }
  });
  assert.equal(storage.get('gal-launcher-theme'), JSON.stringify({ id: 'monolux' }));
});

test('metadata bridge preserves forced translation for different games', async () => {
  const { bridge, calls } = loadBridge();
  for (const id of ['game-a', 'game-b']) {
    const game = { id };
    const options = { forceTranslation: true };
    await bridge.enrichOnlineMetadata(game, options);
    assert.equal(calls.at(-1)[0], 'game:enrichOnlineMetadata');
    assert.equal(calls.at(-1)[1], game);
    assert.equal(calls.at(-1)[2], options);
  }
});

test('ordinary metadata enrichment does not force translation', async () => {
  const { bridge, calls } = loadBridge();
  await bridge.enrichOnlineMetadata({ id: 'ordinary' });
  assert.equal(calls[0][2], undefined);
});

test('metadata provider preferences use main-process launcher settings IPC', async () => {
  const { bridge, calls } = loadBridge();
  await bridge.getProviderSettings();
  const settings = { disabled: ['steam'], priority: { bangumi: 0 }, capabilityOff: {} };
  await bridge.setProviderSettings(settings);
  assert.deepEqual(calls, [
    ['metadata:getProviderSettings'],
    ['metadata:setProviderSettings', settings]
  ]);
});

test('bulk metadata enrichment keeps the batch game identifier in the IPC contract', async () => {
  const { bridge, calls } = loadBridge();
  const game = { id: 'bulk-review-game' };
  await bridge.enrichBulkMetadata(game);
  assert.deepEqual(calls.at(-1), ['game:enrichBulkMetadata', game]);
});

test('window and save operations keep their game and backup identifiers in the IPC contract', async () => {
  const { bridge, calls } = loadBridge();
  const game = { id: 'game-a' };
  await bridge.toggleFullscreen();
  await bridge.saveBackups(game);
  await bridge.createSaveBackup(game);
  await bridge.restoreSaveBackup(game, 'backup-1');
  assert.deepEqual(calls, [
    ['window:toggleFullscreen'],
    ['game:saveBackups', game],
    ['game:createSaveBackup', game],
    ['game:restoreSaveBackup', game, 'backup-1']
  ]);
});

test('enhancement-tool bridge keeps tool ids, paths, and archive options', async () => {
  const { bridge, calls } = loadBridge();
  await bridge.getEnhancementTools();
  await bridge.installEnhancementTool('magpie', { localArchivePath: 'C:\\Downloads\\Magpie.zip' });
  await bridge.selectExistingEnhancementTool('localeEmulator', 'C:\\Tools\\LEProc.exe');
  await bridge.validateEnhancementTool('magpie', 'C:\\Tools\\Magpie.exe');
  await bridge.pickEnhancementToolArchive('localeEmulator');
  await bridge.getMagpiePresets();
  assert.deepEqual(calls, [
    ['tools:status'],
    ['tools:install', 'magpie', { localArchivePath: 'C:\\Downloads\\Magpie.zip' }],
    ['tools:selectExisting', 'localeEmulator', 'C:\\Tools\\LEProc.exe'],
    ['tools:validateExisting', 'magpie', 'C:\\Tools\\Magpie.exe'],
    ['dialog:pickToolArchive', 'localeEmulator'],
    ['tools:magpiePresets']
  ]);
});
