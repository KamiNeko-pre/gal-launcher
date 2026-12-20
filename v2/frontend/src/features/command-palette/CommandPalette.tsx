import { useEffect, useMemo, useState } from "react";
import { Command } from "cmdk";
import {
  BarChart3,
  Compass,
  Dices,
  Download,
  Palette,
  Play,
  Plus,
  Search,
  Settings,
  Shield,
  X
} from "lucide-react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import { resolveDisplayTitle } from "../../domain/displayTitle";
import { hasLaunchTarget, isVirtualWishlistGame } from "../../domain/gameUtils";
import { isGameNsfw, resolveEffectiveNsfwMode } from "../../domain/nsfw";
import { displayPlaySeconds, formatPlayTime } from "../../domain/playTime";
import type { Game, ThemeId } from "../../domain/types";
import { useFilterStore } from "../../stores/filterStore";
import { useLibraryStore } from "../../stores/libraryStore";
import { useUiStore } from "../../stores/uiStore";
import { themePresets } from "../../themes/themeRegistry";
import { launchGameWithRecovery } from "../launch/launchGameWithRecovery";

function collectGameKeywords(game: Game): string[] {
  const keywords = [game.title, game.originalTitle || "", game.developer || ""];
  if (Array.isArray(game.titleAliases)) {
    for (const alias of game.titleAliases) {
      keywords.push(typeof alias === "string" ? alias : alias.title);
    }
  }
  if (game.localizedTitles) {
    if (game.localizedTitles.zh) keywords.push(game.localizedTitles.zh);
    if (game.localizedTitles.ja) keywords.push(game.localizedTitles.ja);
    if (game.localizedTitles.en) keywords.push(game.localizedTitles.en);
  }
  if (Array.isArray(game.tags)) keywords.push(...game.tags);
  return keywords.filter(Boolean);
}

export function CommandPalette() {
  const isOpen = useUiStore((s) => s.isCommandPaletteOpen);
  const activeTheme = useUiStore((s) => s.activeTheme);
  const setIsOpen = useUiStore((s) => s.setIsCommandPaletteOpen);
  const setActiveTheme = useUiStore((s) => s.setActiveTheme);
  const setIsInfoOpen = useUiStore((s) => s.setIsInfoOpen);
  const setIsThemeOpen = useUiStore((s) => s.setIsThemeOpen);
  const setIsImportMenuOpen = useUiStore((s) => s.setIsImportMenuOpen);
  const setIsStatsOpen = useUiStore((s) => s.setIsStatsOpen);
  const setIsDiscoverOpen = useUiStore((s) => s.setIsDiscoverOpen);
  const setIsSteamImportOpen = useUiStore((s) => s.setIsSteamImportOpen);
  const privacy = useUiStore((s) => s.privacy);
  const bossPrivacyActive = useUiStore((s) => s.bossPrivacyActive);
  const toggleBossPrivacy = useUiStore((s) => s.toggleBossPrivacy);
  const showToast = useUiStore((s) => s.showToast);
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);

  const games = useLibraryStore((s) => s.games);
  const displayTitlePreference = useFilterStore((s) => s.displayTitlePreference);
  const setSelectedId = useFilterStore((s) => s.setSelectedId);
  const setViewMode = useFilterStore((s) => s.setViewMode);
  const selectCollectionScope = useFilterStore((s) => s.selectCollectionScope);

  const [search, setSearch] = useState("");

  useEffect(() => {
    if (!isOpen) setSearch("");
  }, [isOpen]);

  const hideNsfw = resolveEffectiveNsfwMode(privacy, bossPrivacyActive) === "hide-r18";
  const visibleGames = useMemo(
    () => (hideNsfw ? games.filter((g) => !isGameNsfw(g)) : games),
    [games, hideNsfw]
  );

  const indexedGames = useMemo(
    () =>
      visibleGames.map((game) => ({
        game,
        displayTitle: resolveDisplayTitle(game, displayTitlePreference),
        keywords: collectGameKeywords(game),
        canLaunch: !game.archived && hasLaunchTarget(game)
      })),
    [visibleGames, displayTitlePreference]
  );

  if (!isOpen) return null;

  function close() {
    setSearch("");
    setIsOpen(false);
  }

  function handleOpenGame(game: Game) {
    if (isVirtualWishlistGame(game)) {
      selectCollectionScope("wishlist");
    } else if (useFilterStore.getState().collectionScope === "wishlist") {
      selectCollectionScope("all");
    }
    setSelectedId(game.id);
    setViewMode("library");
    setIsInfoOpen(true);
    close();
  }

  function handleLaunchGame(game: Game) {
    setSelectedId(game.id);
    close();
    void launchGameWithRecovery(game);
  }

  function handleRandomPick() {
    if (!visibleGames.length) {
      close();
      showToast("游戏库暂无作品，先添加或发现新作吧");
      return;
    }
    const candidates = visibleGames.filter((g) => !g.archived && g.status !== "已通关" && g.status !== "想玩");
    const pool = candidates.length > 0 ? candidates : visibleGames;
    const picked = pool[Math.floor(Math.random() * pool.length)];
    const shown = resolveDisplayTitle(picked, displayTitlePreference);
    setSelectedId(picked.id);
    setViewMode("library");
    setIsInfoOpen(true);
    close();
    showToast(`今天推荐：《${shown}》`);
  }

  function persistThemePreference(themeId: ThemeId) {
    void getLauncherApi()
      .window.setMachinePreferences({ themeId })
      .catch((error) => {
        pushErrorNotice({
          severity: "modal",
          title: "保存主题偏好失败",
          guidance: "界面已临时切换，点击重试即可保存到配置。",
          details: normalizeApiError(error).message,
          actions: [
            {
              label: "重试保存",
              variant: "primary",
              run: async () => {
                await getLauncherApi().window.setMachinePreferences({ themeId });
              }
            }
          ]
        });
      });
  }

  function handleSwitchTheme(themeId: ThemeId, label: string) {
    setActiveTheme(themeId);
    close();
    showToast(`已切换主题：${label}`);
    persistThemePreference(themeId);
  }

  return (
    <div
      className="modal-backdrop cmdk-backdrop"
      onClick={(e) => {
        if (e.target === e.currentTarget) close();
      }}
    >
      <section className="modal cmdk-modal" role="dialog" aria-modal="true" aria-label="全局命令面板">
        <Command label="全局命令面板" loop>
          <div className="cmdk-input-row">
            <Search size={16} aria-hidden="true" />
            <Command.Input
              autoFocus
              value={search}
              onValueChange={setSearch}
              placeholder="搜索游戏标题/原名/别名、切换主题、执行命令…"
            />
            <button type="button" className="icon-button" aria-label="关闭命令面板" onClick={close}>
              <X size={16} />
            </button>
          </div>

          <Command.List className="cmdk-list">
            <Command.Empty className="cmdk-empty">没有匹配的命令或作品</Command.Empty>

            <Command.Group heading="常用功能" className="cmdk-group">
              <Command.Item
                value="action-boss-privacy"
                keywords={["隐私", "r18", "nsfw", "模糊", "老板键", "安全模式", "boss", "privacy"]}
                onSelect={() => {
                  const active = toggleBossPrivacy();
                  close();
                  showToast(active ? "已开启一键隐私模糊（Ctrl+Shift+P 恢复）" : "已退出一键隐私模糊");
                }}
              >
                <Shield size={15} />
                <span>{bossPrivacyActive ? "退出一键隐私模糊" : "一键全库隐私模糊（老板键）"}</span>
                <kbd>Ctrl+Shift+P</kbd>
              </Command.Item>
              <Command.Item
                value="action-random"
                keywords={["随机推荐", "今天玩什么", "random", "roll"]}
                onSelect={handleRandomPick}
              >
                <Dices size={15} />
                <span>随机推荐一部（今天玩什么）</span>
                <kbd>推荐</kbd>
              </Command.Item>
              <Command.Item
                value="action-stats"
                keywords={["游玩统计", "热力图", "stats", "heatmap"]}
                onSelect={() => {
                  close();
                  setIsStatsOpen(true);
                }}
              >
                <BarChart3 size={15} />
                <span>打开游玩统计与年度热力图</span>
              </Command.Item>
              <Command.Item
                value="action-discover"
                keywords={["发现游戏", "跳转", "vndb", "bangumi", "月幕", "discover"]}
                onSelect={() => {
                  close();
                  setIsDiscoverOpen(true);
                }}
              >
                <Compass size={15} />
                <span>打开发现游戏与快捷跳转</span>
              </Command.Item>
              <Command.Item
                value="action-steam"
                keywords={["steam", "导入", "vdf", "steam导入"]}
                onSelect={() => {
                  close();
                  setIsSteamImportOpen(true);
                }}
              >
                <Download size={15} />
                <span>Steam 本地 / Web API 导入</span>
              </Command.Item>
              <Command.Item
                value="action-add"
                keywords={["添加游戏", "导入", "add", "import"]}
                onSelect={() => {
                  close();
                  setIsImportMenuOpen(true);
                }}
              >
                <Plus size={15} />
                <span>添加游戏</span>
              </Command.Item>
              <Command.Item
                value="action-settings"
                keywords={["设置", "主题设置", "settings"]}
                onSelect={() => {
                  close();
                  setIsThemeOpen(true);
                }}
              >
                <Settings size={15} />
                <span>打开设置</span>
              </Command.Item>
            </Command.Group>

            {indexedGames.length > 0 && (
              <Command.Group heading={`游戏库 (${indexedGames.length})`} className="cmdk-group">
                {indexedGames.map(({ game, displayTitle, keywords, canLaunch }) => (
                  <Command.Item
                    key={game.id}
                    value={`game-${game.id}-${displayTitle}`}
                    keywords={keywords}
                    onSelect={() => handleOpenGame(game)}
                  >
                    <div className="cmdk-game-meta">
                      <strong>{displayTitle}</strong>
                      <small>
                        {[game.originalTitle, game.developer, game.archived ? "已封存" : game.status || "未开始"]
                          .filter(Boolean)
                          .join(" · ")}
                      </small>
                    </div>
                    <div className="cmdk-game-actions">
                      <span className="cmdk-playtime">{formatPlayTime(displayPlaySeconds(game))}</span>
                      {canLaunch && (
                        <button
                          type="button"
                          className="soft-button cmdk-launch-btn"
                          aria-label={`启动 ${displayTitle}`}
                          onClick={(e) => {
                            e.stopPropagation();
                            handleLaunchGame(game);
                          }}
                        >
                          <Play size={12} /> 启动
                        </button>
                      )}
                    </div>
                  </Command.Item>
                ))}
              </Command.Group>
            )}

            <Command.Group heading="切换主题" className="cmdk-group">
              {themePresets.map((preset) => (
                <Command.Item
                  key={preset.id}
                  value={`theme-${preset.id}-${preset.name}`}
                  keywords={["主题", "theme", preset.name, preset.id, preset.description]}
                  onSelect={() => handleSwitchTheme(preset.id, preset.name)}
                >
                  <Palette size={15} />
                  <span>切换主题：{preset.name}</span>
                  {activeTheme === preset.id && <kbd>当前</kbd>}
                </Command.Item>
              ))}
            </Command.Group>
          </Command.List>
        </Command>
      </section>
    </div>
  );
}
