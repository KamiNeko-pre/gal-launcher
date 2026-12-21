import { bulkPathKey } from "../../domain/bulkImport";
import type { LaunchScanResult, LaunchScanItem } from "../../domain/types";

export function scanIssueHint(code: string): string {
  switch (code) {
    case "depth-limit": return "尚未进入这个子目录。可提高上限重扫此目录，或在添加游戏中直接选择更深一层的目录。";
    case "folder-limit": case "file-limit": case "time-limit": return "这是未扫完，不是没有游戏。可放宽上限后只重扫本目录。";
    case "unreadable-directory": case "unreadable-root": case "inaccessible": return "用资源管理器打开这个路径，确认磁盘已连接、目录存在且当前账户有读取权限，再重试。";
    case "symbolic-link": return "不会自动跟随链接；要导入其中的游戏，请直接扫描链接指向的真实目录。";
    default: return "";
  }
}

// Keep selections outside a targeted retry and don't discard already discovered files on a failed/cancelled retry.
export function mergeScanRetry(old: LaunchScanResult, fresh: LaunchScanResult, roots: string[]): LaunchScanResult {
  const targets = roots.map(bulkPathKey);
  const within = (path: string) => {
    const key = bulkPathKey(path);
    return targets.some((root) => key === root || key.startsWith(root + "\\"));
  };
  const full = !fresh.cancelled && !fresh.limitReached && !fresh.items.some((i) =>
    i.issues.some((issue) => ["unreadable-directory", "unreadable-root", "inaccessible"].includes(issue.code)));
  const oldCandidates = old.candidates.filter((c) => !full || !within(c.executablePath));
  const candidates = new Map(oldCandidates.map((c) => [bulkPathKey(c.executablePath), c]));
  for (const c of fresh.candidates) candidates.set(bulkPathKey(c.executablePath), c);
  const items = new Map<string, LaunchScanItem>();
  for (const item of old.items) {
    if (full && within(item.path)) continue;
    if (!full) { items.set(bulkPathKey(item.path), item); continue; }
    const issues = item.issues.filter((i) => !within(i.path));
    const candidatePaths = item.candidatePaths.filter((p) => !within(p));
    const isoPaths = item.isoPaths.filter((p) => !within(p));
    const status = item.status === "incomplete" && !issues.length
      ? candidatePaths.length ? "needs-review" : isoPaths.length ? "iso" : "no-launch-file"
      : item.status;
    items.set(bulkPathKey(item.path), { ...item, candidatePaths, isoPaths, issues, status });
  }
  for (const item of fresh.items) items.set(bulkPathKey(item.path), item);
  const mergedItems = [...items.values()];
  const completeRoots = (old.rootPaths?.length ? old.rootPaths : [old.rootPath]).every(within);
  return {
    ...fresh, lastScanOnly: true, rootPaths: old.rootPaths, rootPath: old.rootPath,
    items: mergedItems, candidates: [...candidates.values()],
    cancelled: fresh.cancelled || (!completeRoots && old.cancelled),
    limitReached: mergedItems.some((i) => i.issues.some((q) => q.code.endsWith("-limit"))),
    timeLimitReached: mergedItems.some((i) => i.issues.some((q) => q.code === "time-limit")),
    needsReviewCount: new Set([...candidates.values()].filter((c) => c.needsReview).map((c) => bulkPathKey(c.installPath))).size
  };
}
