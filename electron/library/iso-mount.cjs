const fs = require("node:fs");
const path = require("node:path");
const { randomUUID } = require("node:crypto");
const { execFile } = require("node:child_process");

const PURPOSES = new Set(["game", "installer", "data-disc", "unknown", "emulator"]);
const registries = new WeakMap();

function normalizeImagePath(value, fsImpl, platform) {
  const imagePath = String(value || "").trim();
  if (!imagePath || !(platform === "win32" ? path.win32.isAbsolute(imagePath) : path.isAbsolute(imagePath))) {
    throw Object.assign(new Error("ISO 路径必须是绝对路径"), { code: "invalid_path" });
  }
  if (path.win32.extname(imagePath).toLowerCase() !== ".iso") {
    throw Object.assign(new Error("只支持 ISO 镜像文件"), { code: "invalid_iso" });
  }
  let stat;
  try { stat = fsImpl.statSync(imagePath); }
  catch (error) {
    if (error?.code === 'ENOENT') throw Object.assign(new Error("找不到 ISO 镜像文件"), { code: "not_found" });
    throw error;
  }
  if (!stat?.isFile()) {
    throw Object.assign(new Error("ISO 路径不是文件"), { code: "invalid_iso" });
  }
  return platform === "win32" ? path.win32.normalize(imagePath) : path.normalize(imagePath);
}

function imageKey(imagePath) {
  return path.win32.normalize(imagePath).replace(/\\+$/, "").toLowerCase();
}

function shouldRecordPlayTime(purpose) {
  return purpose === "game";
}

function registryFor(execFileImpl, helperPath, platform, timeoutMs) {
  let registryMap = registries.get(execFileImpl);
  if (!registryMap) {
    registryMap = new Map();
    registries.set(execFileImpl, registryMap);
  }
  const registryKey = `${path.resolve(helperPath)}\0${platform}\0${timeoutMs}`;
  let registry = registryMap.get(registryKey);
  if (!registry) {
    registry = { images: new Map(), leases: new Map(), locks: new Map() };
    registryMap.set(registryKey, registry);
  }
  return registry;
}

function invokePowerShell(request, {
  execFileImpl,
  helperPath,
  timeoutMs
}) {
  const requestBase64 = Buffer.from(JSON.stringify(request), "utf8").toString("base64");
  return new Promise((resolve, reject) => {
    execFileImpl("powershell.exe", [
      "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
      "-File", helperPath, "-RequestBase64", requestBase64
    ], { windowsHide: true, encoding: "utf8", timeout: timeoutMs, maxBuffer: 1024 * 1024 }, (processError, stdout = "") => {
      let result;
      try { result = JSON.parse(String(stdout).trim()); }
      catch {
        reject(new Error(`ISO 助手未返回有效结果：${processError?.message || "无法解析系统响应"}`));
        return;
      }
      if (processError || result?.ok !== true) {
        const error = new Error(result?.error || processError?.message || "ISO 系统操作失败");
        error.code = result?.code || "iso_operation_failed";
        reject(error);
        return;
      }
      resolve(result);
    });
  });
}

function createIsoMountManager({
  execFileImpl = execFile,
  fsImpl = fs,
  helperPath = path.join(__dirname, "iso-mount.ps1"),
  platform = process.platform,
  timeoutMs = 30000
} = {}) {
  const { images, leases, locks } = registryFor(execFileImpl, helperPath, platform, timeoutMs);

  async function withImageLock(key, operation) {
    const previous = locks.get(key) || Promise.resolve();
    let unlock;
    const current = new Promise(resolve => { unlock = resolve; });
    locks.set(key, current);
    await previous;
    try {
      return await operation();
    } finally {
      if (locks.get(key) === current) locks.delete(key);
      unlock();
    }
  }

  async function run(request) {
    return invokePowerShell(request, { execFileImpl, helperPath, timeoutMs });
  }

  function makeLease(record, purpose) {
    const leaseId = randomUUID();
    record.leaseIds.add(leaseId);
    leases.set(leaseId, { key: record.key, purpose });
    return {
      leaseId,
      imagePath: record.imagePath,
      mountedByUs: record.mountedByUs,
      volumes: record.volumes,
      entries: record.entries,
      listingTruncated: record.listingTruncated,
      warnings: record.warnings,
      purpose,
      shouldRecordPlayTime: shouldRecordPlayTime(purpose)
    };
  }

  async function mountIso(value, { purpose = "unknown" } = {}) {
    if (platform !== "win32") {
      throw Object.assign(new Error("ISO 挂载仅支持 Windows"), { code: "unsupported_platform" });
    }
    if (!PURPOSES.has(purpose)) {
      throw Object.assign(new Error("未知的 ISO 用途"), { code: "invalid_purpose" });
    }
    const imagePath = normalizeImagePath(value, fsImpl, platform);
    const key = imageKey(imagePath);
    return withImageLock(key, async () => {
      let record = images.get(key);
      if (!record) {
        const mounted = await run({ action: "mount", path: imagePath });
        if (mounted.attachedAfter !== true) {
          throw Object.assign(new Error("Windows 未能挂载 ISO 镜像"), { code: "mount_failed" });
        }
        record = {
          key,
          imagePath,
          mountedByUs: mounted.attachedBefore === false && mounted.mountedByUs === true,
          volumes: Array.isArray(mounted.volumes) ? mounted.volumes : [],
          entries: Array.isArray(mounted.entries) ? mounted.entries : [],
          listingTruncated: mounted.listingTruncated === true,
          warnings: Array.isArray(mounted.warnings) ? mounted.warnings : [],
          leaseIds: new Set()
        };
        images.set(key, record);
      }
      return makeLease(record, purpose);
    });
  }

  async function release(leaseId) {
    const lease = leases.get(String(leaseId || ""));
    if (!lease) return false;
    return withImageLock(lease.key, async () => {
      const currentLease = leases.get(String(leaseId));
      const record = images.get(lease.key);
      if (!currentLease || !record) return false;

      if (record.mountedByUs && record.leaseIds.size === 1) {
        // Dismount-DiskImage is deliberately called without -Force. If Windows
        // reports an open/in-use volume, retain the lease so cleanup can retry.
        await run({ action: "dismount", path: record.imagePath });
        record.leaseIds.delete(String(leaseId));
        leases.delete(String(leaseId));
        images.delete(lease.key);
        return true;
      }

      record.leaseIds.delete(String(leaseId));
      leases.delete(String(leaseId));
      if (record.leaseIds.size === 0) images.delete(lease.key);
      return true;
    });
  }

  function leaseIds() {
    return [...leases.keys()];
  }

  return { mountIso, release, leaseIds };
}

module.exports = { createIsoMountManager, shouldRecordPlayTime };
