const fs = require("node:fs");
const path = require("node:path");
const crypto = require('node:crypto');

// Plan T02 / DATA-10: a backup that only contains a JSON file with absolute
// image paths is not portable -- moving it to another machine silently breaks
// every cover. A portable backup copies the referenced images next to the
// document and stores relative references, and reports anything it could not
// find rather than pretending the backup is complete.

const IMAGE_FIELDS = ["coverPath", "backgroundPath"];
const IMAGE_EXTENSIONS = new Set([".jpg", ".jpeg", ".png", ".webp", ".bmp"]);

function isAbsolute(value) {
  return typeof value === "string" && (path.isAbsolute(value) || /^[A-Za-z]:[\\/]/.test(value));
}

function imageExtension(filePath) {
  const extension = path.extname(String(filePath || "")).toLowerCase();
  return IMAGE_EXTENSIONS.has(extension) ? extension : "";
}

// Collects every distinct image a game actually references, so shared covers
// are copied once instead of once per game.
function collectReferencedImages(games) {
  const images = new Map();
  for (const game of Array.isArray(games) ? games : []) {
    for (const field of IMAGE_FIELDS) {
      const value = game?.[field];
      if (typeof value !== "string" || !value) continue;
      if (!images.has(value)) images.set(value, { source: value, field, usedBy: [] });
      images.get(value).usedBy.push({ gameId: String(game?.id ?? ""), field });
    }
  }
  return [...images.values()];
}

function assetDirectoryName(backupPath) {
  return `${path.basename(backupPath, path.extname(backupPath))}.assets`;
}

function createPortableWriter({ backupPath, userDataPath, fsImpl = fs, now = () => new Date() }) {
  const assetDir = path.join(path.dirname(backupPath), assetDirectoryName(backupPath));
  const copied = [];
  const missing = [];
  // One source file used by both cover and background of the same game must keep
  // the same relative reference, otherwise the restored document points at two
  // copies that can drift apart.
  const bySource = new Map();

  function relativeFor(source) {
    const extension = imageExtension(source) || ".jpg";
    const hash = crypto.createHash('sha256').update(fsImpl.readFileSync(source)).digest('hex');
    return path.join(assetDirectoryName(backupPath), `${hash}${extension}`);
  }

  function stage(source) {
    if (bySource.has(source)) return bySource.get(source);
    if (!isAbsolute(source)) {
      // Already relative: nothing to copy, keep the reference as it is.
      bySource.set(source, source);
      return source;
    }
    if (!fsImpl.existsSync(source)) {
      missing.push(source);
      bySource.set(source, source);
      return source;
    }
    const relative = relativeFor(source);
    const destination = path.join(path.dirname(backupPath), relative);
    fsImpl.mkdirSync(path.dirname(destination), { recursive: true });
    fsImpl.copyFileSync(source, destination);
    bySource.set(source, relative);
    copied.push({ source, relative, bytes: fsImpl.statSync(source).size });
    return relative;
  }

  function rewrite(games) {
    return (Array.isArray(games) ? games : []).map((game) => {
      const next = { ...game };
      for (const field of IMAGE_FIELDS) {
        const value = game?.[field];
        if (typeof value === "string" && value) next[field] = stage(value);
      }
      return next;
    });
  }

  return {
    assetDir,
    rewrite,
    report: () => ({ assetDir, copied, missing, exportedAt: now().toISOString() })
  };
}

// Restoring copies the assets back under the launcher's own asset directory so
// the live document keeps absolute paths it can read, and a later export is
// portable again.
function createPortableReader({ backupPath, userDataPath, fsImpl = fs }) {
  const assetDir = path.join(path.dirname(backupPath), assetDirectoryName(backupPath));
  const libraryRoot = path.join(userDataPath, "library");
  const restored = [];
  const missing = [];

  function resolve(value) {
    if (typeof value !== "string" || !value) return value || "";
    if (isAbsolute(value)) {
      if (fsImpl.existsSync(value)) return value;
      // An absolute path that is gone is reported, never invented.
      missing.push(value);
      return "";
    }
    const source = path.join(path.dirname(backupPath), value);
    if (!fsImpl.existsSync(source)) {
      missing.push(value);
      return "";
    }
    const extension = imageExtension(source) || ".jpg";
    const hash = crypto.createHash('sha256').update(fsImpl.readFileSync(source)).digest('hex');
    const destination = path.join(libraryRoot, "assets", `${hash}${extension}`);
    fsImpl.mkdirSync(path.dirname(destination), { recursive: true });
    fsImpl.copyFileSync(source, destination);
    restored.push({ source, destination });
    return destination;
  }

  function rewrite(games) {
    return (Array.isArray(games) ? games : []).map((game) => {
      const next = { ...game };
      for (const field of IMAGE_FIELDS) {
        if (typeof game?.[field] === "string" && game[field]) next[field] = resolve(game[field]);
      }
      return next;
    });
  }

  return {
    assetDir,
    rewrite,
    report: () => ({ restored, missing })
  };
}

module.exports = {
  collectReferencedImages,
  createPortableReader,
  createPortableWriter,
  imageExtension,
  isAbsolute,
  assetDirectoryName,
  IMAGE_FIELDS
};
