const fs = require("node:fs");
const path = require("node:path");

const reviewNames = /(?:^|[-_ .])(uninstall|unins|setup|config|settings|patch|update|updater|readme|manual|help)(?:[-_ .]|$)/i;
const launchNames = /(?:^|[-_ .])(start|launch|launcher|game|play|run)(?:[-_ .]|$)/i;
const launchExtensions = new Set([".exe", ".bat", ".cmd", ".lnk"]);
// Conventional maintenance entry points, not game-specific exclusions.
const maintenanceNames = /^(?:uninstall(?:er)?|unins\d*|uninst|UnityCrashHandler(?:32|64)?|OpenSaveFolder|delfile)$/i;

function keyForPath(value) {
  return path.win32.normalize(String(value || "")).replace(/\\+$/, "").toLocaleLowerCase();
}

function classifyLaunchCandidate(executablePath) {
  const base = path.basename(executablePath, path.extname(executablePath));
  const needsReview = reviewNames.test(base) || maintenanceNames.test(base);
  const hasLaunchName = launchNames.test(base);
  return {
    recommended: hasLaunchName && !needsReview,
    needsReview,
    selectionReason: needsReview
      ? "文件名符合安装、设置或维护程序特征，需要确认"
      : hasLaunchName
        ? "文件名符合常见游戏启动项命名"
        : "未检测到明确的游戏启动项命名，需要确认"
  };
}

function dedupeLaunchCandidates(candidates) {
  const unique = new Map();
  for (const item of candidates || []) {
    const key = keyForPath(item.executablePath);
    if (key && !unique.has(key)) unique.set(key, item);
  }
  return [...unique.values()];
}

function candidateForExecutable(root, gameFolder, executablePath) {
  return {
    executablePath,
    relativePath: path.relative(root, executablePath),
    installPath: gameFolder,
    workingDirectory: path.dirname(executablePath),
    title: path.basename(gameFolder) || path.basename(executablePath, path.extname(executablePath)),
    ...classifyLaunchCandidate(executablePath)
  };
}

function isChsExecutable(executablePath) {
  return /chs/i.test(path.basename(executablePath, path.extname(executablePath)));
}

function needsExecutableReview(executablePath, fsImpl) {
  if (typeof fsImpl.openSync !== "function") return false;
  let fd;
  try {
    fd = fsImpl.openSync(executablePath, "r");
    const dos = Buffer.alloc(64);
    if (fsImpl.readSync(fd, dos, 0, 64, 0) !== 64 || dos.readUInt16LE(0) !== 0x5a4d) return true;
    const pe = Buffer.alloc(94);
    if (fsImpl.readSync(fd, pe, 0, pe.length, dos.readUInt32LE(60)) !== pe.length || pe.readUInt32LE(0) !== 0x4550) return true;
    // Windows GUI subsystem. Console utilities remain available for manual choice.
    return pe.readUInt16LE(92) !== 2;
  } catch { return true; }
  finally { if (fd !== undefined) fsImpl.closeSync(fd); }
}

function finalizeChoices(root, gameFolder, executablePaths, incomplete, fsImpl) {
  return chooseGameCandidates(root, gameFolder, executablePaths).map(item => {
    if (incomplete) return { ...item, recommended: false, needsReview: true, selectionReason: "扫描未完成，候选结果不完整，请手动确认" };
    if (needsExecutableReview(item.executablePath, fsImpl)) {
      return { ...item, recommended: false, needsReview: true, selectionReason: "无法确认可执行文件结构，需要手动确认" };
    }
    return item;
  });
}

/**
 * Treat one first-level directory as one game. All executable alternatives
 * found below that directory keep the same installPath, so the renderer can
 * require at most one selection for the game folder.
 */
function chooseGameCandidates(root, gameFolder, executablePaths) {
  const candidates = executablePaths
    .slice()
    .sort((left, right) => keyForPath(left).localeCompare(keyForPath(right)))
    .map((executablePath) => ({
      ...candidateForExecutable(root, gameFolder, executablePath),
      depth: path.relative(gameFolder, executablePath).split(path.sep).length
    }));
  if (!candidates.length) return [];

  const launchable = candidates.filter(candidate => !candidate.needsReview);
  const namedLaunchers = launchable.filter(candidate => candidate.recommended);
  const chsLaunchers = launchable.filter(candidate => isChsExecutable(candidate.executablePath));
  const preferredPool = namedLaunchers.length ? namedLaunchers : chsLaunchers;
  const preferredDepth = preferredPool.length ? Math.min(...preferredPool.map(candidate => candidate.depth)) : -1;
  const preferredAtDepth = preferredPool.filter(candidate => candidate.depth === preferredDepth);
  const chsCandidates = preferredAtDepth.filter(candidate => isChsExecutable(candidate.executablePath));
  const chosen = chsCandidates.length === 1
    ? chsCandidates[0]
    : preferredAtDepth.length === 1 ? preferredAtDepth[0] : null;

  // Return every discovered EXE. The best structural/name match may be
  // preselected, while alternatives remain visible for confirmation.
  return candidates.map(({ depth, ...candidate }) => ({
    ...candidate,
    recommended: candidate.executablePath === chosen?.executablePath,
    needsReview: candidate.executablePath !== chosen?.executablePath,
    selectionReason: candidate.executablePath === chosen?.executablePath
      ? `${candidate.selectionReason}；结合目录层级作为优先项`
      : candidate.needsReview
        ? candidate.selectionReason
        : candidates.length > 1
          ? "同一目录发现多个启动项，需要确认默认项"
          : candidate.selectionReason
  }));
}

function countGameFolders(candidates) {
  return new Set((candidates || []).map((candidate) => keyForPath(candidate.installPath))).size;
}

function countReviewFolders(candidates) {
  return new Set((candidates || [])
    .filter((candidate) => candidate.needsReview)
    .map((candidate) => keyForPath(candidate.installPath))).size;
}

function scanIssue(filePath, code, reason) {
  return { path: filePath, code, reason };
}

function scanItem(root, directory, candidates, issues = [], isoPaths = [], isInput = false) {
  return {
    path: directory,
    relativePath: path.relative(root, directory) || ".",
    ...(isInput ? { isInput: true } : {}),
    status: issues.length ? "incomplete"
      : !candidates.length && isoPaths.length ? "iso"
        : !candidates.length ? "no-launch-file"
        : candidates.some(candidate => candidate.needsReview) ? "needs-review" : "ready",
    candidatePaths: candidates.map(candidate => candidate.executablePath),
    isoPaths,
    issues
  };
}

function resolveRootInput(rootPath) {
  if (typeof rootPath !== "string" || !rootPath.trim()) throw new Error("导入目录不可用");
  return path.resolve(rootPath);
}

function validateRoot(rootPath, fsImpl) {
  const root = resolveRootInput(rootPath);
  if (!fsImpl.existsSync(root) || !fsImpl.statSync(root).isDirectory()) throw new Error("导入目录不可用");
  return root;
}

function scanLaunchCandidates(rootPath, {
  maxDepth = 8,
  maxFiles = 6000,
  maxGameFolders = 2000,
  fsImpl = fs
} = {}) {
  const root = validateRoot(rootPath, fsImpl);
  let scannedFiles = 0;
  let skippedLinks = 0;
  let skippedDirectories = 0;
  let limitReached = false;
  let gameFolderCount = 0;
  const candidates = [];
  const items = [];
  const rootIssues = [];
  const rootLaunchFiles = [];
  const rootIsoPaths = [];
  let rootEntries;
  try {
    rootEntries = fsImpl.readdirSync(root, { withFileTypes: true });
  } catch {
    throw new Error("无法读取导入目录");
  }

  let fileLimitReached = false;
  for (const entry of rootEntries) {
    if (!entry.isFile()) continue;
    const extension = path.extname(entry.name).toLowerCase();
    if (extension === ".iso") {
      rootIsoPaths.push(path.join(root, entry.name));
      continue;
    }
    if (!launchExtensions.has(extension)) continue;
    if (scannedFiles >= maxFiles) {
      fileLimitReached = true;
      limitReached = true;
      rootIssues.push(scanIssue(path.join(root, entry.name), "file-limit", `已达到启动文件扫描上限 ${maxFiles}`));
      break;
    }
    rootLaunchFiles.push(path.join(root, entry.name));
    scannedFiles++;
  }
  const rootCandidates = finalizeChoices(root, root, rootLaunchFiles, rootIssues.length > 0, fsImpl);
  candidates.push(...rootCandidates);
  items.push(scanItem(root, root, rootCandidates, rootIssues, rootIsoPaths, true));

  for (const rootEntry of rootEntries) {
    if (rootEntry.isSymbolicLink()) {
      skippedLinks++;
      const linkPath = path.join(root, rootEntry.name);
      items.push({ path: linkPath, relativePath: rootEntry.name, status: "skipped", candidatePaths: [], issues: [scanIssue(linkPath, "symbolic-link", "为避免循环和越界，跳过符号链接")] });
      continue;
    }
    if (!rootEntry.isDirectory()) continue;
    const folderPath = path.join(root, rootEntry.name);
    if (gameFolderCount >= maxGameFolders) {
      limitReached = true;
      items.push({ path: folderPath, relativePath: rootEntry.name, status: "incomplete", candidatePaths: [], issues: [scanIssue(folderPath, "folder-limit", `已达到目录扫描上限 ${maxGameFolders}`)] });
      continue;
    }

    const gameFolder = folderPath;
    if (fileLimitReached) {
      items.push({ path: gameFolder, relativePath: rootEntry.name, status: "incomplete", candidatePaths: [], isoPaths: [], issues: [scanIssue(gameFolder, "file-limit", `已达到启动文件扫描上限 ${maxFiles}，该目录尚未检查`)] });
      continue;
    }
    gameFolderCount++;
    const executablePaths = [];
    const isoPaths = [];
    const issues = [];
    let folderLimitReached = false;
    const visit = (directory, depth) => {
      if (folderLimitReached) return;
      let entries;
      try {
        entries = fsImpl.readdirSync(directory, { withFileTypes: true });
      } catch (error) {
        skippedDirectories++;
        issues.push(scanIssue(directory, "unreadable-directory", `无法读取该目录：${error instanceof Error ? error.message : "请检查权限或磁盘状态"}`));
        return;
      }
      for (const entry of entries) {
        if (folderLimitReached) break;
        const fullPath = path.join(directory, entry.name);
        if (entry.isSymbolicLink()) {
          skippedLinks++;
          issues.push(scanIssue(fullPath, "symbolic-link", "为避免循环和越界，跳过符号链接"));
          continue;
        }
        if (entry.isDirectory()) {
          if (depth >= maxDepth) {
            limitReached = true;
            issues.push(scanIssue(fullPath, "depth-limit", `已达到目录扫描深度上限 ${maxDepth}`));
            continue;
          }
          visit(fullPath, depth + 1);
          continue;
        }
        if (!entry.isFile()) continue;
        if (path.extname(entry.name).toLowerCase() === ".iso") {
          isoPaths.push(fullPath);
          continue;
        }
        if (!launchExtensions.has(path.extname(entry.name).toLowerCase())) continue;
        if (scannedFiles >= maxFiles) {
          limitReached = true;
          fileLimitReached = true;
          folderLimitReached = true;
          issues.push(scanIssue(fullPath, "file-limit", `已达到启动文件扫描上限 ${maxFiles}`));
          break;
        }
        scannedFiles++;
        executablePaths.push(fullPath);
      }
    };
    visit(gameFolder, 0);
    const folderCandidates = finalizeChoices(root, gameFolder, executablePaths, folderLimitReached, fsImpl);
    candidates.push(...folderCandidates);
    items.push(scanItem(root, gameFolder, folderCandidates, issues, isoPaths));
  }

  if (items.length === 0) items.push(scanItem(root, root, [], [], [], true));
  const normalizedCandidates = dedupeLaunchCandidates(candidates);
  return {
    rootPath: root,
    gameFolderCount,
    scannedFiles,
    skippedLinks,
    skippedDirectories,
    limitReached,
    needsReviewCount: countReviewFolders(normalizedCandidates),
    candidates: normalizedCandidates,
    items
  };
}

function cancelledScanError() {
  const error = new Error("游戏目录扫描已取消");
  error.code = "cancelled";
  return error;
}

function assertScanNotCancelled(signal) {
  if (signal?.aborted) throw cancelledScanError();
}

async function readDirectory(fsImpl, directory) {
  if (fsImpl.promises && typeof fsImpl.promises.readdir === "function") {
    return fsImpl.promises.readdir(directory, { withFileTypes: true });
  }
  if (typeof fsImpl.readdir === "function") {
    if (fsImpl.readdir.length >= 3) {
      return new Promise((resolve, reject) => {
        fsImpl.readdir(directory, { withFileTypes: true }, (error, entries) => error ? reject(error) : resolve(entries));
      });
    }
    return fsImpl.readdir(directory, { withFileTypes: true });
  }
  return fsImpl.readdirSync(directory, { withFileTypes: true });
}

const SCAN_TIME_LIMIT = Symbol("scan-time-limit");

async function runWithinScanBoundary(operation, { deadline, now, signal }) {
  assertScanNotCancelled(signal);
  const remainingMs = deadline - now();
  if (remainingMs <= 0) return { timeLimitReached: true };

  let timeout;
  let abortHandler;
  const boundary = new Promise((resolve, reject) => {
    if (Number.isFinite(remainingMs)) timeout = setTimeout(() => resolve(SCAN_TIME_LIMIT), remainingMs);
    if (signal) {
      abortHandler = () => reject(cancelledScanError());
      signal.addEventListener("abort", abortHandler, { once: true });
    }
  });
  try {
    const value = await Promise.race([Promise.resolve().then(operation), boundary]);
    assertScanNotCancelled(signal);
    if (value === SCAN_TIME_LIMIT || now() >= deadline) return { timeLimitReached: true };
    return { value };
  } catch (error) {
    if (signal?.aborted || error?.code === "cancelled") throw cancelledScanError();
    return { error };
  } finally {
    clearTimeout(timeout);
    if (abortHandler) signal.removeEventListener("abort", abortHandler);
  }
}

async function readDirectoryWithinBoundary(fsImpl, directory, boundary) {
  const result = await runWithinScanBoundary(() => readDirectory(fsImpl, directory), boundary);
  return result.timeLimitReached || result.error ? result : { entries: result.value };
}

async function scanLaunchCandidatesAsync(rootPath, {
  maxDepth = 8,
  maxFiles = 6000,
  maxGameFolders = 2000,
  maxDurationMs = 120000,
  fsImpl = fs,
  signal,
  onProgress,
  now = Date.now
} = {}) {
  const root = resolveRootInput(rootPath);
  const scanStartedAt = now();
  const deadline = Number.isFinite(maxDurationMs) && maxDurationMs >= 0 ? scanStartedAt + maxDurationMs : Number.POSITIVE_INFINITY;
  const scanOptions = { maxDepth, maxFiles, maxGameFolders, maxDurationMs };
  let scannedFiles = 0;
  let skippedLinks = 0;
  let skippedDirectories = 0;
  let limitReached = false;
  let timeLimitReached = false;
  let gameFolderCount = 0;
  const candidates = [];
  const items = [];
  const report = () => onProgress?.({
    gameFolderCount,
    scannedFiles,
    candidateCount: candidates.length,
    needsReviewCount: countReviewFolders(candidates),
    skippedDirectories,
    skippedLinks,
    limitReached,
    timeLimitReached
  });

  report();
  const returnIncompleteRoot = reason => {
    timeLimitReached = true;
    limitReached = true;
    const issue = scanIssue(root, "time-limit", reason);
    items.push(scanItem(root, root, [], [issue], [], true));
    report();
    return { rootPath: root, gameFolderCount, scannedFiles, skippedLinks, skippedDirectories, limitReached, timeLimitReached, needsReviewCount: 0, candidates, items: items.map(item => ({ ...item, scanRootPath: root, scanOptions })) };
  };
  if (fsImpl.promises && typeof fsImpl.promises.stat === "function") {
    const rootStat = await runWithinScanBoundary(() => fsImpl.promises.stat(root), { deadline, now, signal });
    if (rootStat.timeLimitReached) return returnIncompleteRoot("检查导入目录超过扫描时间上限 " + maxDurationMs + " 毫秒，目录内容未检查");
    if (rootStat.error || !rootStat.value.isDirectory()) throw new Error("导入目录不可用");
  } else {
    validateRoot(root, fsImpl);
    if (now() >= deadline) return returnIncompleteRoot("检查导入目录超过扫描时间上限 " + maxDurationMs + " 毫秒，目录内容未检查");
  }
  const rootRead = await readDirectoryWithinBoundary(fsImpl, root, { deadline, now, signal });
  if (rootRead.timeLimitReached) {
    return returnIncompleteRoot("读取导入目录超过扫描时间上限 " + maxDurationMs + " 毫秒，目录内容未检查");
  }
  if (rootRead.error) throw new Error("无法读取导入目录");

  const rootEntries = rootRead.entries;
  const rootLaunchFiles = [];
  const rootIsoPaths = [];
  const rootIssues = [];
  let fileLimitReached = false;
  for (const entry of rootEntries) {
    assertScanNotCancelled(signal);
    if (now() >= deadline) {
      timeLimitReached = true;
      limitReached = true;
      rootIssues.push(scanIssue(root, "time-limit", "已达到扫描时间上限 " + maxDurationMs + " 毫秒，导入目录未完整检查"));
      break;
    }
    if (!entry.isFile()) continue;
    const extension = path.extname(entry.name).toLowerCase();
    const fullPath = path.join(root, entry.name);
    if (extension === ".iso") {
      rootIsoPaths.push(fullPath);
      continue;
    }
    if (!launchExtensions.has(extension)) continue;
    if (scannedFiles >= maxFiles) {
      fileLimitReached = true;
      limitReached = true;
      rootIssues.push(scanIssue(fullPath, "file-limit", "已达到启动文件扫描上限 " + maxFiles));
      break;
    }
    rootLaunchFiles.push(fullPath);
    scannedFiles++;
    report();
  }
  if (!timeLimitReached && now() >= deadline) {
    timeLimitReached = true;
    limitReached = true;
    rootIssues.push(scanIssue(root, "time-limit", "已达到扫描时间上限 " + maxDurationMs + " 毫秒，导入目录未完整检查"));
  }
  const rootCandidates = finalizeChoices(root, root, rootLaunchFiles, rootIssues.length > 0, fsImpl);
  candidates.push(...rootCandidates);
  items.push(scanItem(root, root, rootCandidates, rootIssues, rootIsoPaths, true));
  report();

  for (const rootEntry of rootEntries) {
    assertScanNotCancelled(signal);
    if (rootEntry.isSymbolicLink()) {
      skippedLinks++;
      const linkPath = path.join(root, rootEntry.name);
      items.push({ path: linkPath, relativePath: rootEntry.name, status: "skipped", candidatePaths: [], issues: [scanIssue(linkPath, "symbolic-link", "为避免循环和越界，跳过符号链接")] });
      report();
      continue;
    }
    if (!rootEntry.isDirectory()) continue;
    const gameFolder = path.join(root, rootEntry.name);
    if (timeLimitReached || now() >= deadline) {
      timeLimitReached = true;
      limitReached = true;
      items.push({ path: gameFolder, relativePath: path.relative(root, gameFolder), status: "incomplete", candidatePaths: [], isoPaths: [], issues: [scanIssue(gameFolder, "time-limit", "已达到扫描时间上限 " + maxDurationMs + " 毫秒，尚未检查该目录")] });
      report();
      continue;
    }
    if (fileLimitReached) {
      items.push({ path: gameFolder, relativePath: path.relative(root, gameFolder), status: "incomplete", candidatePaths: [], isoPaths: [], issues: [scanIssue(gameFolder, "file-limit", "已达到启动文件扫描上限 " + maxFiles + "，尚未检查该目录")] });
      continue;
    }
    if (gameFolderCount >= maxGameFolders) {
      limitReached = true;
      items.push({ path: gameFolder, relativePath: rootEntry.name, status: "incomplete", candidatePaths: [], isoPaths: [], issues: [scanIssue(gameFolder, "folder-limit", "已达到目录扫描上限 " + maxGameFolders)] });
      continue;
    }

    gameFolderCount++;
    const executablePaths = [];
    const isoPaths = [];
    const issues = [];
    const visit = async (directory, depth) => {
      assertScanNotCancelled(signal);
      if (timeLimitReached || now() >= deadline) {
        timeLimitReached = true;
        limitReached = true;
        issues.push(scanIssue(directory, "time-limit", "已达到扫描时间上限 " + maxDurationMs + " 毫秒，该目录未完整检查"));
        report();
        return;
      }
      const read = await readDirectoryWithinBoundary(fsImpl, directory, { deadline, now, signal });
      if (read.timeLimitReached) {
        timeLimitReached = true;
        limitReached = true;
        issues.push(scanIssue(directory, "time-limit", "读取目录超过扫描时间上限 " + maxDurationMs + " 毫秒，该目录未完整检查"));
        report();
        return;
      }
      if (read.error) {
        skippedDirectories++;
        issues.push(scanIssue(directory, "unreadable-directory", "无法读取该目录：" + (read.error instanceof Error ? read.error.message : "请检查权限或磁盘状态")));
        report();
        return;
      }
      for (const entry of read.entries) {
        assertScanNotCancelled(signal);
        if (now() >= deadline) {
          timeLimitReached = true;
          limitReached = true;
          issues.push(scanIssue(directory, "time-limit", "已达到扫描时间上限 " + maxDurationMs + " 毫秒，该目录未完整检查"));
          report();
          return;
        }
        const fullPath = path.join(directory, entry.name);
        if (entry.isSymbolicLink()) {
          skippedLinks++;
          issues.push(scanIssue(fullPath, "symbolic-link", "为避免循环和越界，跳过符号链接"));
          report();
          continue;
        }
        if (entry.isDirectory()) {
          if (depth >= maxDepth) {
            limitReached = true;
            issues.push(scanIssue(fullPath, "depth-limit", "已达到目录扫描深度上限 " + maxDepth));
            report();
            continue;
          }
          await visit(fullPath, depth + 1);
          if (timeLimitReached || fileLimitReached) return;
          continue;
        }
        if (!entry.isFile()) continue;
        if (path.extname(entry.name).toLowerCase() === ".iso") {
          isoPaths.push(fullPath);
          continue;
        }
        if (!launchExtensions.has(path.extname(entry.name).toLowerCase())) continue;
        if (scannedFiles >= maxFiles) {
          limitReached = true;
          fileLimitReached = true;
          issues.push(scanIssue(fullPath, "file-limit", "已达到启动文件扫描上限 " + maxFiles));
          report();
          return;
        }
        scannedFiles++;
        executablePaths.push(fullPath);
        report();
        await new Promise(resolve => setImmediate(resolve));
      }
    };
    await visit(gameFolder, 0);
    assertScanNotCancelled(signal);
    const folderCandidates = finalizeChoices(root, gameFolder, executablePaths, issues.length > 0, fsImpl);
    candidates.push(...folderCandidates);
    items.push(scanItem(root, gameFolder, folderCandidates, issues, isoPaths));
    report();
  }

  assertScanNotCancelled(signal);
  if (items.length === 0) items.push(scanItem(root, root, [], [], [], true));
  const normalizedCandidates = dedupeLaunchCandidates(candidates);
  report();
  return {
    rootPath: root,
    gameFolderCount,
    scannedFiles,
    skippedLinks,
    skippedDirectories,
    limitReached,
    timeLimitReached,
    needsReviewCount: countReviewFolders(normalizedCandidates),
    candidates: normalizedCandidates,
    items: items.map(item => ({ ...item, scanRootPath: root, scanOptions }))
  };
}

module.exports = {
  classifyLaunchCandidate,
  dedupeLaunchCandidates,
  scanLaunchCandidates,
  scanLaunchCandidatesAsync,
  chooseGameCandidates,
  countGameFolders,
  countReviewFolders
};
