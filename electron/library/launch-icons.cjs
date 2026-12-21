const fs = require("node:fs");

const DEFAULT_ICON_SIZE = "normal";
const SUPPORTED_ICON_EXTENSIONS = new Set([".exe", ".lnk", ".bat", ".cmd"]);

// Keep the type table public so callers can render a correct label without
// making the icon provider responsible for product-specific UI decisions.
const LAUNCH_FILE_TYPES = Object.freeze({
  exe: Object.freeze({ extension: ".exe", fileType: "EXE", kind: "exe", label: "应用程序" }),
  lnk: Object.freeze({ extension: ".lnk", fileType: "LNK", kind: "shortcut", label: "快捷方式" }),
  bat: Object.freeze({ extension: ".bat", fileType: "BAT", kind: "script", label: "批处理脚本" }),
  cmd: Object.freeze({ extension: ".cmd", fileType: "CMD", kind: "script", label: "命令脚本" }),
  unknown: Object.freeze({ extension: "", fileType: "UNKNOWN", kind: "unknown", label: "文件" }),
});

const FALLBACK_ICON_BY_KIND = Object.freeze({
  exe: "application",
  shortcut: "shortcut",
  script: "script",
  unknown: "file",
});

function asPathString(filePath) {
  return typeof filePath === "string" ? filePath.trim() : "";
}

function pathParts(filePath) {
  // The renderer and the test suite may run on a non-Windows host while the
  // selected paths are Windows paths. Normalize separators only for display;
  // always retain the original path for Electron APIs.
  const normalized = filePath.replace(/\\/g, "/");
  const slash = normalized.lastIndexOf("/");
  const fileName = slash >= 0 ? normalized.slice(slash + 1) : normalized;
  const dot = fileName.lastIndexOf(".");
  const extension = dot >= 0 ? fileName.slice(dot).toLowerCase() : "";
  return { fileName, extension };
}

function typeForExtension(extension) {
  const key = String(extension || "").toLowerCase();
  return LAUNCH_FILE_TYPES[key.slice(1)] || LAUNCH_FILE_TYPES.unknown;
}

function safeExists(fsImpl, filePath) {
  if (!filePath || !fsImpl || typeof fsImpl.existsSync !== "function") return false;
  try { return Boolean(fsImpl.existsSync(filePath)); } catch { return false; }
}

function safeStat(fsImpl, filePath) {
  if (!filePath || !fsImpl || typeof fsImpl.statSync !== "function") return null;
  try {
    const stat = fsImpl.statSync(filePath);
    return stat && typeof stat === "object" ? stat : null;
  } catch { return null; }
}

function normalizeShortcutField(value) {
  return typeof value === "string" && value.trim() ? value.trim() : null;
}

function resolveShell(options) {
  if (options?.shellImpl && typeof options.shellImpl.readShortcutLink === "function") return options.shellImpl;
  if (options?.shell && typeof options.shell.readShortcutLink === "function") return options.shell;
  try {
    const electron = require("electron");
    return electron.shell && typeof electron.shell.readShortcutLink === "function" ? electron.shell : null;
  } catch { return null; }
}

function describeLaunchFile(filePath, { fsImpl = fs } = {}) {
  const requestedPath = asPathString(filePath);
  const { fileName, extension } = pathParts(requestedPath);
  const type = typeForExtension(extension);
  const stat = safeStat(fsImpl, requestedPath);
  const base = {
    filePath: requestedPath,
    fileName,
    extension,
    fileType: type.fileType,
    kind: type.kind,
    typeLabel: type.label,
    exists: safeExists(fsImpl, requestedPath),
    fileSize: Number.isFinite(stat?.size) ? stat.size : null,
    modifiedAt: Number.isFinite(stat?.mtimeMs) ? stat.mtimeMs : null,
    targetPath: null,
    targetArguments: null,
    targetWorkingDirectory: null,
    shortcutError: null,
    fallbackIcon: FALLBACK_ICON_BY_KIND[type.kind],
  };
  return base;
}

function buildLaunchIconPlan(filePath, options = {}) {
  const result = describeLaunchFile(filePath, options);
  const { filePath: requestedPath, kind } = result;
  const plan = {
    primary: null,
    fallback: null,
  };
  const iconCandidates = [];

  if (SUPPORTED_ICON_EXTENSIONS.has(result.extension)) {
    if (kind === "shortcut") {
      const shellImpl = resolveShell(options);
      let shortcut = null;
      if (shellImpl) {
        try {
          shortcut = shellImpl.readShortcutLink(requestedPath) || null;
        } catch (error) {
          result.shortcutError = error instanceof Error ? error.message : String(error || "快捷方式解析失败");
        }
      } else {
        result.shortcutError = "当前环境不提供快捷方式读取器";
      }

      const targetPath = normalizeShortcutField(shortcut?.target);
      result.targetPath = targetPath;
      result.targetArguments = normalizeShortcutField(shortcut?.args);
      result.targetWorkingDirectory = normalizeShortcutField(shortcut?.cwd);
      if (targetPath && safeExists(options.fsImpl || fs, targetPath)) {
        iconCandidates.push(targetPath, requestedPath);
        plan.primary = { source: "shortcut-target", path: targetPath };
        plan.fallback = { source: "shortcut-file", path: requestedPath };
      } else {
        // A dead shortcut is still importable. Let Electron try the .lnk
        // association when possible, then return the generic shortcut glyph.
        iconCandidates.push(requestedPath);
        plan.primary = { source: "shortcut-file", path: requestedPath };
      }
    } else if (kind === "exe") {
      iconCandidates.push(requestedPath);
      plan.primary = { source: "exe-file", path: requestedPath };
    } else if (kind === "script") {
      iconCandidates.push(requestedPath);
      plan.primary = { source: "script-association", path: requestedPath };
    }
  }

  return {
    ...result,
    iconCandidates,
    iconPlan: plan,
  };
}

function fallbackSvgDataUrl(kind) {
  const glyph = kind === "shortcut" ? "↗" : kind === "script" ? ">_" : kind === "application" ? "◆" : "·";
  const fill = kind === "shortcut" ? "#7c5cff" : kind === "script" ? "#4b9cff" : "#9a6cf2";
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64" viewBox="0 0 64 64"><rect x="4" y="4" width="56" height="56" rx="12" fill="${fill}"/><text x="32" y="40" text-anchor="middle" font-family="Segoe UI,Arial,sans-serif" font-size="${kind === "script" ? 20 : 28}" font-weight="700" fill="#fff">${glyph}</text></svg>`;
  return `data:image/svg+xml,${encodeURIComponent(svg)}`;
}

function iconDataUrl(icon) {
  if (!icon) return null;
  if (typeof icon === "string") return icon.startsWith("data:") ? icon : null;
  if (typeof icon.isEmpty === "function") {
    try { if (icon.isEmpty()) return null; } catch { return null; }
  }
  if (typeof icon.toDataURL !== "function") return null;
  try {
    const value = icon.toDataURL();
    return typeof value === "string" && value.startsWith("data:") ? value : null;
  } catch { return null; }
}

function errorMessage(error) {
  return error instanceof Error ? error.message : String(error || "未知图标读取错误");
}

function resolveIconProvider(options) {
  if (typeof options?.getFileIcon === "function") return options.getFileIcon;
  if (options?.app && typeof options.app.getFileIcon === "function") return options.app.getFileIcon.bind(options.app);
  try {
    const electron = require("electron");
    if (electron.app && typeof electron.app.getFileIcon === "function") return electron.app.getFileIcon.bind(electron.app);
  } catch { /* Pure tests and non-Electron tooling use the fallback. */ }
  return null;
}

async function readLaunchIconMetadata(filePath, options = {}) {
  const plan = buildLaunchIconPlan(filePath, options);
  const attemptedPaths = [];
  const errors = [];
  const getFileIcon = resolveIconProvider(options);
  const iconOptions = { size: options.iconSize || DEFAULT_ICON_SIZE };

  if (getFileIcon) {
    for (const candidatePath of plan.iconCandidates) {
      attemptedPaths.push(candidatePath);
      try {
        const nativeImage = await getFileIcon(candidatePath, iconOptions);
        const dataUrl = iconDataUrl(nativeImage);
        if (!dataUrl) {
          errors.push({ path: candidatePath, message: "empty icon" });
          continue;
        }
        const source = plan.iconPlan.primary?.path === candidatePath
          ? plan.iconPlan.primary.source
          : plan.iconPlan.fallback?.source || "fallback";
        return {
          ...plan,
          iconDataUrl: dataUrl,
          iconSource: source,
          iconFallback: false,
          icon: {
            dataUrl,
            source,
            path: candidatePath,
            fallback: false,
            attemptedPaths,
            errors,
            fallbackKind: plan.fallbackIcon,
          },
        };
      } catch (error) {
        errors.push({ path: candidatePath, message: errorMessage(error) });
      }
      // Only shortcuts have a second candidate; other file types have no
      // meaningful executable fallback and should use the generic glyph.
    }
  } else if (plan.iconCandidates.length) {
    errors.push({ path: plan.iconCandidates[0], message: "当前环境不提供文件图标读取器" });
  }

  const dataUrl = typeof options.fallbackIconDataUrl === "string" && options.fallbackIconDataUrl.startsWith("data:")
    ? options.fallbackIconDataUrl
    : fallbackSvgDataUrl(plan.fallbackIcon);
  return {
    ...plan,
    iconDataUrl: dataUrl,
    iconSource: "fallback",
    iconFallback: true,
    icon: {
      dataUrl,
      source: "fallback",
      path: null,
      fallback: true,
      attemptedPaths,
      errors,
      fallbackKind: plan.fallbackIcon,
    },
  };
}

// Aliases make the module convenient for IPC handlers while keeping one
// implementation and one serialization shape.
const getLaunchIconMetadata = readLaunchIconMetadata;
const resolveLaunchIcon = readLaunchIconMetadata;

module.exports = {
  DEFAULT_ICON_SIZE,
  SUPPORTED_ICON_EXTENSIONS,
  LAUNCH_FILE_TYPES,
  describeLaunchFile,
  buildLaunchIconPlan,
  readLaunchIconMetadata,
  getLaunchIconMetadata,
  resolveLaunchIcon,
  fallbackSvgDataUrl,
};
