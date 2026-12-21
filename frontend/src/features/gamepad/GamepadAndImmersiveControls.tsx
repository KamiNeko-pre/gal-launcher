import { FolderTree, Library, Maximize2, Minimize2, Palette } from "lucide-react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import { isVirtualWishlistGame } from "../../domain/gameUtils";
import { useFilterStore } from "../../stores/filterStore";
import { useLibraryStore } from "../../stores/libraryStore";
import { useUiStore } from "../../stores/uiStore";
import { launchGameWithRecovery } from "../launch/launchGameWithRecovery";
import { useGamepadNavigation } from "./useGamepadNavigation";

export function GamepadAndImmersiveControls() {
  const selectedId = useFilterStore((s) => s.selectedId);
  const setSelectedId = useFilterStore((s) => s.setSelectedId);
  const setViewMode = useFilterStore((s) => s.setViewMode);
  const clearCollectionFilters = useFilterStore((s) => s.clearCollectionFilters);

  const isFullscreen = useUiStore((s) => s.isFullscreen);
  const isImmersiveMenuOpen = useUiStore((s) => s.isImmersiveMenuOpen);
  const setIsFullscreen = useUiStore((s) => s.setIsFullscreen);
  const setIsImmersiveMenuOpen = useUiStore((s) => s.setIsImmersiveMenuOpen);
  const setIsCategoriesOpen = useUiStore((s) => s.setIsCategoriesOpen);
  const setIsThemeOpen = useUiStore((s) => s.setIsThemeOpen);
  const setIsInfoOpen = useUiStore((s) => s.setIsInfoOpen);
  const openEditor = useUiStore((s) => s.openEditor);
  const closeTopOverlay = useUiStore((s) => s.closeTopOverlay);
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);
  const showToast = useUiStore((s) => s.showToast);

  const { isGamepadActive } = useGamepadNavigation({
    selectedId,
    selectGame: setSelectedId,
    launchSelected: () => {
      const game = selectedId ? useLibraryStore.getState().gamesById[selectedId] : null;
      if (!game) return;
      if (game.archived) {
        setIsInfoOpen(true);
        showToast("该作品已封存，可在详情页恢复绑定");
        return;
      }
      if (isVirtualWishlistGame(game)) {
        openEditor(game.id);
        showToast("该作品为想玩条目，请先绑定本地启动文件");
        return;
      }
      void launchGameWithRecovery(game);
    },
    openInfo: () => setIsInfoOpen(true),
    closeOverlay: () => {
      if (!closeTopOverlay() && isFullscreen) setIsImmersiveMenuOpen(true);
    },
    openMenu: () => setIsImmersiveMenuOpen(true)
  });

  async function toggleFullscreen() {
    try {
      setIsFullscreen(await getLauncherApi().window.toggleFullscreen());
    } catch (err) {
      pushErrorNotice({
        severity: "modal",
        title: "全屏切换失败",
        guidance: "请重试或使用系统窗口按钮。",
        details: normalizeApiError(err).message,
        actions: [{ label: "重试切换", variant: "primary", run: () => toggleFullscreen() }]
      });
    }
  }

  return (
    <>
      {isGamepadActive && (
        <div className="gamepad-hints" aria-live="polite">
          <span><b>A</b> 启动/确认</span>
          <span><b>B</b> 返回</span>
          <span><b>X</b> 资料</span>
          <span><b>☰</b> 菜单</span>
        </div>
      )}
      {isImmersiveMenuOpen && (
        <div
          className="immersive-menu-backdrop"
          onClick={(e) => {
            if (e.target === e.currentTarget) setIsImmersiveMenuOpen(false);
          }}
        >
          <section className="immersive-menu" role="dialog" aria-modal="true" aria-labelledby="immersive-menu-title">
            <span className="immersive-menu-kicker">沉浸模式</span>
            <h2 id="immersive-menu-title">{isFullscreen ? "继续浏览你的书架" : "准备进入沉浸式全屏"}</h2>
            <button type="button" onClick={() => setIsImmersiveMenuOpen(false)}>继续浏览</button>
            <button
              type="button"
              onClick={() => {
                setIsImmersiveMenuOpen(false);
                setIsCategoriesOpen(false);
                clearCollectionFilters();
                setViewMode("collection");
              }}
            >
              <Library size={17} /> 打开书架
            </button>
            <button
              type="button"
              onClick={() => {
                setIsImmersiveMenuOpen(false);
                setIsCategoriesOpen(true);
              }}
            >
              <FolderTree size={17} /> 管理分类
            </button>
            <button
              type="button"
              onClick={() => {
                setIsImmersiveMenuOpen(false);
                setIsThemeOpen(true);
              }}
            >
              <Palette size={17} /> 切换主题
            </button>
            <button type="button" onClick={() => void toggleFullscreen()}>
              {isFullscreen ? <><Minimize2 size={17} /> 返回窗口模式</> : <><Maximize2 size={17} /> 进入沉浸式全屏</>}
            </button>
            <p>F11 切换全屏 · Esc 打开此菜单</p>
          </section>
        </div>
      )}
    </>
  );
}
