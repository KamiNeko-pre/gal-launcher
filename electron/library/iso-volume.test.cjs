const test = require("node:test");
const assert = require("node:assert/strict");
const { resolveIsoVolume } = require("./iso-volume.cjs");

test("rebinds an ISO entry by volume identity when enumeration order changes", () => {
  const volumes = [
    { index: 0, label: "Data", fileSystem: "UDF", rootPath: "F:\\" },
    { index: 1, label: "Game", fileSystem: "UDF", rootPath: "G:\\" }
  ];
  const selected = resolveIsoVolume({
    volumes,
    relativePath: "bin\\start.exe",
    volumeIndex: 1,
    volumeLabel: "Game",
    entries: [],
    fileExists: value => value.toLowerCase() === "g:\\bin\\start.exe"
  });
  assert.equal(selected.rootPath, "G:\\");
});

test("does not guess when the same ISO path exists on multiple anonymous volumes", () => {
  const volumes = [
    { index: 0, label: "", fileSystem: "UDF", rootPath: "F:\\" },
    { index: 1, label: "", fileSystem: "UDF", rootPath: "G:\\" }
  ];
  const selected = resolveIsoVolume({
    volumes,
    relativePath: "start.exe",
    volumeIndex: 1,
    entries: [],
    fileExists: () => true
  });
  assert.equal(selected, null);
});

test("does not trust a unique volume identity when the saved entry is absent", () => {
  const selected = resolveIsoVolume({
    volumes: [{ index: 0, label: "Game", fileSystem: "UDF", rootPath: "F:\\" }],
    relativePath: "old\\start.exe",
    volumeIndex: 0,
    volumeLabel: "Game",
    volumeFileSystem: "UDF",
    entries: [],
    fileExists: () => false
  });
  assert.equal(selected, null);
});
