import { useLayoutEffect, useRef, useState } from "react";
import { Edit3, FolderOpen, ImagePlus, Library, Play, Shield, Trash2 } from "lucide-react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import { isVirtualWishlistGame } from "../../domain/gameUtils";
import { isGameNsfw } from "../../domain/nsfw";
import { GAME_STATUSES, type GameStatus } from "../../domain/types";
import { useFilterStore } from "../../stores/filterStore";
import { useLibraryStore } from "../../stores/libraryStore";
import { useUiStore } from "../../stores/uiStore";
import { launchGameWithRecovery } from "../launch/launchGameWithRecovery";

export function ContextMenu() {
  const ctxMenu = useUiStore((s) => s.contextMenu);
  const closeContextMenu = useUiStore((s) => s.closeContextMenu);
  const setIsInfoOpen = useUiStore((s) => s.setIsInfoOpen);
  const openEditor = useUiStore((s) => s.openEditor);
  const openCoverPicker = useUiStore((s) => s.openCoverPicker);
  const setIsCategoriesOpen = useUiStore((s) => s.setIsCategoriesOpen);
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);
  const showToast = useUiStore((s) => s.showToast);

  const game = useLibraryStore((s) => (ctxMenu ? s.gamesById[ctxMenu.gameId] ?? null : null));
  const patchGame = useLibraryStore((s) => s.patchGame);
  const softDeleteGames = useLibraryStore((s) => s.softDeleteGames);

  const setSelectedId = useFilterStore((s) => s.setSelectedId);
  const menuRef = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<{ left: number; top: number }>({
    left: ctxMenu?.x ?? 0,
    top: ctxMenu?.y ?? 0
  });

  useLayoutEffect(() => {
    if (!ctxMenu) return;
    const margin = 8;
    const el = menuRef.current;
    const rect = el?.getBoundingClientRect();
    const menuWidth = rect?.width && rect.width > 0 ? rect.width : 220;
    const menuHeight = rect?.height && rect.height > 0 ? rect.height : 360;
    const vw = window.innerWidth || 1280;
    const vh = window.innerHeight || 720;

    let left = ctxMenu.x;
    if (left + menuWidth > vw - margin) {
      left = ctxMenu.x - menuWidth >= margin ? ctxMenu.x - menuWidth : Math.max(margin, vw - menuWidth - margin);
    }
    left = Math.max(margin, left);

    let top = ctxMenu.y;
    if (top + menuHeight > vh - margin) {
      top = ctxMenu.y - menuHeight >= margin ? ctxMenu.y - menuHeight : Math.max(margin, vh - menuHeight - margin);
    }
    top = Math.max(margin, top);

    setPos({ left: Math.round(left), top: Math.round(top) });
  }, [ctxMenu?.x, ctxMenu?.y, ctxMenu?.gameId]);

  if (!ctxMenu || !game) return null;

  const gameRef = game;
  const folderPath = gameRef.installPath || gameRef.workingDirectory || "";
  const isArchived = Boolean(gameRef.archived);
  const isVirtual = isVirtualWishlistGame(gameRef);
  const isNsfw = isGameNsfw(gameRef);
  const hasLaunchTarget = Boolean(gameRef.executablePath?.trim() || gameRef.isoPath?.trim());

  async function handleLaunch() {
    closeContextMenu();
    await launchGameWithRecovery(gameRef);
  }

  async function handleOpenFolder() {
    closeContextMenu();
    if (!folderPath) {
      pushErrorNotice({
        severity: "modal",
        title: "未配置安装目录",
        guidance: "该作品尚未设置安装目录或工作目录，请先在编辑资料中配置。",
        actions: [{ label: "编辑资料配置目录", variant: "primary", run: () => openEditor(gameRef.id) }]
      });
      return;
    }
    try {
      await getLauncherApi().window.openPath(folderPath);
    } catch (error) {
      pushErrorNotice({
        severity: "modal",
        title: "打开安装目录失败",
        guidance: "请确认目录存在且可访问。",
        details: normalizeApiError(error).message,
        actions: [
          { label: "重试打开", variant: "primary", run: () => getLauncherApi().window.openPath(folderPath) },
          { label: "修改目录路径", variant: "secondary", run: () => openEditor(gameRef.id) }
        ]
      });
    }
  }

  async function handleRemove() {
    closeContextMenu();
    try {
      const result = await softDeleteGames([gameRef.id], "context-menu");
      if (result.removed.length === 0 || result.skipped.length > 0 || result.missing.length > 0) {
        const reasons = [
          ...result.skipped.map((item) => `已跳过（${item.id === gameRef.id ? gameRef.title : item.id}）：${item.reason}`),
          ...result.missing.map((item) => `未找到（${item.id === gameRef.id ? gameRef.title : item.id}）：${item.reason}`)
        ];
        pushErrorNotice({
          severity: "modal",
          title: result.removed.length === 0 ? `未能将「${gameRef.title}」移入最近移除` : "移入最近移除部分未完成",
          guidance:
            result.removed.length === 0
              ? "游戏记录未被移除。如游戏正在运行，请先退出游戏后再试。"
              : `已移除 ${result.removed.length} 部，另有 ${result.skipped.length + result.missing.length} 项未能移除。`,
          details: reasons.join("\n") || "后端未移除目标作品。"
        });
        return;
      }
      showToast(`已将「${gameRef.title}」移入最近移除（30 天内可恢复）`);
    } catch (error) {
      pushErrorNotice({
        severity: "modal",
        title: "移入最近移除失败",
        guidance: "游戏记录未被删除，请稍后重试。",
        details: normalizeApiError(error).message,
        actions: [{ label: "重试移入", variant: "primary", run: () => handleRemove() }]
      });
    }
  }

  async function handleChangeStatus(status: GameStatus) {
    closeContextMenu();
    try {
      await patchGame(gameRef.id, { mode: "manual", status });
    } catch (error) {
      pushErrorNotice({
        severity: "modal",
        title: "修改游戏状态失败",
        guidance: "请稍后重试。",
        details: normalizeApiError(error).message,
        actions: [{ label: "重试修改", variant: "primary", run: () => handleChangeStatus(status) }]
      });
    }
  }

  async function handleToggleNsfw() {
    closeContextMenu();
    const nextNsfw = !isNsfw;
    try {
      await patchGame(gameRef.id, { mode: "manual", nsfw: nextNsfw });
      showToast(nextNsfw ? `已将「${gameRef.title}」标记为 R18` : `已将「${gameRef.title}」设为全年龄（豁免 R18 防护）`);
    } catch (error) {
      pushErrorNotice({
        severity: "modal",
        title: "修改 R18 标记失败",
        guidance: "请稍后重试。",
        details: normalizeApiError(error).message,
        actions: [{ label: "重试", variant: "primary", run: () => handleToggleNsfw() }]
      });
    }
  }

  return (
    <>
      <div
        className="ctx-backdrop"
        onClick={closeContextMenu}
        onContextMenu={(e) => {
          e.preventDefault();
          closeContextMenu();
        }}
      />
      <div
        ref={menuRef}
        className="ctx-menu"
        role="menu"
        style={{ left: pos.left, top: pos.top, maxHeight: "calc(100vh - 16px)", overflowY: "auto" }}
      >
        {isArchived ? (
          <button
            type="button"
            role="menuitem"
            onClick={() => {
              setSelectedId(gameRef.id);
              setIsInfoOpen(true);
              closeContextMenu();
            }}
          >
            <Edit3 size={16} /> 查看封存详情
          </button>
        ) : isVirtual || !hasLaunchTarget ? (
          <button
            type="button"
            role="menuitem"
            onClick={() => {
              openEditor(gameRef.id);
              closeContextMenu();
            }}
          >
            <Edit3 size={16} /> 绑定启动文件
          </button>
        ) : (
          <button type="button" role="menuitem" onClick={() => void handleLaunch()}>
            <Play size={16} /> 启动
          </button>
        )}
        <button
          type="button"
          role="menuitem"
          onClick={() => {
            setSelectedId(gameRef.id);
            setIsInfoOpen(true);
            closeContextMenu();
          }}
        >
          <Edit3 size={16} /> 查看详情
        </button>
        <button
          type="button"
          role="menuitem"
          onClick={() => {
            openEditor(gameRef.id);
            closeContextMenu();
          }}
        >
          <Edit3 size={16} /> 编辑资料
        </button>
        <button
          type="button"
          role="menuitem"
          onClick={() => {
            openCoverPicker(gameRef.id);
            closeContextMenu();
          }}
        >
          <ImagePlus size={16} /> 更换封面/主视觉
        </button>
        <button
          type="button"
          role="menuitem"
          onClick={() => {
            setSelectedId(gameRef.id);
            setIsCategoriesOpen(true);
            closeContextMenu();
          }}
        >
          <Library size={16} /> 管理书架与标签
        </button>
        <button type="button" role="menuitem" onClick={() => void handleOpenFolder()}>
          <FolderOpen size={16} /> 打开安装目录
        </button>
        <button type="button" role="menuitem" onClick={() => void handleToggleNsfw()}>
          <Shield size={16} /> {isNsfw ? "设为全年龄（取消 R18 防护）" : "标记为 R18（启用防护）"}
        </button>
        <div className="ctx-divider" />
        <div className="ctx-subheader">修改状态</div>
        {GAME_STATUSES.map((status) => (
          <button
            key={status}
            type="button"
            role="menuitem"
            className={gameRef.status === status ? "ctx-active" : ""}
            onClick={() => void handleChangeStatus(status)}
          >
            {gameRef.status === status ? "✓ " : ""}
            {status}
          </button>
        ))}
        <div className="ctx-divider" />
        <button type="button" role="menuitem" className="ctx-danger" onClick={() => void handleRemove()}>
          <Trash2 size={16} /> 移入最近移除
        </button>
      </div>
    </>
  );
}
