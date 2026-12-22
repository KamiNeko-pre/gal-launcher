import { useEffect, useState } from "react";
import { BookmarkPlus, Download, FolderTree, Play, Search, X } from "lucide-react";
import { DEFAULT_SCAN_DEPTH, SCAN_DEPTH_PRESETS } from "../../domain/bulkImport";
import type { MetadataQueueTask } from "../../domain/types";

export function ImportMethodModal({
  isOpen,
  scanning,
  creatingWishlist,
  scanDepth = DEFAULT_SCAN_DEPTH,
  onScanDepthChange,
  reviewTasks,
  unmatchedTasks = [],
  failedTasks,
  onClose,
  onPickSingleFile,
  onStartFolderScan,
  onRebindRoot,
  onPickIso,
  onOpenSteamImport,
  onCreateWishlistGame,
  onOpenReview,
  onOpenUnmatched,
  onRetryFailures
}: {
  isOpen: boolean;
  scanning: boolean;
  creatingWishlist?: boolean;
  scanDepth?: number;
  onScanDepthChange?: (depth: number) => void;
  reviewTasks: MetadataQueueTask[];
  unmatchedTasks?: MetadataQueueTask[];
  failedTasks: MetadataQueueTask[];
  onClose: () => void;
  onPickSingleFile: () => void;
  onStartFolderScan: () => void;
  onRebindRoot?: () => void;
  onPickIso: () => void;
  onOpenSteamImport?: () => void;
  onCreateWishlistGame: (title: string, searchAfterCreate: boolean) => Promise<void> | void;
  onOpenReview: (gameId: string) => void;
  onOpenUnmatched?: (gameId: string) => void;
  onRetryFailures: () => void;
}) {
  const [wishlistOpen, setWishlistOpen] = useState(false);
  const [wishlistTitle, setWishlistTitle] = useState("");

  useEffect(() => {
    if (!isOpen) {
      setWishlistOpen(false);
      setWishlistTitle("");
    }
  }, [isOpen]);

  if (!isOpen) return null;

  const trimmedTitle = wishlistTitle.trim();

  return (
    <div className="modal-backdrop" onClick={(e) => { if (e.target === e.currentTarget && !creatingWishlist) onClose(); }}>
      <section className="modal import-method-modal" role="dialog" aria-modal="true" aria-labelledby="import-method-title">
        <div className="modal-header">
          <h2 id="import-method-title">{wishlistOpen ? "添加想玩作品" : "添加游戏"}</h2>
          <button type="button" className="icon-button" aria-label="关闭添加游戏" disabled={creatingWishlist} onClick={onClose}>
            <X size={20} />
          </button>
        </div>
        {wishlistOpen ? (
          <form
            className="wishlist-create-form"
            onSubmit={(e) => {
              e.preventDefault();
              if (trimmedTitle && !creatingWishlist) {
                void onCreateWishlistGame(trimmedTitle, true);
              }
            }}
          >
            <label htmlFor="wishlist-title-input">作品标题</label>
            <input
              id="wishlist-title-input"
              autoFocus
              value={wishlistTitle}
              disabled={creatingWishlist}
              onChange={(e) => setWishlistTitle(e.target.value)}
              placeholder="输入标题，例如：素晴らしき日々"
            />
            <small>将加入「想玩清单」（与本地游戏库分开存放），后续可在详情页一键选择启动文件。</small>
            <div className="wishlist-create-actions">
              <button
                type="button"
                className="soft-button"
                disabled={creatingWishlist}
                onClick={() => setWishlistOpen(false)}
              >
                返回
              </button>
              <button
                type="button"
                className="soft-button"
                disabled={!trimmedTitle || creatingWishlist}
                onClick={() => void onCreateWishlistGame(trimmedTitle, false)}
              >
                仅建档（想玩）
              </button>
              <button
                type="submit"
                className="play-button"
                disabled={!trimmedTitle || creatingWishlist}
              >
                <Search size={16} />
                {creatingWishlist ? "建档中…" : "建档并搜资料"}
              </button>
            </div>
          </form>
        ) : (
          <div className="import-method-options">
            <button type="button" className="soft-button import-method-option" autoFocus onClick={onPickSingleFile}>
              <Play size={22} />
              <span><strong>导入单个启动文件</strong><small>支持 EXE、BAT、CMD 和 LNK</small></span>
            </button>
            <button type="button" className="soft-button import-method-option" disabled={scanning} onClick={onStartFolderScan}>
              <FolderTree size={22} />
              <span><strong>{scanning ? "正在扫描文件夹…" : "批量导入文件夹"}</strong><small>选择总目录，自动拆解多层合集并去重同目录游戏</small></span>
            </button>
            {onScanDepthChange && (
              <label className="scan-depth-picker">
                <span>目录扫描深度</span>
                <select
                  aria-label="目录扫描深度"
                  value={scanDepth}
                  disabled={scanning}
                  onChange={(e) => onScanDepthChange(Number(e.target.value) || DEFAULT_SCAN_DEPTH)}
                >
                  {SCAN_DEPTH_PRESETS.map((preset) => (
                    <option key={preset.value} value={preset.value}>{preset.label}</option>
                  ))}
                </select>
              </label>
            )}
            <button type="button" className="soft-button import-method-option" onClick={onPickIso}>
              <FolderTree size={22} />
              <span><strong>导入 ISO 镜像</strong><small>挂载后查看内容，再决定作为游戏、安装盘或数据盘</small></span>
            </button>
            <button
              type="button"
              className="soft-button import-method-option"
              onClick={() => setWishlistOpen(true)}
            >
              <BookmarkPlus size={22} />
              <span><strong>添加想玩作品（仅建档，无需本地文件）</strong><small>输入标题或直接搜索资料建档，稍后再绑定启动文件</small></span>
            </button>
            {onRebindRoot && <button type="button" className="soft-button import-method-option" onClick={onRebindRoot}>
              <FolderTree size={22} /><span><strong>批量重绑搬迁后的目录</strong><small>换盘或移动游戏库后更新路径，不复制或移动文件</small></span>
            </button>}
            {onOpenSteamImport && (
              <button
                type="button"
                className="soft-button import-method-option"
                onClick={onOpenSteamImport}
              >
                <Download size={22} />
                <span><strong>从 Steam 本地 / 库导入</strong><small>免 Key 扫描本机 Steam 或拉取全库并同步游玩时长</small></span>
              </button>
            )}
            {reviewTasks.length > 0 && (
              <button type="button" className="soft-button" onClick={() => onOpenReview(reviewTasks[0].gameId)}>
                确认待匹配资料 ({reviewTasks.length})
              </button>
            )}
            {unmatchedTasks.length > 0 && (
              <button
                type="button"
                className="soft-button"
                onClick={() => (onOpenUnmatched ? onOpenUnmatched(unmatchedTasks[0].gameId) : onOpenReview(unmatchedTasks[0].gameId))}
              >
                未匹配待手动搜索 ({unmatchedTasks.length})
              </button>
            )}
            {failedTasks.length > 0 && (
              <button type="button" className="soft-button" onClick={onRetryFailures}>
                重试失败的资料补全 ({failedTasks.length})
              </button>
            )}
          </div>
        )}
      </section>
    </div>
  );
}
