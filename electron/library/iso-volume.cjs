const path = require("node:path");

function key(value) {
  return String(value || "").replace(/[\\/]+/g, "\\").replace(/^\\+|\\+$/g, "").toLocaleLowerCase();
}

function resolveIsoVolume({ volumes = [], relativePath, volumeIndex, volumeLabel = "", volumeFileSystem = "", entries = [], fileExists = () => false } = {}) {
  const candidates = (Array.isArray(volumes) ? volumes : []).filter(volume => volume?.rootPath);
  if (!candidates.length) return null;
  const relativeKey = key(relativePath);
  const labelKey = key(volumeLabel);
  const fileSystemKey = key(volumeFileSystem);
  let narrowed = candidates;
  if (labelKey) {
    const byLabel = narrowed.filter(volume => key(volume.label) === labelKey);
    if (byLabel.length) narrowed = byLabel;
  }
  if (fileSystemKey) {
    const byFileSystem = narrowed.filter(volume => key(volume.fileSystem) === fileSystemKey);
    if (byFileSystem.length) narrowed = byFileSystem;
  }

  const hasEntry = volume => (Array.isArray(entries) && entries.some(entry =>
    !entry.isDirectory && entry.volumeIndex === volume.index && key(entry.relativePath) === relativeKey
  )) || Boolean(relativeKey && fileExists(path.win32.join(String(volume.rootPath), String(relativePath).replace(/\//g, "\\"))));
  const matching = narrowed.filter(hasEntry);
  if (matching.length === 1) return matching[0];
  // A label/file-system pair narrows the identity, but it does not prove
  // that the saved relative path still exists on that volume. Refuse to
  // launch until the path itself is confirmed so a changed disc cannot start
  // a similarly named file from the wrong volume.
  if (narrowed.length === 1 && hasEntry(narrowed[0])) return narrowed[0];

  // An old record may not have a label or file-system identity. The index is
  // only safe when it is the sole remaining volume with the requested path.
  const indexed = narrowed.filter(volume => Number(volume.index) === Number(volumeIndex));
  return indexed.length === 1 && matching.length === 0 && hasEntry(indexed[0]) ? indexed[0] : null;
}

module.exports = { resolveIsoVolume };
