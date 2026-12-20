import { useEffect, useRef, useState } from "react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import { formatBytes } from "../../domain/gameUtils";
import type { LaunchCandidate, LaunchIconMetadata } from "../../domain/types";

function formatModifiedAt(value: number | null | undefined): string {
  return value && Number.isFinite(value) ? new Date(value).toLocaleString() : "修改时间未知";
}

export function BulkLaunchCandidateRow({
  candidate,
  selected,
  mergeSelected,
  alreadyInLibrary = false,
  radioName,
  onSelect,
  onMergeSelect
}: {
  candidate: LaunchCandidate;
  selected: boolean;
  mergeSelected: boolean;
  alreadyInLibrary?: boolean;
  radioName?: string;
  onSelect: (checked: boolean) => void;
  onMergeSelect: (checked: boolean) => void;
}) {
  const rowRef = useRef<HTMLDivElement>(null);
  const [metadata, setMetadata] = useState<LaunchIconMetadata | null>(null);
  const [metadataState, setMetadataState] = useState<"loading" | "ready" | "failed">("loading");

  useEffect(() => {
    let active = true;
    let observer: IntersectionObserver | undefined;
    const loadMetadata = () => {
      void getLauncherApi()
        .import.getLaunchIconMetadata(candidate.executablePath)
        .then((result) => {
          if (active) {
            setMetadata(result);
            setMetadataState("ready");
          }
        })
        .catch((error) => {
          console.warn("[bulk-import] icon metadata failed", normalizeApiError(error).message);
          if (active) {
            setMetadata(null);
            setMetadataState("failed");
          }
        });
    };

    const root = document.querySelector(".bulk-import-list");
    if (!rowRef.current || typeof IntersectionObserver === "undefined") {
      loadMetadata();
    } else {
      observer = new IntersectionObserver(
        (entries) => {
          if (!entries.some((entry) => entry.isIntersecting)) return;
          observer?.disconnect();
          loadMetadata();
        },
        { root, rootMargin: "160px" }
      );
      observer.observe(rowRef.current);
    }
    return () => {
      active = false;
      observer?.disconnect();
    };
  }, [candidate.executablePath]);

  const fileType =
    metadata?.fileType && metadata.fileType !== "UNKNOWN"
      ? metadata.fileType
      : candidate.executablePath.split(".").pop()?.toUpperCase() || "文件";

  const detailParts = [
    metadataState === "loading"
      ? "正在读取程序信息"
      : metadataState === "failed"
        ? "程序信息暂不可用，仍可导入"
        : metadata?.fileSize === null
          ? "大小未知"
          : metadata
            ? formatBytes(metadata.fileSize)
            : "",
    metadata ? formatModifiedAt(metadata.modifiedAt) : "",
    metadata?.targetPath ? `快捷方式目标：${metadata.targetPath}` : "",
    metadata?.shortcutError ? `快捷方式解析失败：${metadata.shortcutError}` : ""
  ].filter(Boolean);

  return (
    <div ref={rowRef} className="bulk-import-row">
      <label className={`bulk-import-item ${candidate.needsReview ? "review" : ""}`}>
        <input
          type={radioName ? "radio" : "checkbox"}
          name={radioName}
          checked={selected}
          onChange={(event) => onSelect(event.target.checked)}
        />
        {metadata?.iconDataUrl ? (
          <img className="launch-file-icon" src={metadata.iconDataUrl} alt="" draggable={false} />
        ) : (
          <span className="launch-file-icon fallback">
            {fileType === "LNK" ? "↗" : fileType === "BAT" || fileType === "CMD" ? ">_" : "◆"}
          </span>
        )}
        <span>
          <strong>
            {metadata?.fileName || candidate.executablePath.split(/[\\/]/).pop()}
            {alreadyInLibrary ? "（已在库中）" : ""}
          </strong>
          <small>
            {candidate.relativePath} · {fileType} ·{" "}
            {candidate.selectionReason || (candidate.recommended ? "推荐为默认启动项" : "需要确认")}
          </small>
          <small>{detailParts.join(" · ")}</small>
        </span>
      </label>
      <label className="bulk-merge-select">
        <input
          type="checkbox"
          checked={mergeSelected}
          onChange={(event) => onMergeSelect(event.target.checked)}
        />
        <span>合并</span>
      </label>
    </div>
  );
}
