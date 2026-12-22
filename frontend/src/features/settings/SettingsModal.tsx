import { useEffect, useState } from "react";
import { Download, Maximize2, Shield, Upload, X } from "lucide-react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import type { DisplayTitlePreference, LegacyLibraryDetection, NsfwMode, PrivacySettings, ThemeId } from "../../domain/types";
import { useFilterStore } from "../../stores/filterStore";
import { useLibraryStore } from "../../stores/libraryStore";
import { useUiStore, type SettingsSection } from "../../stores/uiStore";
import { defaultTheme, themePresets } from "../../themes/themeRegistry";
import { runLegacyImportWithFeedback, runPortableExportWithFeedback, runPortableImportWithFeedback } from "../trash-backup/TrashModal";
import { SupportExport } from "./SupportExport";
import { UpdateSettingsSection } from "./UpdateSettingsSection";
import { CacheSettingsSection } from "./CacheSettingsSection";
import { CloudSyncSettingsSection } from "./CloudSyncSettingsSection";
import { EnhancementToolsSection } from "./EnhancementToolsSection";
import { ProviderSettingsSection } from "./ProviderSettingsSection";

const SETTINGS_TABS: readonly { id: SettingsSection; label: string }[] = [
  { id: "appearance", label: "外观与主题" },
  { id: "tools", label: "增强工具" },
  { id: "data", label: "数据与备份" }
];

export function SettingsModal() {
  const isThemeOpen = useUiStore((s) => s.isThemeOpen);
  const settingsSection = useUiStore((s) => s.settingsSection);
  const activeTheme = useUiStore((s) => s.activeTheme);
  const isFullscreen = useUiStore((s) => s.isFullscreen);
  const startFullscreen = useUiStore((s) => s.startFullscreen);
  const privacy = useUiStore((s) => s.privacy);
  const bossPrivacyActive = useUiStore((s) => s.bossPrivacyActive);
  const setActiveTheme = useUiStore((s) => s.setActiveTheme);
  const setIsThemeOpen = useUiStore((s) => s.setIsThemeOpen);
  const setIsFullscreen = useUiStore((s) => s.setIsFullscreen);
  const setStartFullscreen = useUiStore((s) => s.setStartFullscreen);
  const setPrivacy = useUiStore((s) => s.setPrivacy);
  const toggleBossPrivacy = useUiStore((s) => s.toggleBossPrivacy);
  const setIsTrashOpen = useUiStore((s) => s.setIsTrashOpen);
  const setIsCategoriesOpen = useUiStore((s) => s.setIsCategoriesOpen);
  const showToast = useUiStore((s) => s.showToast);
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);

  const displayTitlePreference = useFilterStore((s) => s.displayTitlePreference);
  const setDisplayTitlePreference = useFilterStore((s) => s.setDisplayTitlePreference);
  const clearCollectionFilters = useFilterStore((s) => s.clearCollectionFilters);
  const setViewMode = useFilterStore((s) => s.setViewMode);

  const recentlyRemovedCount = useLibraryStore((s) => s.recentlyRemoved.length);

  const [activeTab, setActiveTab] = useState<SettingsSection>("appearance");
  const [cloudDirty, setCloudDirty] = useState(false);
  const [providerDirty, setProviderDirty] = useState(false);
  const [pendingAction, setPendingAction] = useState<{ kind: "close" } | { kind: "tab"; tab: SettingsSection } | null>(null);
  const [legacyInfo, setLegacyInfo] = useState<LegacyLibraryDetection | null>(null);

  useEffect(() => {
    if (!isThemeOpen) {
      setCloudDirty(false);
      setProviderDirty(false);
      setPendingAction(null);
      return;
    }
    const nextTab: SettingsSection =
      settingsSection === "tools" || settingsSection === "data" ? settingsSection : "appearance";
    setActiveTab(nextTab);
    setPendingAction(null);
  }, [isThemeOpen, settingsSection]);

  useEffect(() => {
    if (!isThemeOpen || activeTab !== "data") return;
    let active = true;
    const detectFn = getLauncherApi().backup?.detectLegacyV3Library;
    if (typeof detectFn !== "function") return;
    void detectFn()
      .then((info) => {
        if (active) setLegacyInfo(info);
      })
      .catch(() => {});
    return () => {
      active = false;
    };
  }, [isThemeOpen, activeTab]);

  const activeTabDirty = activeTab === "data" && (cloudDirty || providerDirty);

  useEffect(() => {
    if (!isThemeOpen) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.defaultPrevented) return;
      const ui = useUiStore.getState();
      if (ui.errorNotices.some((item) => (item.severity ?? "modal") === "modal")) return;
      if (!activeTabDirty) return;
      event.preventDefault();
      event.stopPropagation();
      if (pendingAction?.kind === "close") {
        setPendingAction(null);
        setCloudDirty(false);
        setProviderDirty(false);
        setIsThemeOpen(false);
      } else {
        setPendingAction({ kind: "close" });
      }
    };
    window.addEventListener("keydown", onKeyDown, true);
    return () => window.removeEventListener("keydown", onKeyDown, true);
  }, [isThemeOpen, activeTabDirty, pendingAction, setIsThemeOpen]);

  useEffect(() => {
    if (!isThemeOpen) return;
    const onBack = (event: Event) => { event.preventDefault(); requestCloseModal(); };
    window.addEventListener("gal:request-settings-close", onBack);
    return () => window.removeEventListener("gal:request-settings-close", onBack);
  });

  if (!isThemeOpen) return null;

  function requestCloseModal() {
    if (activeTabDirty) {
      setPendingAction({ kind: "close" });
      return;
    }
    setIsThemeOpen(false);
  }

  function requestSwitchTab(nextTab: SettingsSection) {
    if (nextTab === activeTab) return;
    if (activeTabDirty) {
      setPendingAction({ kind: "tab", tab: nextTab });
      return;
    }
    setPendingAction(null);
    setActiveTab(nextTab);
  }

  function confirmDiscardAndProceed() {
    const action = pendingAction;
    setPendingAction(null);
    setCloudDirty(false);
    setProviderDirty(false);
    if (action?.kind === "tab") {
      setActiveTab(action.tab);
    } else {
      setIsThemeOpen(false);
    }
  }

  function handleThemeChange(themeId: ThemeId) {
    const prevTheme = activeTheme;
    setActiveTheme(themeId);
    void getLauncherApi()
      .window.setMachinePreferences({ themeId })
      .catch((err) => {
        setActiveTheme(prevTheme);
        pushErrorNotice({
          title: "保存主题偏好失败",
          guidance: "已恢复原主题，请重试。",
          details: normalizeApiError(err).message,
          actionLabel: "重试保存",
          onRecover: () => handleThemeChange(themeId)
        });
      });
  }

  function handleLanguageChange(pref: DisplayTitlePreference) {
    const prevLang = displayTitlePreference;
    setDisplayTitlePreference(pref);
    void getLauncherApi()
      .window.setMachinePreferences({ displayLanguage: pref })
      .catch((err) => {
        setDisplayTitlePreference(prevLang);
        pushErrorNotice({
          title: "保存显示语言偏好失败",
          guidance: "已恢复原有显示语言，请重试。",
          details: normalizeApiError(err).message,
          actionLabel: "重试保存",
          onRecover: () => handleLanguageChange(pref)
        });
      });
  }

  async function handleStartFullscreenToggle(enabled: boolean) {
    setStartFullscreen(enabled);
    try {
      await getLauncherApi().window.setMachinePreferences({ startFullscreen: enabled });
      showToast(enabled ? "已开启，下次启动启动器时生效" : "已关闭，下次启动时恢复正常窗口");
    } catch (err) {
      setStartFullscreen(!enabled);
      pushErrorNotice({
        title: "启动全屏设置未能保存",
        guidance: "已恢复原设置，点击“重试保存”。",
        details: normalizeApiError(err).message,
        actionLabel: "重试保存",
        onRecover: () => handleStartFullscreenToggle(enabled)
      });
    }
  }

  async function handlePrivacyChange(patch: Partial<PrivacySettings>) {
    const prev = privacy;
    const next: PrivacySettings = { ...privacy, ...patch };
    setPrivacy(next);
    try {
      await getLauncherApi().window.setMachinePreferences({ privacy: next });
      const labels: Record<NsfwMode, string> = {
        off: "已关闭 R18 隐私防护",
        "blur-r18": "已开启：仅模糊 R18 作品封面与背景",
        "blur-all": "已开启：全库模糊（防社死模式）",
        "hide-r18": "已开启：隐藏 R18 作品"
      };
      if (patch.nsfwMode !== undefined) showToast(labels[next.nsfwMode]);
    } catch (err) {
      setPrivacy(prev);
      pushErrorNotice({
        title: "保存 R18 隐私设置失败",
        guidance: "已恢复原有设置，请重试。",
        details: normalizeApiError(err).message,
        actionLabel: "重试保存",
        onRecover: () => handlePrivacyChange(patch)
      });
    }
  }

  async function handleToggleFullscreen() {
    try {
      setIsFullscreen(await getLauncherApi().window.toggleFullscreen());
    } catch (err) {
      pushErrorNotice({ title: "切换全屏失败", guidance: "请重试。", details: normalizeApiError(err).message });
    }
  }

  return (
    <div className="modal-backdrop" onClick={(e) => { if (e.target === e.currentTarget) requestCloseModal(); }}>
      <section className="modal theme-modal" role="dialog" aria-modal="true" aria-labelledby="theme-settings-title">
        <div className="modal-header">
          <h2 id="theme-settings-title">主题与设置</h2>
          <button type="button" className="icon-button" aria-label="关闭设置" onClick={requestCloseModal}>
            <X size={18} />
          </button>
        </div>

        <div className="settings-tabs" role="tablist" aria-label="设置分类">
          {SETTINGS_TABS.map((tab) => (
            <button
              key={tab.id}
              type="button"
              role="tab"
              aria-selected={activeTab === tab.id}
              className={`settings-tab ${activeTab === tab.id ? "active" : ""}`}
              onClick={() => requestSwitchTab(tab.id)}
            >
              {tab.label}
            </button>
          ))}
        </div>

        <div className="settings-tab-panel" role="tabpanel">
          {activeTab === "appearance" && (
            <>
              <div className="theme-presets">
                {themePresets.map((preset) => (
                  <button
                    key={preset.id}
                    type="button"
                    className={`theme-card ${activeTheme === preset.id ? "active" : ""}`}
                    aria-pressed={activeTheme === preset.id}
                    onClick={() => handleThemeChange(preset.id)}
                  >
                    <span className={`theme-preview theme-preview-${preset.id}`} />
                    <strong>{preset.name}</strong>
                    <small>{preset.description}</small>
                  </button>
                ))}
              </div>

              <section className="display-settings" aria-labelledby="display-settings-title">
                <div className="cache-settings-head">
                  <strong id="display-settings-title">显示与沉浸</strong>
                  <small>启动器自身的显示方式，不会改变游戏的分辨率或全屏。</small>
                </div>
                <div className="display-setting-row">
                  <span>
                    标题显示语言
                    <small>只影响显示与排序，不会改写已保存的标题。</small>
                  </span>
                  <select
                    aria-label="标题显示语言"
                    value={displayTitlePreference}
                    onChange={(e) => handleLanguageChange(e.target.value as DisplayTitlePreference)}
                  >
                    <option value="chinese">中文优先</option>
                    <option value="original">原名优先</option>
                    <option value="english">英文优先</option>
                  </select>
                </div>
                <label className="display-setting-row">
                  <input
                    type="checkbox"
                    checked={startFullscreen}
                    onChange={(e) => void handleStartFullscreenToggle(e.target.checked)}
                  />
                  <span>
                    启动启动器即全屏
                    <small>修改后需要重启启动器生效。</small>
                  </span>
                </label>
              </section>

              <section className="display-settings" aria-labelledby="privacy-settings-title">
                <div className="cache-settings-head">
                  <strong id="privacy-settings-title">
                    <Shield size={15} style={{ verticalAlign: "-2px", marginRight: 6 }} />
                    R18 隐私防护
                  </strong>
                  <small>可在作品资料界面一键「手动模糊封面」（全局关闭时也立即生效），也可启用全局自动防护。</small>
                </div>
                <div className="display-setting-row">
                  <span>
                    防护模式
                    <small>录屏、投屏或在公共场合使用时，推荐「全库模糊」或「隐藏 R18」。</small>
                  </span>
                  <select
                    aria-label="R18 隐私防护模式"
                    value={privacy.nsfwMode}
                    onChange={(e) => void handlePrivacyChange({ nsfwMode: e.target.value as NsfwMode })}
                  >
                    <option value="off">关闭（仅手动模糊作品生效）</option>
                    <option value="blur-r18">仅模糊 R18 作品</option>
                    <option value="blur-all">全库模糊（防社死）</option>
                    <option value="hide-r18">隐藏 R18 作品</option>
                  </select>
                </div>
                <label className="display-setting-row">
                  <input
                    type="checkbox"
                    checked={privacy.hoverReveal}
                    onChange={(e) => void handlePrivacyChange({ hoverReveal: e.target.checked })}
                  />
                  <span>
                    鼠标悬停封面时临时清晰
                    <small>关闭后悬停不会取消模糊（适合录屏或直播）；老板键期间始终禁止悬停清晰。</small>
                  </span>
                </label>
                <div className="settings-shortcuts">
                  <span>老板键（一键全库模糊）</span>
                  <button
                    type="button"
                    className="soft-button"
                    onClick={() => {
                      const active = toggleBossPrivacy();
                      showToast(active ? "已开启一键隐私模糊（Ctrl+Shift+P 恢复）" : "已退出一键隐私模糊");
                    }}
                  >
                    <Shield size={15} /> {bossPrivacyActive ? "退出一键模糊" : "立即一键模糊"}
                    <kbd>Ctrl+Shift+P</kbd>
                  </button>
                </div>
              </section>

              <div className="settings-shortcuts">
                <span>显示模式</span>
                <button type="button" className="soft-button" onClick={() => void handleToggleFullscreen()}>
                  <Maximize2 size={16} /> {isFullscreen ? "退出全屏" : "沉浸式全屏"}
                  <kbd>F11</kbd>
                </button>
              </div>
            </>
          )}

          {activeTab === "tools" && <EnhancementToolsSection />}

          {activeTab === "data" && (
            <>
              <div className="settings-shortcuts settings-backup-row">
                <div>
                  <strong>便携备份</strong>
                  <small>导出或恢复完整游戏库与本地封面素材包</small>
                </div>
                <div>
                  <button
                    type="button"
                    className="soft-button"
                    onClick={() => void runPortableExportWithFeedback()}
                  >
                    <Download size={15} /> 导出备份
                  </button>
                  <button
                    type="button"
                    className="soft-button"
                    onClick={() => void runPortableImportWithFeedback()}
                  >
                    <Upload size={15} /> 恢复备份
                  </button>
                </div>
              </div>

              <div className="settings-shortcuts settings-backup-row">
                <div>
                  <strong>旧版书库迁移 (v0.x)</strong>
                  <small>
                    {legacyInfo?.found
                      ? `检测到旧版书库（${legacyInfo.gameCount ?? 0} 款作品、${legacyInfo.bookshelfCount ?? 0} 个书架），只读导入且不改动原文件`
                      : "从旧版 Gal Launcher 数据目录的 games.json 无损迁入当前书库"}
                  </small>
                </div>
                <div>
                  {legacyInfo?.found && (
                    <button
                      type="button"
                      className="soft-button"
                      onClick={() => void runLegacyImportWithFeedback(legacyInfo.gamesFilePath)}
                    >
                      <Upload size={15} /> 一键迁移旧版 ({legacyInfo.gameCount ?? 0})
                    </button>
                  )}
                  <button
                    type="button"
                    className="soft-button"
                    onClick={() => void runLegacyImportWithFeedback()}
                  >
                    <Upload size={15} /> 选择旧版 games.json
                  </button>
                </div>
              </div>

              <UpdateSettingsSection />
              <SupportExport />
              <CacheSettingsSection />

              <CloudSyncSettingsSection onDirtyChange={setCloudDirty} />
              <ProviderSettingsSection onDirtyChange={setProviderDirty} />

              <div className="settings-shortcuts">
                <span>游戏库管理</span>
                <div>
                  <button
                    type="button"
                    className="soft-button"
                    onClick={() => {
                      setIsThemeOpen(false);
                      setIsTrashOpen(true);
                    }}
                  >
                    最近移除 {recentlyRemovedCount ? `(${recentlyRemovedCount})` : ""}
                  </button>
                  <button
                    type="button"
                    className="soft-button"
                    onClick={() => {
                      setIsThemeOpen(false);
                      setIsCategoriesOpen(true);
                      clearCollectionFilters();
                      setViewMode("collection");
                    }}
                  >
                    批量归类与移除
                  </button>
                </div>
              </div>
            </>
          )}
        </div>

        {pendingAction && (
          <div className="inline-unsaved-confirm" role="alert">
            <span>当前设置页有未保存的改动（需点击对应保存按钮后生效），确定直接离开吗？</span>
            <div className="inline-unsaved-confirm-actions">
              <button type="button" className="soft-button" onClick={() => setPendingAction(null)}>
                留在此页保存
              </button>
              <button type="button" className="soft-button danger" onClick={confirmDiscardAndProceed}>
                放弃改动并继续
              </button>
            </div>
          </div>
        )}

        <div className="modal-actions">
          {activeTab === "appearance" && (
            <button type="button" className="soft-button" onClick={() => handleThemeChange(defaultTheme.id)}>
              恢复默认
            </button>
          )}
          <button type="button" className="play-button" onClick={requestCloseModal}>
            完成
          </button>
        </div>
      </section>
    </div>
  );
}
