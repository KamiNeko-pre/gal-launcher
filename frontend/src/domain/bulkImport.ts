import type { Game, LaunchCandidate, LaunchScanOptions, PickedLaunchFile } from "./types";

export function bulkPathKey(filePath: string): string {
  return String(filePath || "")
    .replaceAll("/", "\\")
    .replace(/[\\]+$/, "")
    .toLocaleLowerCase();
}

export function bulkCandidateFolderKey(installPath: string): string {
  return bulkPathKey(installPath);
}

export const DEFAULT_SCAN_DEPTH = 12;

export const SCAN_DEPTH_PRESETS: readonly { value: number; label: string }[] = [
  { value: 4, label: "浅层（4 层）" },
  { value: 12, label: "标准（12 层，推荐）" },
  { value: 20, label: "深度（20 层）" }
];

export function gameHasLaunchPath(game: Game, filePath: string, launchTargetPath?: string): boolean {
  const key = bulkPathKey(filePath);
  const targetKey = bulkPathKey(launchTargetPath || "");
  if (!key && !targetKey) return false;
  const gameKeys = [
    game.executablePath || "",
    game.launchTargetPath || "",
    ...(game.alternateLaunchPaths || [])
  ]
    .map(bulkPathKey)
    .filter(Boolean);
  return gameKeys.some((k) => (key && k === key) || (targetKey && k === targetKey));
}

export function findExistingGameForGroup(
  games: readonly Game[],
  candidates: readonly Pick<LaunchCandidate, "executablePath" | "installPath" | "launchTargetPath">[]
): Game | undefined {
  for (const c of candidates) {
    const byLaunch = games.find((g) => gameHasLaunchPath(g, c.executablePath, c.launchTargetPath));
    if (byLaunch) return byLaunch;
  }
  const folderKeys = new Set(
    candidates.map((c) => bulkCandidateFolderKey(c.installPath)).filter(Boolean)
  );
  if (!folderKeys.size) return undefined;
  return games.find(
    (g) => !g.archived && Boolean(g.installPath) && folderKeys.has(bulkCandidateFolderKey(g.installPath || ""))
  );
}

export function increasedLaunchScanOptions(options: LaunchScanOptions = {}): LaunchScanOptions {
  return {
    maxDepth: Math.max((options.maxDepth ?? DEFAULT_SCAN_DEPTH) + 8, 20),
    maxFiles: Math.max((options.maxFiles ?? 12000) * 2, 24000),
    maxGameFolders: Math.max((options.maxGameFolders ?? 4000) * 2, 8000),
    maxDurationMs: Math.max((options.maxDurationMs ?? 180000) * 2, 360000)
  };
}

export function deriveSplitCandidateTitle(candidate: Pick<LaunchCandidate, "title" | "executablePath" | "installPath" | "workingDirectory">): string {
  const workDir = String(candidate.workingDirectory || "").replaceAll("/", "\\").replace(/[\\]+$/, "");
  const installDir = String(candidate.installPath || "").replaceAll("/", "\\").replace(/[\\]+$/, "");
  if (workDir && bulkPathKey(workDir) !== bulkPathKey(installDir)) {
    const folderName = workDir.split("\\").pop()?.trim();
    if (folderName) return folderName;
  }
  const fileName = String(candidate.executablePath || "").replaceAll("/", "\\").split("\\").pop() || "";
  const stem = fileName.replace(/\.[^.]+$/, "").trim();
  return stem || candidate.title;
}

export function buildBulkImportPayload(
  groups: readonly LaunchCandidateGroup[],
  selectedPaths: readonly string[],
  splitGroupIds: readonly string[]
): PickedLaunchFile[] {
  const selectedSet = new Set(selectedPaths.map(bulkPathKey));
  const splitSet = new Set(splitGroupIds);
  const chosen: PickedLaunchFile[] = [];

  for (const group of groups) {
    const groupSelected = group.candidates.filter((c) => selectedSet.has(bulkPathKey(c.executablePath)));
    if (!groupSelected.length) continue;

    if (splitSet.has(group.id) || group.candidates.length === 1) {
      const isSplitMulti = splitSet.has(group.id) && group.candidates.length > 1;
      for (const candidate of groupSelected) {
        chosen.push(
          isSplitMulti
            ? {
                ...candidate,
                title: deriveSplitCandidateTitle(candidate),
                installPath: candidate.workingDirectory || candidate.installPath,
                dedupeByFolder: false
              }
            : { ...candidate, dedupeByFolder: true }
        );
      }
      continue;
    }

    const primary = groupSelected[0];
    const primaryKey = bulkPathKey(primary.executablePath);
    const alternateLaunchPaths = group.candidates
      .map((c) => c.executablePath)
      .filter((p) => bulkPathKey(p) !== primaryKey);
    chosen.push({
      ...primary,
      alternateLaunchPaths: alternateLaunchPaths.length ? alternateLaunchPaths : undefined,
      dedupeByFolder: true
    });
  }

  return chosen;
}

export interface LaunchCandidateGroup {
  id: string;
  merged: boolean;
  candidates: LaunchCandidate[];
}

export function groupLaunchCandidates(
  candidates: readonly LaunchCandidate[],
  mergedGroups: readonly (readonly string[])[] = []
): LaunchCandidateGroup[] {
  const mergedLookup = new Map<string, string>();
  mergedGroups.forEach((group, idx) => {
    const groupId = `merged:${idx}`;
    for (const exe of group) mergedLookup.set(bulkPathKey(exe), groupId);
  });

  const groups = new Map<string, LaunchCandidateGroup>();
  for (const candidate of candidates) {
    const key = bulkPathKey(candidate.executablePath);
    const mergedId = mergedLookup.get(key);
    const folderId = mergedId || bulkCandidateFolderKey(candidate.installPath) || key;
    const existing = groups.get(folderId);
    if (existing) {
      existing.candidates.push(candidate);
    } else {
      groups.set(folderId, {
        id: folderId,
        merged: Boolean(mergedId),
        candidates: [candidate]
      });
    }
  }
  return Array.from(groups.values());
}
