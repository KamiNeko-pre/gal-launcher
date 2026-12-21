const test = require("node:test");
const assert = require("node:assert/strict");
const { createSessionJournal } = require("./journal.cjs");

// A journal with rename support, so the staged-write path is exercised the same
// way it runs in the app.
function realFs() {
  const files = new Map();
  return {
    files,
    mkdirSync() {},
    readFileSync(file) {
      if (!files.has(file)) { const e = new Error("missing"); e.code = "ENOENT"; throw e; }
      return files.get(file);
    },
    writeFileSync(file, value) { files.set(file, value); },
    unlinkSync(file) { files.delete(file); },
    renameSync(from, to) { files.set(to, files.get(from)); files.delete(from); }
  };
}

test('journal mutations preserve corrupt and invalid existing bytes', () => {
  for (const contents of ['{broken', '[1,2]', 'null']) {
    const fsImpl = realFs();
    const journal = createSessionJournal({ getUserDataPath: () => 'C:\\blocked-journal', fsImpl });
    fsImpl.files.set(journal.filePath(), contents);
    for (const mutate of [() => journal.add('g', 's', '2026-01-01', 1), () => journal.remove('s'), () => journal.snapshot('s', 10)]) {
      assert.throws(mutate, /日志/);
      assert.equal(fsImpl.files.get(journal.filePath()), contents);
    }
  }
});

test("a session survives a normal write and can be read back", () => {
  const fsImpl = realFs();
  const journal = createSessionJournal({ getUserDataPath: () => "C:\\user", fsImpl });
  journal.add("g1", "s1", "2026-01-01T00:00:00.000Z", 1, { baselinePids: [7] });
  const { journal: read, damaged } = journal.readDiagnosed();
  assert.equal(damaged, false);
  assert.equal(read.s1.gameId, "g1");
  assert.deepEqual(read.s1.baselinePids, [7]);
});

test("a truncated write leaves the previous journal intact instead of destroying it", () => {
  const fsImpl = realFs();
  const journal = createSessionJournal({ getUserDataPath: () => "C:\\user", fsImpl });
  journal.add("g1", "s1", "2026-01-01T00:00:00.000Z", 1);
  journal.add("g2", "s2", "2026-01-01T00:00:00.000Z", 2);
  const target = journal.filePath();

  // A disk that accepts only part of the staged content must not be able to
  // replace the good file: this is the "2 hours became 0.4" loss path.
  const shortWrite = { ...fsImpl, writeFileSync(file, value) { files_write(file, String(value).slice(0, 5)); } };
  function files_write(file, value) { fsImpl.files.set(file, value); }
  const broken = createSessionJournal({ getUserDataPath: () => "C:\\user", fsImpl: shortWrite });

  assert.throws(() => broken.add("g3", "s3", "2026-01-01T00:00:00.000Z", 3));
  const after = JSON.parse(fsImpl.files.get(target));
  assert.equal(after.s1.gameId, "g1", "the earlier session must still be there");
  assert.equal(after.s2.gameId, "g2");
  assert.equal(after.s3, undefined, "the failed write must not be recorded");
});

test("a damaged journal is reported rather than silently treated as empty", () => {
  const fsImpl = realFs();
  const journal = createSessionJournal({ getUserDataPath: () => "C:\\user", fsImpl });
  fsImpl.files.set(journal.filePath(), "{ not json");

  const { journal: read, damaged, reason } = journal.readDiagnosed();
  assert.equal(damaged, true, "corruption must be visible to the caller");
  assert.match(reason, /unparseable/);
  assert.deepEqual(read, {});
});

test("a missing journal is a normal first run, not damage", () => {
  const fsImpl = realFs();
  const journal = createSessionJournal({ getUserDataPath: () => "C:\\user", fsImpl });
  const { journal: read, damaged } = journal.readDiagnosed();
  assert.equal(damaged, false);
  assert.deepEqual(read, {});
});

test("a journal holding an array is treated as damaged, not as a session map", () => {
  const fsImpl = realFs();
  const journal = createSessionJournal({ getUserDataPath: () => "C:\\user", fsImpl });
  fsImpl.files.set(journal.filePath(), "[1,2,3]");
  const { damaged, reason } = journal.readDiagnosed();
  assert.equal(damaged, true);
  assert.match(reason, /not an object/);
});

test("an unreadable journal reports damage instead of pretending there is none", () => {
  const fsImpl = realFs();
  const journal = createSessionJournal({
    getUserDataPath: () => "C:\\user",
    fsImpl: { ...fsImpl, readFileSync() { const e = new Error("denied"); e.code = "EACCES"; throw e; } }
  });
  const { damaged, reason } = journal.readDiagnosed();
  assert.equal(damaged, true);
  assert.match(reason, /unreadable/);
});
