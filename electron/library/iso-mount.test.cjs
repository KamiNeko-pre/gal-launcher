const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { createIsoMountManager, shouldRecordPlayTime } = require("./iso-mount.cjs");

const ISO_PATH = "D:\\Games\\disc image.iso";

function fakeFs(imagePath = ISO_PATH) {
  return {
    existsSync: value => value.toLowerCase() === imagePath.toLowerCase(),
    statSync: value => {
      if (value.toLowerCase() !== imagePath.toLowerCase()) throw Object.assign(new Error('missing'), { code: 'ENOENT' });
      return { isFile: () => true };
    }
  };
}

function fakePowerShell(respond) {
  const requests = [];
  const argv = [];
  const execFileImpl = (file, args, _options, callback) => {
    assert.equal(file, "powershell.exe");
    argv.push(args);
    const index = args.indexOf("-RequestBase64");
    assert.notEqual(index, -1, "the script receives a base64 JSON parameter");
    const request = JSON.parse(Buffer.from(args[index + 1], "base64").toString("utf8"));
    requests.push(request);
    const response = respond(request, requests.length - 1);
    callback(null, JSON.stringify(response));
  };
  return { execFileImpl, requests, argv };
}

test("an ISO already mounted before this request is never claimed or dismounted", async () => {
  const shell = fakePowerShell(() => ({
    ok: true,
    attachedBefore: true,
    attachedAfter: true,
    mountedByUs: false,
    volumes: [{ driveLetter: "E", label: "Game Disc" }],
    entries: [{ name: "setup.exe", isDirectory: false, extension: ".exe" }]
  }));
  const manager = createIsoMountManager({ execFileImpl: shell.execFileImpl, fsImpl: fakeFs(), platform: "win32" });

  const mount = await manager.mountIso(ISO_PATH, { purpose: "installer" });
  assert.equal(mount.mountedByUs, false);
  assert.equal(mount.purpose, "installer");
  assert.equal(mount.shouldRecordPlayTime, false);
  assert.deepEqual(mount.entries.map(entry => entry.name), ["setup.exe"]);
  await manager.release(mount.leaseId);

  assert.deepEqual(shell.requests.map(request => request.action), ["mount"]);
});

test("a mount created by this manager stays mounted until its last local lease is released", async () => {
  const shell = fakePowerShell(request => request.action === "mount"
    ? { ok: true, attachedBefore: false, attachedAfter: true, mountedByUs: true, volumes: [], entries: [] }
    : { ok: true, attached: false });
  const manager = createIsoMountManager({ execFileImpl: shell.execFileImpl, fsImpl: fakeFs(), platform: "win32" });

  const first = await manager.mountIso(ISO_PATH, { purpose: "game" });
  const second = await manager.mountIso(ISO_PATH, { purpose: "data-disc" });
  assert.equal(first.mountedByUs, true);
  assert.equal(second.mountedByUs, true);
  assert.notEqual(first.leaseId, second.leaseId);
  assert.deepEqual(new Set(manager.leaseIds()), new Set([first.leaseId, second.leaseId]));
  assert.equal(shell.requests.filter(request => request.action === "mount").length, 1);

  await manager.release(first.leaseId);
  assert.equal(shell.requests.filter(request => request.action === "dismount").length, 0);
  await manager.release(second.leaseId);
  assert.equal(shell.requests.filter(request => request.action === "dismount").length, 1);
  assert.equal(shell.requests[1].path, ISO_PATH);
  assert.equal(shell.requests[1].force, undefined);
});

test("manager instances using the same Windows helper share mount ownership", async () => {
  const shell = fakePowerShell(request => request.action === "mount"
    ? { ok: true, attachedBefore: false, attachedAfter: true, mountedByUs: true, volumes: [], entries: [] }
    : { ok: true, attached: false });
  const options = { execFileImpl: shell.execFileImpl, fsImpl: fakeFs(), platform: "win32" };
  const firstManager = createIsoMountManager(options);
  const secondManager = createIsoMountManager(options);

  const first = await firstManager.mountIso(ISO_PATH, { purpose: "game" });
  const second = await secondManager.mountIso(ISO_PATH, { purpose: "data-disc" });
  await firstManager.release(first.leaseId);
  assert.equal(shell.requests.filter(request => request.action === "dismount").length, 0);
  await secondManager.release(second.leaseId);
  assert.equal(shell.requests.filter(request => request.action === "dismount").length, 1);
});

test("a failed dismount retains its lease so cleanup can be retried safely", async () => {
  let dismountAttempts = 0;
  const shell = fakePowerShell(request => request.action === "mount"
    ? { ok: true, attachedBefore: false, attachedAfter: true, mountedByUs: true, volumes: [], entries: [] }
    : (++dismountAttempts === 1
      ? { ok: false, error: "媒体仍在使用" }
      : { ok: true, attached: false }));
  const manager = createIsoMountManager({ execFileImpl: shell.execFileImpl, fsImpl: fakeFs(), platform: "win32" });
  const mount = await manager.mountIso(ISO_PATH, { purpose: "game" });

  await assert.rejects(manager.release(mount.leaseId), /媒体仍在使用/);
  assert.equal(await manager.release(mount.leaseId), true);
  assert.equal(dismountAttempts, 2);
});

test("only a playable game ISO is eligible for play-time tracking", () => {
  assert.equal(shouldRecordPlayTime("game"), true);
  assert.equal(shouldRecordPlayTime("installer"), false);
  assert.equal(shouldRecordPlayTime("data-disc"), false);
  assert.equal(shouldRecordPlayTime("unknown"), false);
  assert.equal(shouldRecordPlayTime("emulator"), false);
});

test("rejects non-ISO, relative, and unavailable image paths before invoking Windows", async () => {
  let calls = 0;
  const manager = createIsoMountManager({
    execFileImpl: (...args) => { calls++; args.at(-1)(null, "{}"); },
    fsImpl: fakeFs(),
    platform: "win32"
  });

  await assert.rejects(manager.mountIso("D:\\Games\\disc.exe"), error => error.code === "invalid_iso");
  await assert.rejects(manager.mountIso("disc.iso"), error => error.code === "invalid_path");
  await assert.rejects(manager.mountIso("E:\\missing.iso"), error => error.code === "not_found");
  assert.equal(calls, 0);
});

test("passes Unicode and shell metacharacters only inside the base64 JSON request", async () => {
  const imagePath = 'D:\\游戏目录\\A & "B"\\disc.iso';
  const shell = fakePowerShell(request => ({
    ok: true,
    attachedBefore: true,
    attachedAfter: true,
    mountedByUs: false,
    volumes: [],
    entries: []
  }));
  const manager = createIsoMountManager({ execFileImpl: shell.execFileImpl, fsImpl: fakeFs(imagePath), platform: "win32" });

  const mount = await manager.mountIso(imagePath);

  assert.equal(shell.requests[0].path, imagePath);
  assert.equal(JSON.stringify(shell.argv[0]).includes(imagePath), false);
  await manager.release(mount.leaseId);
});

test("PowerShell helper uses image cmdlets without running files or force-dismounting", () => {
  const script = fs.readFileSync(path.join(__dirname, "iso-mount.ps1"), "utf8");
  assert.match(script, /Mount-DiskImage/);
  assert.match(script, /Dismount-DiskImage/);
  assert.match(script, /RequestBase64/);
  assert.doesNotMatch(script, /Start-Process|Invoke-Item|\bautorun\b/i);
  assert.doesNotMatch(script, /Dismount-DiskImage[^\r\n]*-Force/i);
});
