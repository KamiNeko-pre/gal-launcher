const test = require("node:test");
const assert = require("node:assert/strict");

const {
  LAUNCH_FILE_TYPES,
  buildLaunchIconPlan,
  readLaunchIconMetadata,
} = require("./launch-icons.cjs");

function fakeIcon(dataUrl) {
  return {
    isEmpty: () => false,
    toDataURL: () => dataUrl,
  };
}

test("EXE plan prefers the executable's own icon and exposes read-only file metadata", () => {
  const result = buildLaunchIconPlan("D:\\Games\\星之梦\\game.exe", {
    fsImpl: {
      statSync: () => ({ size: 1234, mtimeMs: 4567 }),
      existsSync: () => true,
    },
  });

  assert.equal(LAUNCH_FILE_TYPES.exe.fileType, "EXE");
  assert.equal(result.kind, "exe");
  assert.equal(result.fileName, "game.exe");
  assert.equal(result.iconCandidates[0], "D:\\Games\\星之梦\\game.exe");
  assert.equal(result.iconPlan.primary.source, "exe-file");
  assert.equal(result.fileSize, 1234);
  assert.equal(result.modifiedAt, 4567);
});

test("LNK plan reads the shortcut target and tries the target icon first", () => {
  const calls = [];
  const result = buildLaunchIconPlan("D:\\Games\\星之梦.lnk", {
    fsImpl: { existsSync: (value) => value === "D:\\Games\\星之梦\\game.exe" },
    shellImpl: {
      readShortcutLink: (value) => {
        calls.push(value);
        return {
          target: "D:\\Games\\星之梦\\game.exe",
          args: "--fullscreen",
          cwd: "D:\\Games\\星之梦",
        };
      },
    },
  });

  assert.deepEqual(calls, ["D:\\Games\\星之梦.lnk"]);
  assert.equal(result.kind, "shortcut");
  assert.equal(result.targetPath, "D:\\Games\\星之梦\\game.exe");
  assert.equal(result.targetArguments, "--fullscreen");
  assert.equal(result.targetWorkingDirectory, "D:\\Games\\星之梦");
  assert.deepEqual(result.iconCandidates, [
    "D:\\Games\\星之梦\\game.exe",
    "D:\\Games\\星之梦.lnk",
  ]);
  assert.equal(result.iconPlan.primary.source, "shortcut-target");
  assert.equal(result.iconPlan.fallback.source, "shortcut-file");
});

test("invalid LNK target falls back to the shortcut file without executing it", () => {
  const calls = [];
  const result = buildLaunchIconPlan("D:\\Games\\missing.lnk", {
    fsImpl: { existsSync: () => false },
    shellImpl: {
      readShortcutLink: () => ({ target: "D:\\Games\\missing.exe", args: "--unsafe?" }),
    },
  });

  assert.equal(result.targetPath, "D:\\Games\\missing.exe");
  assert.deepEqual(result.iconCandidates, ["D:\\Games\\missing.lnk"]);
  assert.equal(result.iconPlan.primary.source, "shortcut-file");
  assert.equal(result.fallbackIcon, "shortcut");
  assert.equal(calls.length, 0);
});

test("BAT and CMD use file-association icons and have script fallbacks", () => {
  for (const extension of ["bat", "cmd"]) {
    const result = buildLaunchIconPlan(`D:\\Games\\start.${extension}`, {
      fsImpl: { existsSync: () => true },
    });
    assert.equal(result.kind, "script");
    assert.equal(result.fileType, extension.toUpperCase());
    assert.deepEqual(result.iconCandidates, [`D:\\Games\\start.${extension}`]);
    assert.equal(result.iconPlan.primary.source, "script-association");
    assert.equal(result.fallbackIcon, "script");
  }
});

test("unsupported files return a generic fallback plan without probing an icon", () => {
  const result = buildLaunchIconPlan("D:\\Games\\readme.txt", {
    fsImpl: { existsSync: () => true },
    shellImpl: { readShortcutLink: () => { throw new Error("must not read") } },
  });

  assert.equal(result.kind, "unknown");
  assert.equal(result.iconCandidates.length, 0);
  assert.equal(result.iconPlan.primary, null);
  assert.equal(result.fallbackIcon, "file");
});

test("successful icon read returns a serializable icon payload", async () => {
  const requested = [];
  const result = await readLaunchIconMetadata("D:\\Games\\game.exe", {
    fsImpl: { existsSync: () => true },
    getFileIcon: async (filePath, options) => {
      requested.push({ filePath, options });
      return fakeIcon("data:image/png;base64,ZmFrZQ==");
    },
  });

  assert.deepEqual(requested, [{ filePath: "D:\\Games\\game.exe", options: { size: "normal" } }]);
  assert.equal(result.iconDataUrl, "data:image/png;base64,ZmFrZQ==");
  assert.equal(result.iconSource, "exe-file");
  assert.equal(result.iconFallback, false);
  assert.deepEqual(result.icon.attemptedPaths, ["D:\\Games\\game.exe"]);
});

test("LNK icon resolution uses the target first and only falls back to the link", async () => {
  const requested = [];
  const result = await readLaunchIconMetadata("D:\\Games\\game.lnk", {
    fsImpl: { existsSync: (value) => value.endsWith("game.exe") },
    shellImpl: {
      readShortcutLink: () => ({ target: "D:\\Games\\game.exe" }),
    },
    getFileIcon: async (filePath) => {
      requested.push(filePath);
      if (filePath.endsWith("game.exe")) throw new Error("target icon unavailable");
      return fakeIcon("data:image/png;base64,bGluaw==");
    },
  });

  assert.deepEqual(requested, ["D:\\Games\\game.exe", "D:\\Games\\game.lnk"]);
  assert.equal(result.iconDataUrl, "data:image/png;base64,bGluaw==");
  assert.equal(result.iconSource, "shortcut-file");
  assert.equal(result.iconFallback, false);
  assert.deepEqual(result.icon.attemptedPaths, ["D:\\Games\\game.exe", "D:\\Games\\game.lnk"]);
  assert.deepEqual(result.icon.errors, [{ path: "D:\\Games\\game.exe", message: "target icon unavailable" }]);
});

test("icon failures never block import and return a deterministic fallback data URL", async () => {
  const result = await readLaunchIconMetadata("D:\\Games\\start.bat", {
    fsImpl: { existsSync: () => true },
    getFileIcon: async () => { throw new Error("icon provider failed"); },
  });

  assert.equal(result.iconFallback, true);
  assert.equal(result.iconSource, "fallback");
  assert.equal(result.iconDataUrl.startsWith("data:image/svg+xml,"), true);
  assert.equal(result.icon.fallbackKind, "script");
  assert.deepEqual(result.icon.errors, [{ path: "D:\\Games\\start.bat", message: "icon provider failed" }]);
});

test("empty native images are treated as failures and use the caller fallback", async () => {
  const result = await readLaunchIconMetadata("D:\\Games\\game.exe", {
    fsImpl: { existsSync: () => true },
    getFileIcon: async () => ({ isEmpty: () => true, toDataURL: () => "" }),
    fallbackIconDataUrl: "data:image/svg+xml,custom",
  });

  assert.equal(result.iconFallback, true);
  assert.equal(result.iconDataUrl, "data:image/svg+xml,custom");
  assert.deepEqual(result.icon.errors, [{ path: "D:\\Games\\game.exe", message: "empty icon" }]);
});
