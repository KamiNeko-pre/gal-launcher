const fs = require("node:fs");
const path = require("node:path");
const crypto = require("node:crypto");

const CACHE_DIRECTORY_NAMES = Object.freeze([
  "cover-candidate-cache",
  "cover-candidates"
]);

function normalizeRoot(root) {
  if (typeof root !== "string" || !root.trim()) {
    throw new TypeError("cache root must be a non-empty path");
  }
  return path.resolve(root);
}

function pathContains(parent, candidate) {
  const relative = path.relative(parent, candidate);
  return relative === "" || (!relative.startsWith(`..${path.sep}`) && relative !== ".." && !path.isAbsolute(relative));
}

function assertDisjointRoots(sourceRoot, targetRoot) {
  if (pathContains(sourceRoot, targetRoot) || pathContains(targetRoot, sourceRoot)) {
    throw new Error("cache migration roots must not overlap");
  }
}

function planCacheMigration(sourceRoot, targetRoot) {
  const source = normalizeRoot(sourceRoot);
  const target = normalizeRoot(targetRoot);
  assertDisjointRoots(source, target);

  return Object.freeze({
    sourceRoot: source,
    targetRoot: target,
    directories: Object.freeze(CACHE_DIRECTORY_NAMES.map((name) => Object.freeze({
      name,
      from: path.join(source, name),
      to: path.join(target, name)
    })))
  });
}

function isMissing(error) {
  return error?.code === "ENOENT";
}

function statOrNull(fsImpl, filePath) {
  try {
    return fsImpl.lstatSync(filePath);
  } catch (error) {
    if (isMissing(error)) return null;
    throw error;
  }
}

function listFiles(fsImpl, directory, { rejectUnsafe = false } = {}) {
  const rootStat = statOrNull(fsImpl, directory);
  if (!rootStat) return [];
  if (rootStat.isSymbolicLink() || !rootStat.isDirectory()) {
    if (rejectUnsafe) throw new Error(`cache path is not a regular directory: ${directory}`);
    return [];
  }

  const output = [];
  const visit = (currentDirectory) => {
    for (const entry of fsImpl.readdirSync(currentDirectory, { withFileTypes: true })) {
      const filePath = path.join(currentDirectory, entry.name);
      const stat = fsImpl.lstatSync(filePath);
      if (stat.isSymbolicLink()) {
        if (rejectUnsafe) throw new Error(`symbolic links are not allowed in cache trees: ${filePath}`);
        continue;
      }
      if (stat.isDirectory()) {
        visit(filePath);
      } else if (stat.isFile()) {
        output.push({ path: filePath, size: stat.size, atimeMs: stat.atimeMs, mtimeMs: stat.mtimeMs });
      } else if (rejectUnsafe) {
        throw new Error(`unsupported item in cache tree: ${filePath}`);
      }
    }
  };
  visit(directory);
  return output;
}

function cacheFiles(fsImpl, cacheRoot, options) {
  return CACHE_DIRECTORY_NAMES.flatMap((name) => listFiles(fsImpl, path.join(cacheRoot, name), options));
}

function summarizeDirectory(fsImpl, cacheRoot, name) {
  const files = listFiles(fsImpl, path.join(cacheRoot, name));
  return {
    name,
    path: path.join(cacheRoot, name),
    fileCount: files.length,
    bytes: files.reduce((total, file) => total + file.size, 0)
  };
}

function hashFile(fsImpl, filePath) {
  return crypto.createHash("sha256").update(fsImpl.readFileSync(filePath)).digest("hex");
}

function ensureDirectory(fsImpl, directory, createdDirectories, boundary) {
  const resolvedDirectory = path.resolve(directory);
  const resolvedBoundary = path.resolve(boundary);
  if (!pathContains(resolvedBoundary, resolvedDirectory)) {
    throw new Error(`cache directory escaped its allowed tree: ${directory}`);
  }

  const missing = [];
  let current = resolvedDirectory;
  while (pathContains(resolvedBoundary, current) && !statOrNull(fsImpl, current)) {
    missing.push(current);
    if (current === resolvedBoundary) break;
    current = path.dirname(current);
  }
  const boundaryStat = statOrNull(fsImpl, resolvedBoundary);
  if (boundaryStat && (boundaryStat.isSymbolicLink() || !boundaryStat.isDirectory())) {
    throw new Error(`cache path is not a regular directory: ${resolvedBoundary}`);
  }

  for (const next of missing.reverse()) {
    fsImpl.mkdirSync(next);
    createdDirectories.push(next);
  }
  const directoryStat = fsImpl.lstatSync(resolvedDirectory);
  if (directoryStat.isSymbolicLink() || !directoryStat.isDirectory()) {
    throw new Error(`cache path is not a regular directory: ${resolvedDirectory}`);
  }
}

function removeCreatedFiles(fsImpl, files) {
  const errors = [];
  for (const filePath of [...files].reverse()) {
    try {
      const stat = statOrNull(fsImpl, filePath);
      if (!stat) continue;
      if (stat.isSymbolicLink() || !stat.isFile()) {
        errors.push({ path: filePath, reason: "item changed during rollback" });
        continue;
      }
      fsImpl.unlinkSync(filePath);
    } catch (error) {
      errors.push({ path: filePath, reason: error.message });
    }
  }
  return errors;
}

function removeCreatedDirectories(fsImpl, directories) {
  const errors = [];
  for (const directory of [...new Set(directories)].reverse()) {
    try {
      const stat = statOrNull(fsImpl, directory);
      if (!stat) continue;
      if (stat.isSymbolicLink() || !stat.isDirectory()) {
        errors.push({ path: directory, reason: "item changed during rollback" });
        continue;
      }
      fsImpl.rmdirSync(directory);
    } catch (error) {
      if (error.code !== "ENOTEMPTY" && error.code !== "EEXIST") {
        errors.push({ path: directory, reason: error.message });
      }
    }
  }
  return errors;
}

function removeCacheTree(fsImpl, directory, isFileInUse) {
  const deleted = [];
  const skipped = [];
  const visit = (currentDirectory) => {
    const stat = statOrNull(fsImpl, currentDirectory);
    if (!stat) return;
    if (stat.isSymbolicLink() || !stat.isDirectory()) {
      skipped.push({ path: currentDirectory, reason: "not a regular cache directory" });
      return;
    }

    for (const entry of fsImpl.readdirSync(currentDirectory, { withFileTypes: true })) {
      const filePath = path.join(currentDirectory, entry.name);
      const itemStat = fsImpl.lstatSync(filePath);
      if (itemStat.isSymbolicLink()) {
        skipped.push({ path: filePath, reason: "symbolic link" });
      } else if (itemStat.isDirectory()) {
        visit(filePath);
      } else if (itemStat.isFile()) {
        let inUse = false;
        try {
          inUse = Boolean(isFileInUse(filePath));
        } catch {
          inUse = true;
        }
        if (inUse) {
          skipped.push({ path: filePath, reason: "in use" });
          continue;
        }
        try {
          fsImpl.unlinkSync(filePath);
          deleted.push(filePath);
        } catch (error) {
          skipped.push({ path: filePath, reason: error.message });
        }
      } else {
        skipped.push({ path: filePath, reason: "unsupported item" });
      }
    }

    try {
      fsImpl.rmdirSync(currentDirectory);
    } catch (error) {
      if (error.code !== "ENOTEMPTY" && error.code !== "EEXIST") {
        skipped.push({ path: currentDirectory, reason: error.message });
      }
    }
  };

  visit(directory);
  return { deleted, skipped };
}

function createCacheManager({ userDataPath, cacheRoot, fsImpl = fs, isFileInUse = () => false } = {}) {
  if (!cacheRoot && (typeof userDataPath !== "string" || !userDataPath.trim())) {
    throw new TypeError("userDataPath or cacheRoot is required");
  }
  const activeRoot = normalizeRoot(cacheRoot || path.join(userDataPath || "", "library"));

  function getStats() {
    const directories = CACHE_DIRECTORY_NAMES.map((name) => summarizeDirectory(fsImpl, activeRoot, name));
    return {
      root: activeRoot,
      directories,
      totalFiles: directories.reduce((total, directory) => total + directory.fileCount, 0),
      totalBytes: directories.reduce((total, directory) => total + directory.bytes, 0)
    };
  }

  function cleanToLimit(limitBytes) {
    if (!Number.isSafeInteger(limitBytes) || limitBytes < 0) {
      throw new TypeError("cache limit must be a non-negative safe integer");
    }

    const beforeBytes = getStats().totalBytes;
    const files = cacheFiles(fsImpl, activeRoot).sort((left, right) => {
      const leftUse = Number.isFinite(left.atimeMs) && left.atimeMs > 0 ? left.atimeMs : left.mtimeMs;
      const rightUse = Number.isFinite(right.atimeMs) && right.atimeMs > 0 ? right.atimeMs : right.mtimeMs;
      return leftUse - rightUse || left.mtimeMs - right.mtimeMs || left.path.localeCompare(right.path);
    });

    let remainingBytes = beforeBytes;
    const deleted = [];
    const skipped = [];
    const skipReasons = [];
    for (const file of files) {
      if (remainingBytes <= limitBytes) break;
      let inUse = false;
      try {
        inUse = Boolean(isFileInUse(file.path));
      } catch {
        inUse = true;
      }
      if (inUse) {
        skipped.push(file.path);
        skipReasons.push({ path: file.path, reason: "in-use" });
        continue;
      }

      try {
        const currentStat = fsImpl.lstatSync(file.path);
        if (currentStat.isSymbolicLink() || !currentStat.isFile()) {
          skipped.push(file.path);
          skipReasons.push({ path: file.path, reason: "not-regular-file" });
          continue;
        }
        fsImpl.unlinkSync(file.path);
        remainingBytes -= currentStat.size;
        deleted.push(file.path);
      } catch (error) {
        skipped.push(file.path);
        skipReasons.push({ path: file.path, reason: "delete-failed", details: error.message });
      }
    }

    return {
      limitBytes,
      beforeBytes,
      afterBytes: getStats().totalBytes,
      deleted,
      skipped,
      skipReasons
    };
  }

  async function prepareMigration(targetRootInput) {
    const plan = planCacheMigration(activeRoot, targetRootInput);
    const createdFiles = [];
    const createdDirectories = [];
    let state = "prepared";

    try {
      for (const { from, to } of plan.directories) {
        const sourceFiles = listFiles(fsImpl, from, { rejectUnsafe: true });
        if (!sourceFiles.length) continue;

        const sourceRootStat = fsImpl.lstatSync(from);
        if (sourceRootStat.isSymbolicLink() || !sourceRootStat.isDirectory()) {
          throw new Error(`cache path is not a regular directory: ${from}`);
        }
        ensureDirectory(fsImpl, to, createdDirectories, plan.targetRoot);

        for (const sourceFile of sourceFiles) {
          const relative = path.relative(from, sourceFile.path);
          const destination = path.resolve(to, relative);
          if (!pathContains(to, destination)) throw new Error(`cache file escaped its allowed tree: ${sourceFile.path}`);
          const parentDirectory = path.dirname(destination);
          ensureDirectory(fsImpl, parentDirectory, createdDirectories, plan.targetRoot);
          const sourceStat = fsImpl.lstatSync(sourceFile.path);
          if (sourceStat.isSymbolicLink() || !sourceStat.isFile()) {
            throw new Error(`cache item changed during migration: ${sourceFile.path}`);
          }

          const destinationStat = statOrNull(fsImpl, destination);
          if (destinationStat) {
            if (destinationStat.isSymbolicLink() || !destinationStat.isFile()) {
              throw new Error(`cache destination conflict: ${destination}`);
            }
            if (destinationStat.size !== sourceStat.size || hashFile(fsImpl, destination) !== hashFile(fsImpl, sourceFile.path)) {
              throw new Error(`cache destination conflict: ${destination}`);
            }
          } else {
            fsImpl.copyFileSync(sourceFile.path, destination, fs.constants.COPYFILE_EXCL);
            createdFiles.push(destination);
          }

          const copiedStat = fsImpl.lstatSync(destination);
          if (copiedStat.isSymbolicLink() || !copiedStat.isFile() || copiedStat.size !== sourceStat.size || hashFile(fsImpl, destination) !== hashFile(fsImpl, sourceFile.path)) {
            throw new Error(`cache migration verification failed: ${destination}`);
          }
        }
      }
    } catch (error) {
      const rollbackFileErrors = removeCreatedFiles(fsImpl, createdFiles);
      const rollbackDirectoryErrors = removeCreatedDirectories(fsImpl, createdDirectories);
      if (rollbackFileErrors.length || rollbackDirectoryErrors.length) {
        error.rollbackErrors = [...rollbackFileErrors, ...rollbackDirectoryErrors];
      }
      throw error;
    }

    return {
      sourceRoot: plan.sourceRoot,
      targetRoot: plan.targetRoot,
      copiedFiles: [...createdFiles],
      async commit(setActiveRoot) {
        if (state !== "prepared") throw new Error(`cannot commit cache migration in state ${state}`);
        if (typeof setActiveRoot !== "function") throw new TypeError("setActiveRoot must be a function");
        try {
          await setActiveRoot(plan.targetRoot);
          state = "committed";
        } catch (error) {
          let restored = false;
          try {
            await setActiveRoot(plan.sourceRoot);
            restored = true;
          } catch (restoreError) {
            error.restoreError = restoreError;
          }
          if (restored) {
            const rollbackFileErrors = removeCreatedFiles(fsImpl, createdFiles);
            const rollbackDirectoryErrors = removeCreatedDirectories(fsImpl, createdDirectories);
            state = "rolled-back";
            if (rollbackFileErrors.length || rollbackDirectoryErrors.length) {
              error.rollbackErrors = [...rollbackFileErrors, ...rollbackDirectoryErrors];
            }
          } else {
            state = "restore-failed";
          }
          throw error;
        }
      },
      async rollback(setActiveRoot) {
        if (state === "finalized" || state === "finalizing") throw new Error("cannot rollback a finalized cache migration");
        if (state === "rolled-back") return { removed: [], errors: [] };
        if (state === "committed" || state === "restore-failed") {
          if (typeof setActiveRoot !== "function") throw new TypeError("setActiveRoot is required to rollback a committed migration");
          await setActiveRoot(plan.sourceRoot);
        }
        const rollbackFileErrors = removeCreatedFiles(fsImpl, createdFiles);
        const rollbackDirectoryErrors = removeCreatedDirectories(fsImpl, createdDirectories);
        state = "rolled-back";
        return { removed: createdFiles, errors: [...rollbackFileErrors, ...rollbackDirectoryErrors] };
      },
      async finalize() {
        if (state !== "committed") throw new Error(`cannot finalize cache migration in state ${state}`);
        state = "finalizing";
        const deleted = [];
        const skipped = [];
        for (const name of CACHE_DIRECTORY_NAMES) {
          try {
            const result = removeCacheTree(fsImpl, path.join(plan.sourceRoot, name), isFileInUse);
            deleted.push(...result.deleted);
            skipped.push(...result.skipped);
          } catch (error) {
            skipped.push({ path: path.join(plan.sourceRoot, name), reason: error.message });
          }
        }
        state = "finalized";
        return { deleted, skipped };
      }
    };
  }

  return Object.freeze({ getStats, cleanToLimit, prepareMigration });
}

module.exports = {
  CACHE_DIRECTORY_NAMES,
  createCacheManager,
  planCacheMigration
};
