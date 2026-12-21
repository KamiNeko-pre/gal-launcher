const test = require("node:test");
const assert = require("node:assert/strict");
const path = require("node:path");
const {
  collectReferencedImages,
  createPortableReader,
  createPortableWriter,
  imageExtension,
  isAbsolute
} = require("./portable-backup.cjs");

function memoryFs(initial = {}) {
  const files = new Map(Object.entries(initial));
  const state = { copies: [] };
  return {
    files,
    state,
    existsSync: file => files.has(file),
    mkdirSync() {},
    copyFileSync(from, to) {
      if (!files.has(from)) throw new Error(`ENOENT: ${from}`);
      state.copies.push([from, to]);
      files.set(to, files.get(from));
    },
    statSync: file => ({ size: (files.get(file) || "").length }),
    readFileSync: file => {
      if (!files.has(file)) throw new Error(`ENOENT: ${file}`);
      return files.get(file);
    }
  };
}

const BACKUP = "C:\\backup\\gal-2026-09-29.json";
const USER_DATA = "C:\\appdata\\gal-launcher";

test('equal-length source paths with the same filename keep distinct image bytes', () => {
  const left='C:\\left\\cover.jpg', right='C:\\rite\\cover.jpg';
  const fsImpl=memoryFs({[left]:'first image',[right]:'second image'});
  const writer=createPortableWriter({backupPath:BACKUP,userDataPath:USER_DATA,fsImpl});
  const games=writer.rewrite([{id:'a',coverPath:left,backgroundPath:left},{id:'b',coverPath:right}]);
  assert.notEqual(games[0].coverPath,games[1].coverPath);
  assert.equal(games[0].coverPath,games[0].backgroundPath);
  const reader=createPortableReader({backupPath:BACKUP,userDataPath:USER_DATA,fsImpl});
  const restored=reader.rewrite(games);
  assert.equal(fsImpl.readFileSync(restored[0].coverPath),'first image');
  assert.equal(fsImpl.readFileSync(restored[1].coverPath),'second image');
});

test("absolute and relative paths are told apart without guessing", () => {
  assert.equal(isAbsolute("C:\\games\\cover.jpg"), true);
  assert.equal(isAbsolute("D:/games/cover.jpg"), true);
  assert.equal(isAbsolute("gal-2026-09-29.assets/abc.jpg"), false);
  assert.equal(isAbsolute(""), false);
  assert.equal(isAbsolute(null), false);
});

test("only real image extensions are accepted as images", () => {
  assert.equal(imageExtension("a/b/c.JPG"), ".jpg");
  assert.equal(imageExtension("a/b/c.webp"), ".webp");
  assert.equal(imageExtension("a/b/c.txt"), "");
  assert.equal(imageExtension(""), "");
});

test("every distinct referenced image is collected once, with its users", () => {
  const images = collectReferencedImages([
    { id: "g1", coverPath: "C:\\a.jpg", backgroundPath: "C:\\a.jpg" },
    { id: "g2", coverPath: "C:\\a.jpg" },
    { id: "g3", coverPath: "C:\\b.png" }
  ]);
  const byPath = new Map(images.map(image => [image.source, image]));
  assert.equal(images.length, 2);
  assert.equal(byPath.get("C:\\a.jpg").usedBy.length, 3);
  assert.deepEqual(byPath.get("C:\\b.png").usedBy, [{ gameId: "g3", field: "coverPath" }]);
});

// DATA-10: the point of this feature. An export that only writes JSON leaves
// every cover pointing at the old machine.
test("export copies referenced images and rewrites them to relative references", () => {
  const fsImpl = memoryFs({ "C:\\games\\a.jpg": "AAA", "C:\\games\\b.png": "BB" });
  const writer = createPortableWriter({ backupPath: BACKUP, userDataPath: USER_DATA, fsImpl });
  const games = writer.rewrite([
    { id: "g1", coverPath: "C:\\games\\a.jpg", backgroundPath: "C:\\games\\b.png" }
  ]);
  const report = writer.report();

  assert.equal(report.copied.length, 2);
  assert.equal(report.missing.length, 0);
  assert.ok(games[0].coverPath.startsWith("gal-2026-09-29.assets"), games[0].coverPath);
  assert.equal(isAbsolute(games[0].coverPath), false);
  // The bytes actually landed next to the backup.
  assert.ok(fsImpl.files.has(path.join("C:\\backup", games[0].coverPath)));
});

test("a cover shared by cover and background keeps one reference", () => {
  const fsImpl = memoryFs({ "C:\\games\\a.jpg": "AAA" });
  const writer = createPortableWriter({ backupPath: BACKUP, userDataPath: USER_DATA, fsImpl });
  const games = writer.rewrite([{ id: "g1", coverPath: "C:\\games\\a.jpg", backgroundPath: "C:\\games\\a.jpg" }]);
  assert.equal(games[0].coverPath, games[0].backgroundPath);
  assert.equal(writer.report().copied.length, 1);
});

test("the same image shared by two games is copied once", () => {
  const fsImpl = memoryFs({ "C:\\games\\a.jpg": "AAA" });
  const writer = createPortableWriter({ backupPath: BACKUP, userDataPath: USER_DATA, fsImpl });
  writer.rewrite([
    { id: "g1", coverPath: "C:\\games\\a.jpg" },
    { id: "g2", coverPath: "C:\\games\\a.jpg" }
  ]);
  assert.equal(writer.report().copied.length, 1);
});

test("a missing image is reported instead of silently dropped", () => {
  const fsImpl = memoryFs({});
  const writer = createPortableWriter({ backupPath: BACKUP, userDataPath: USER_DATA, fsImpl });
  const games = writer.rewrite([{ id: "g1", coverPath: "C:\\gone\\a.jpg" }]);
  const report = writer.report();
  assert.deepEqual(report.missing, ["C:\\gone\\a.jpg"]);
  // The reference is left intact so the user can still tell which file is gone.
  assert.equal(games[0].coverPath, "C:\\gone\\a.jpg");
});

test("already relative references are not copied again", () => {
  const fsImpl = memoryFs({});
  const writer = createPortableWriter({ backupPath: BACKUP, userDataPath: USER_DATA, fsImpl });
  const games = writer.rewrite([{ id: "g1", coverPath: "gal-2026-09-29.assets/x.jpg" }]);
  assert.equal(games[0].coverPath, "gal-2026-09-29.assets/x.jpg");
  assert.equal(writer.report().copied.length, 0);
  assert.equal(writer.report().missing.length, 0);
});

test("games without images are passed through untouched", () => {
  const fsImpl = memoryFs({});
  const writer = createPortableWriter({ backupPath: BACKUP, userDataPath: USER_DATA, fsImpl });
  const input = [{ id: "g1", title: "无图游戏" }];
  assert.deepEqual(writer.rewrite(input), input);
});

// Round trip is what makes a backup usable.
test("a round trip restores the images into the launcher's own asset directory", () => {
  const exportFs = memoryFs({ "C:\\games\\a.jpg": "AAA" });
  const writer = createPortableWriter({ backupPath: BACKUP, userDataPath: USER_DATA, fsImpl: exportFs });
  const exported = writer.rewrite([{ id: "g1", coverPath: "C:\\games\\a.jpg" }]);

  // The export directory contents become the import source.
  const importFs = memoryFs(Object.fromEntries(
    [...exportFs.files].filter(([file]) => file.startsWith("C:\\backup"))
  ));
  const reader = createPortableReader({ backupPath: BACKUP, userDataPath: USER_DATA, fsImpl: importFs });
  const restored = reader.rewrite(exported);

  assert.equal(isAbsolute(restored[0].coverPath), true);
  assert.ok(restored[0].coverPath.startsWith(path.join(USER_DATA, "library", "assets")));
  assert.equal(importFs.files.get(restored[0].coverPath), "AAA");
  assert.deepEqual(reader.report().missing, []);
});

test("restoring reports a missing asset instead of pointing at nothing", () => {
  const fsImpl = memoryFs({});
  const reader = createPortableReader({ backupPath: BACKUP, userDataPath: USER_DATA, fsImpl });
  const restored = reader.rewrite([{ id: "g1", coverPath: "gal-2026-09-29.assets/gone.jpg" }]);
  assert.equal(restored[0].coverPath, "");
  assert.deepEqual(reader.report().missing, ["gal-2026-09-29.assets/gone.jpg"]);
});

test("restoring an absolute path that still exists keeps it as is", () => {
  const fsImpl = memoryFs({ "C:\\games\\a.jpg": "AAA" });
  const reader = createPortableReader({ backupPath: BACKUP, userDataPath: USER_DATA, fsImpl });
  const restored = reader.rewrite([{ id: "g1", coverPath: "C:\\games\\a.jpg" }]);
  assert.equal(restored[0].coverPath, "C:\\games\\a.jpg");
  assert.equal(reader.report().restored.length, 0);
});

test("restoring an absolute path that no longer exists is reported", () => {
  const fsImpl = memoryFs({});
  const reader = createPortableReader({ backupPath: BACKUP, userDataPath: USER_DATA, fsImpl });
  const restored = reader.rewrite([{ id: "g1", coverPath: "C:\\old\\a.jpg" }]);
  assert.equal(restored[0].coverPath, "");
  assert.deepEqual(reader.report().missing, ["C:\\old\\a.jpg"]);
});

test("the asset directory name is derived from the backup file name", () => {
  const writer = createPortableWriter({
    backupPath: "C:\\out\\my library.json",
    userDataPath: USER_DATA,
    fsImpl: memoryFs({})
  });
  assert.equal(path.basename(writer.assetDir), "my library.assets");
});

test("an empty library exports and restores without touching the filesystem", () => {
  const fsImpl = memoryFs({});
  const writer = createPortableWriter({ backupPath: BACKUP, userDataPath: USER_DATA, fsImpl });
  assert.deepEqual(writer.rewrite([]), []);
  assert.deepEqual(writer.report().copied, []);
  assert.deepEqual(writer.report().missing, []);
});
