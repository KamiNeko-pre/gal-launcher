const { contextBridge, ipcRenderer } = require("electron");

// Verification hook for theme acceptance: lets the harness pin a theme before
// the app reads its saved preference, without touching the user's real profile.
const bootTheme = process.env.GAL_LAUNCHER_THEME_BOOT;
if (bootTheme) {
  try {
    localStorage.setItem("gal-launcher-theme", JSON.stringify({ id: bootTheme }));
  } catch {
    // A locked profile just keeps whatever the user last chose.
  }
}

contextBridge.exposeInMainWorld("galLauncher", {
  retrySessionSave: sessionId => ipcRenderer.invoke("game:retrySessionSave", sessionId),
  onSessionSaveFailed: callback => {
    const listener = (_event, payload) => callback(payload);
    ipcRenderer.on("game:sessionSaveFailed", listener);
    return () => ipcRenderer.removeListener("game:sessionSaveFailed", listener);
  },
  loadLibrary: () => ipcRenderer.invoke("library:load"),
  saveLibrary: (games) => ipcRenderer.invoke("library:save", games),
  loadLibraryDocument: () => ipcRenderer.invoke("library:loadDocument"),
  getLibraryStatus: () => ipcRenderer.invoke("library:status"),
  saveCollectionPreferences: (preferences) => ipcRenderer.invoke("library:saveCollectionPreferences", preferences),
  saveLibraryDocument: (document) => ipcRenderer.invoke("library:saveDocument", document),
  recentlyRemoved: () => ipcRenderer.invoke("library:recentlyRemoved"),
  removeGames: (ids, document) => ipcRenderer.invoke("library:removeGames", { ids, document }),
  restoreGames: (ids) => ipcRenderer.invoke("library:restoreGames", ids),
  // Plan T13: the renderer sends a target total; the main process computes the
  // difference. The renderer must never compute the offset itself.
  applyPlayTimeAdjustment: (payload) => ipcRenderer.invoke("library:applyPlayTimeAdjustment", payload),
  scanLaunchCandidates: async (rootPath, options) => {
    const result = await ipcRenderer.invoke("library:scanLaunchCandidates", rootPath, options);
    if (result?.cancelled === true) throw Object.assign(new Error("扫描已停止"), { code: "cancelled" });
    return result;
  },
  cancelLaunchScan: () => ipcRenderer.invoke("library:cancelLaunchScan"),
  onLaunchScanProgress: (callback) => {
    const listener = (_event, payload) => callback(payload);
    ipcRenderer.on("library:scanProgress", listener);
    return () => ipcRenderer.removeListener("library:scanProgress", listener);
  },
  pickLaunchFile: (defaultPath) => ipcRenderer.invoke("dialog:pickLaunchFile", defaultPath),
  pickIsoFile: () => ipcRenderer.invoke("dialog:pickIsoFile"),
  getLaunchIconMetadata: (filePath) => ipcRenderer.invoke("launch:getIconMetadata", filePath),
  getEnhancementTools: () => ipcRenderer.invoke("tools:status"),
  installEnhancementTool: (toolId, options) => ipcRenderer.invoke("tools:install", toolId, options),
  selectExistingEnhancementTool: (toolId, executablePath) => ipcRenderer.invoke("tools:selectExisting", toolId, executablePath),
  validateEnhancementTool: (toolId, executablePath) => ipcRenderer.invoke("tools:validateExisting", toolId, executablePath),
  pickEnhancementToolArchive: (toolId) => ipcRenderer.invoke("dialog:pickToolArchive", toolId),
  getMagpiePresets: () => ipcRenderer.invoke("tools:magpiePresets"),
  onEnhancementToolProgress: (callback) => {
    const listener = (_event, payload) => callback(payload);
    ipcRenderer.on("tools:progress", listener);
    return () => ipcRenderer.removeListener("tools:progress", listener);
  },
  exportLibrary: (games) => ipcRenderer.invoke("library:export", games),
  importLibrary: () => ipcRenderer.invoke("library:import"),
  pickImage: () => ipcRenderer.invoke("dialog:pickImage"),
  pickFolder: () => ipcRenderer.invoke("dialog:pickFolder"),
  mountIso: (imagePath, purpose) => ipcRenderer.invoke("iso:mount", imagePath, purpose),
  releaseIso: (leaseId) => ipcRenderer.invoke("iso:release", leaseId),
  onIsoReleasePending: (callback) => {
    const listener = (_event, payload) => callback(payload);
    ipcRenderer.on("iso:releasePending", listener);
    return () => ipcRenderer.removeListener("iso:releasePending", listener);
  },
  getCacheStats: () => ipcRenderer.invoke("cache:getStats"),
  setCacheInUsePaths: (paths) => ipcRenderer.invoke("cache:setInUse", paths),
  setCacheLimit: (limitBytes) => ipcRenderer.invoke("cache:setLimit", limitBytes),
  cleanCache: (limitBytes) => ipcRenderer.invoke("cache:clean", limitBytes),
  pickCacheFolder: () => ipcRenderer.invoke("dialog:pickCacheFolder"),
  migrateCache: (targetRoot) => ipcRenderer.invoke("cache:migrate", targetRoot),
  toggleFullscreen: () => ipcRenderer.invoke("window:toggleFullscreen"),
  isFullscreen: () => ipcRenderer.invoke("window:isFullscreen"),
  // Plan T12: a launcher-machine preference, read locally and applied before the
  // window is shown, so nothing has to go over the network first.
  startupFullscreen: () => ipcRenderer.invoke("window:startupFullscreen"),
  setStartupFullscreen: (enabled) => ipcRenderer.invoke("window:setStartupFullscreen", enabled),
  onFullscreenChanged: (callback) => {
    const listener = (_event, value) => callback(Boolean(value));
    ipcRenderer.on("window:fullscreenChanged", listener);
    return () => ipcRenderer.removeListener("window:fullscreenChanged", listener);
  },
  saveBackups: (game) => ipcRenderer.invoke("game:saveBackups", game),
  createSaveBackup: (game) => ipcRenderer.invoke("game:createSaveBackup", game),
  restoreSaveBackup: (game, backupId) => ipcRenderer.invoke("game:restoreSaveBackup", game, backupId),
  openPath: (targetPath) => ipcRenderer.invoke("shell:openPath", targetPath),
  rescanMetadata: (game) => ipcRenderer.invoke("game:rescanMetadata", game),
  getProviderSettings: () => ipcRenderer.invoke("metadata:getProviderSettings"),
  setProviderSettings: (settings) => ipcRenderer.invoke("metadata:setProviderSettings", settings),
  enrichOnlineMetadata: (game, options) => ipcRenderer.invoke("game:enrichOnlineMetadata", game, options),
  enrichBulkMetadata: (game) => ipcRenderer.invoke("game:enrichBulkMetadata", game),
  enqueueMetadata: (games) => ipcRenderer.invoke("metadata:enqueue", games),
  getMetadataQueue: () => ipcRenderer.invoke("metadata:status"),
  cancelMetadataQueue: () => ipcRenderer.invoke("metadata:cancel"),
  retryMetadataFailures: () => ipcRenderer.invoke("metadata:retryFailed"),
  resolveMetadataReview: (gameId, result) => ipcRenderer.invoke("metadata:resolveReview", gameId, result),
  onMetadataProgress: (callback) => {
    const listener = (_event, payload) => callback(payload);
    ipcRenderer.on("metadata:progress", listener);
    return () => ipcRenderer.removeListener("metadata:progress", listener);
  },
  searchMetadataCandidates: (game, keyword) => ipcRenderer.invoke("game:searchMetadataCandidates", game, keyword),
  applyMetadataCandidate: (game, candidate) => ipcRenderer.invoke("game:applyMetadataCandidate", game, candidate),
  findCoverCandidates: (game, options) => ipcRenderer.invoke("game:findCoverCandidates", game, options),
  lookupBangumiRating: (game) => ipcRenderer.invoke("game:lookupBangumiRating", game),
  openBangumi: (game) => ipcRenderer.invoke("game:openBangumi", game),
  readImageDataUrl: (path) => ipcRenderer.invoke("image:readDataUrl", path),
  launchGame: (game, integrationSettings) => ipcRenderer.invoke("game:launch", game, integrationSettings),
  onPlaySessionEnded: (callback) => {
    const listener = (_event, payload) => callback(payload);
    ipcRenderer.on("game:sessionEnded", listener);
    return () => ipcRenderer.removeListener("game:sessionEnded", listener);
  },
  onPlaySessionObserved: (callback) => {
    const listener = (_event, payload) => callback(payload);
    ipcRenderer.on("game:sessionObserved", listener);
    return () => ipcRenderer.removeListener("game:sessionObserved", listener);
  },
  reportFirstPaint: () => ipcRenderer.send("perf:first-paint-ack")
});
