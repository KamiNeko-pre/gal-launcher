import { create } from "zustand";
import { sanitizeErrorMessage } from "../api/errors";
import { DEFAULT_PRIVACY_SETTINGS, normalizePrivacySettings, syncNsfwDocumentAttributes } from "../domain/nsfw";
import type {
  AppReleaseInfo,
  PrivacySettings,
  ThemeId,
  UpdateDownloadResult,
  UpdateProgressEvent,
  UpdateSettings
} from "../domain/types";

export interface UiRecoveryAction {
  label: string;
  variant?: "primary" | "secondary" | "danger";
  run: () => Promise<void> | void;
}

export interface UiErrorNotice {
  id: string;
  code?: string;
  kind?: string;
  targetPath?: string;
  severity?: "modal" | "banner";
  title: string;
  guidance: string;
  steps?: string[];
  details?: string;
  diagnosticContext?: string;
  actionLabel?: string;
  onRecover?: () => Promise<void> | void;
  secondaryLabel?: string;
  onSecondary?: () => Promise<void> | void;
  actions?: UiRecoveryAction[];
}

export interface ContextMenuState {
  gameId: string;
  x: number;
  y: number;
}

export type SettingsSection = "appearance" | "tools" | "data";

export interface MetadataPickerNotice {
  reason: "unmatched" | "failed" | "review";
  message: string;
}

export interface UiStoreState {
  activeTheme: ThemeId;
  isFullscreen: boolean;
  startFullscreen: boolean;
  privacy: PrivacySettings;
  bossPrivacyActive: boolean;
  isInfoOpen: boolean;
  isThemeOpen: boolean;
  isCategoriesOpen: boolean;
  isImportMenuOpen: boolean;
  isSteamImportOpen: boolean;
  isTrashOpen: boolean;
  isCommandPaletteOpen: boolean;
  isStatsOpen: boolean;
  isDiscoverOpen: boolean;
  isUpdateModalOpen: boolean;
  appVersion: string;
  updateSettings: UpdateSettings;
  latestRelease: AppReleaseInfo | null;
  pendingUpdate: UpdateDownloadResult | null;
  updateProgress: UpdateProgressEvent | null;
  updateBusy: boolean;
  updatePillDismissed: boolean;
  isCoverPickerOpen: boolean;
  coverPickerGameId: string | null;
  editingGameId: string | null;
  metadataPickerGameId: string | null;
  isMetadataReviewMode: boolean;
  metadataPickerNotice: MetadataPickerNotice | null;
  isImmersiveMenuOpen: boolean;
  settingsSection: SettingsSection | null;
  contextMenu: ContextMenuState | null;
  toastNotice: string;
  toastSeq: number;
  errorNotices: UiErrorNotice[];
  recoveryBusy: boolean;

  setActiveTheme: (theme: ThemeId) => void;
  setIsFullscreen: (fullscreen: boolean) => void;
  setStartFullscreen: (startFullscreen: boolean) => void;
  setPrivacy: (privacy: Partial<PrivacySettings>) => void;
  setBossPrivacyActive: (active: boolean) => void;
  toggleBossPrivacy: () => boolean;
  setIsInfoOpen: (open: boolean) => void;
  setIsThemeOpen: (open: boolean, section?: SettingsSection | null) => void;
  setIsCategoriesOpen: (open: boolean) => void;
  setIsImportMenuOpen: (open: boolean) => void;
  setIsSteamImportOpen: (open: boolean) => void;
  setIsTrashOpen: (open: boolean) => void;
  setIsCommandPaletteOpen: (open: boolean) => void;
  toggleCommandPalette: () => void;
  setIsStatsOpen: (open: boolean) => void;
  setIsDiscoverOpen: (open: boolean) => void;
  setIsUpdateModalOpen: (open: boolean) => void;
  setAppVersion: (version: string) => void;
  setUpdateSettings: (patch: Partial<UpdateSettings>) => void;
  setLatestRelease: (info: AppReleaseInfo | null) => void;
  setPendingUpdate: (pending: UpdateDownloadResult | null) => void;
  setUpdateProgress: (progress: UpdateProgressEvent | null) => void;
  setUpdateBusy: (busy: boolean) => void;
  setUpdatePillDismissed: (dismissed: boolean) => void;
  openCoverPicker: (gameId: string) => void;
  closeCoverPicker: () => void;
  setIsCoverPickerOpen: (open: boolean) => void;
  openEditor: (gameId: string) => void;
  closeEditor: () => void;
  openMetadataPicker: (gameId: string, reviewMode?: boolean, notice?: MetadataPickerNotice | null) => void;
  closeMetadataPicker: () => void;
  setIsImmersiveMenuOpen: (open: boolean) => void;
  openContextMenu: (gameId: string, x: number, y: number) => void;
  closeContextMenu: () => void;
  closeTopOverlay: () => boolean;
  showToast: (message: string) => void;
  clearToast: () => void;
  pauseToast: () => void;
  resumeToast: () => void;
  pushErrorNotice: (notice: Omit<UiErrorNotice, "id"> & { id?: string }) => string;
  dismissErrorNotice: (id: string) => void;
  dismissAllErrorNotices: (severity?: "modal" | "banner") => void;
  runRecoveryAction: (noticeId: string, kindOrIndex?: "primary" | "secondary" | number) => Promise<void>;
  runNoticeCallback: (noticeId: string, handler: () => Promise<void> | void) => Promise<void>;
  reset: () => void;
}

const VALID_THEMES: readonly ThemeId[] = ["cinema", "editorial", "arcade", "atelier", "monolux", "aurora"];
const TOAST_DURATION_MS = 3000;

let toastTimer: ReturnType<typeof setTimeout> | null = null;
let toastStartedAt = 0;
let toastRemainingMs = TOAST_DURATION_MS;
let toastPaused = false;

function clearPendingToastTimer() {
  if (toastTimer !== null) {
    clearTimeout(toastTimer);
    toastTimer = null;
  }
}

const initialState = {
  activeTheme: "cinema" as ThemeId,
  isFullscreen: false,
  startFullscreen: false,
  privacy: { ...DEFAULT_PRIVACY_SETTINGS } as PrivacySettings,
  bossPrivacyActive: false,
  isInfoOpen: false,
  isThemeOpen: false,
  isCategoriesOpen: false,
  isImportMenuOpen: false,
  isSteamImportOpen: false,
  isTrashOpen: false,
  isCommandPaletteOpen: false,
  isStatsOpen: false,
  isDiscoverOpen: false,
  isUpdateModalOpen: false,
  appVersion: "",
  updateSettings: { autoCheck: true } as UpdateSettings,
  latestRelease: null as AppReleaseInfo | null,
  pendingUpdate: null as UpdateDownloadResult | null,
  updateProgress: null as UpdateProgressEvent | null,
  updateBusy: false,
  updatePillDismissed: false,
  isCoverPickerOpen: false,
  coverPickerGameId: null as string | null,
  editingGameId: null as string | null,
  metadataPickerGameId: null as string | null,
  isMetadataReviewMode: false,
  metadataPickerNotice: null as MetadataPickerNotice | null,
  isImmersiveMenuOpen: false,
  settingsSection: null as UiStoreState["settingsSection"],
  contextMenu: null as ContextMenuState | null,
  toastNotice: "",
  toastSeq: 0,
  errorNotices: [] as UiErrorNotice[],
  recoveryBusy: false
};

export const useUiStore = create<UiStoreState>((set, get) => ({
  ...initialState,

  setActiveTheme: (theme) => set({ activeTheme: VALID_THEMES.includes(theme) ? theme : "cinema" }),
  setIsFullscreen: (isFullscreen) => set({ isFullscreen }),
  setStartFullscreen: (startFullscreen) => set({ startFullscreen }),
  setPrivacy: (patch) =>
    set((state) => {
      const next = normalizePrivacySettings({ ...state.privacy, ...patch });
      syncNsfwDocumentAttributes(next, state.bossPrivacyActive);
      return { privacy: next };
    }),
  setBossPrivacyActive: (bossPrivacyActive) =>
    set((state) => {
      syncNsfwDocumentAttributes(state.privacy, bossPrivacyActive);
      return { bossPrivacyActive };
    }),
  toggleBossPrivacy: () => {
    const next = !get().bossPrivacyActive;
    syncNsfwDocumentAttributes(get().privacy, next);
    set({ bossPrivacyActive: next });
    return next;
  },
  setIsInfoOpen: (isInfoOpen) => set({ isInfoOpen }),
  setIsThemeOpen: (isThemeOpen, section = null) => set({ isThemeOpen, settingsSection: isThemeOpen ? section : null }),
  setIsCategoriesOpen: (isCategoriesOpen) => set({ isCategoriesOpen }),
  setIsImportMenuOpen: (isImportMenuOpen) => set({ isImportMenuOpen }),
  setIsSteamImportOpen: (isSteamImportOpen) => set({ isSteamImportOpen }),
  setIsTrashOpen: (isTrashOpen) => set({ isTrashOpen }),
  setIsCommandPaletteOpen: (isCommandPaletteOpen) => set({ isCommandPaletteOpen }),
  toggleCommandPalette: () => set((s) => ({ isCommandPaletteOpen: !s.isCommandPaletteOpen })),
  setIsStatsOpen: (isStatsOpen) => set({ isStatsOpen }),
  setIsDiscoverOpen: (isDiscoverOpen) => set({ isDiscoverOpen }),
  setIsUpdateModalOpen: (isUpdateModalOpen) => set({ isUpdateModalOpen }),
  setAppVersion: (appVersion) => set({ appVersion }),
  setUpdateSettings: (patch) =>
    set((state) => ({
      updateSettings: { ...state.updateSettings, ...patch }
    })),
  setLatestRelease: (latestRelease) => set({ latestRelease }),
  setPendingUpdate: (pendingUpdate) => set({ pendingUpdate }),
  setUpdateProgress: (updateProgress) => set({ updateProgress }),
  setUpdateBusy: (updateBusy) => set({ updateBusy }),
  setUpdatePillDismissed: (updatePillDismissed) => set({ updatePillDismissed }),
  openCoverPicker: (gameId) => set({ isCoverPickerOpen: true, coverPickerGameId: gameId }),
  closeCoverPicker: () => set({ isCoverPickerOpen: false, coverPickerGameId: null }),
  setIsCoverPickerOpen: (open) => set((s) => ({ isCoverPickerOpen: open, coverPickerGameId: open ? s.coverPickerGameId : null })),
  openEditor: (editingGameId) => set({ editingGameId }),
  closeEditor: () => set({ editingGameId: null }),
  openMetadataPicker: (metadataPickerGameId, reviewMode = false, notice = null) =>
    set({ metadataPickerGameId, isMetadataReviewMode: reviewMode, metadataPickerNotice: notice ?? null }),
  closeMetadataPicker: () => set({ metadataPickerGameId: null, isMetadataReviewMode: false, metadataPickerNotice: null }),
  setIsImmersiveMenuOpen: (isImmersiveMenuOpen) => set({ isImmersiveMenuOpen }),
  openContextMenu: (gameId, x, y) => set({ contextMenu: { gameId, x, y } }),
  closeContextMenu: () => set({ contextMenu: null }),

  closeTopOverlay() {
    const s = get();
    const topModalNotice = [...s.errorNotices].reverse().find((item) => (item.severity ?? "modal") === "modal");
    if (topModalNotice) {
      set({ errorNotices: s.errorNotices.filter((item) => item.id !== topModalNotice.id) });
      return true;
    }
    if (s.contextMenu) { set({ contextMenu: null }); return true; }
    if (s.isCommandPaletteOpen) { set({ isCommandPaletteOpen: false }); return true; }
    if (s.isImmersiveMenuOpen) { set({ isImmersiveMenuOpen: false }); return true; }
    if (s.editingGameId) {
      if (window.dispatchEvent(new Event("gal:request-editor-close", { cancelable: true }))) set({ editingGameId: null });
      return true;
    }
    if (s.metadataPickerGameId) {
      set({ metadataPickerGameId: null, isMetadataReviewMode: false, metadataPickerNotice: null });
      return true;
    }
    if (s.isCoverPickerOpen) { set({ isCoverPickerOpen: false, coverPickerGameId: null }); return true; }
    if (s.isSteamImportOpen) { set({ isSteamImportOpen: false }); return true; }
    if (s.isImportMenuOpen) { set({ isImportMenuOpen: false }); return true; }
    if (s.isTrashOpen) { set({ isTrashOpen: false }); return true; }
    if (s.isDiscoverOpen) { set({ isDiscoverOpen: false }); return true; }
    if (s.isUpdateModalOpen) { set({ isUpdateModalOpen: false }); return true; }
    if (s.isStatsOpen) { set({ isStatsOpen: false }); return true; }
    if (s.isThemeOpen) {
      if (window.dispatchEvent(new Event("gal:request-settings-close", { cancelable: true }))) set({ isThemeOpen: false, settingsSection: null });
      return true;
    }
    if (s.isCategoriesOpen) { set({ isCategoriesOpen: false }); return true; }
    if (s.isInfoOpen) { set({ isInfoOpen: false }); return true; }
    return false;
  },

  showToast(toastNotice) {
    if (!toastNotice) {
      get().clearToast();
      return;
    }
    const nextSeq = get().toastSeq + 1;
    clearPendingToastTimer();
    toastRemainingMs = TOAST_DURATION_MS;
    set({ toastNotice, toastSeq: nextSeq });
    if (toastPaused) {
      return;
    }
    toastStartedAt = Date.now();
    toastTimer = setTimeout(() => {
      toastTimer = null;
      toastRemainingMs = 0;
      if (get().toastSeq === nextSeq) {
        set({ toastNotice: "" });
      }
    }, TOAST_DURATION_MS);
  },
  clearToast() {
    clearPendingToastTimer();
    toastPaused = false;
    toastRemainingMs = TOAST_DURATION_MS;
    set({ toastNotice: "" });
  },
  pauseToast() {
    if (!get().toastNotice || toastPaused) return;
    toastPaused = true;
    if (toastTimer !== null) {
      const elapsed = Math.max(0, Date.now() - toastStartedAt);
      toastRemainingMs = Math.max(0, toastRemainingMs - elapsed);
      clearPendingToastTimer();
    }
  },
  resumeToast() {
    if (!toastPaused) return;
    toastPaused = false;
    const { toastNotice, toastSeq } = get();
    if (!toastNotice) return;
    clearPendingToastTimer();
    const waitMs = Math.max(50, toastRemainingMs);
    toastRemainingMs = waitMs;
    toastStartedAt = Date.now();
    toastTimer = setTimeout(() => {
      toastTimer = null;
      toastRemainingMs = 0;
      if (get().toastSeq === toastSeq) {
        set({ toastNotice: "" });
      }
    }, waitMs);
  },

  pushErrorNotice(notice) {
    const id = notice.id || crypto.randomUUID();
    const entry: UiErrorNotice = {
      ...notice,
      id,
      severity: notice.severity ?? "modal"
    };
    set((state) => ({ errorNotices: [...state.errorNotices.filter((item) => item.id !== id), entry] }));
    return id;
  },

  dismissErrorNotice: (id) => set((state) => ({ errorNotices: state.errorNotices.filter((item) => item.id !== id) })),

  dismissAllErrorNotices: (severity) =>
    set((state) => ({
      errorNotices: severity
        ? state.errorNotices.filter((item) => (item.severity ?? "modal") !== severity)
        : []
    })),

  async runNoticeCallback(noticeId, handler) {
    const targetNotice = get().errorNotices.find((item) => item.id === noticeId);
    if (!targetNotice || !handler || get().recoveryBusy) return;
    set({ recoveryBusy: true });
    try {
      await handler();
      set((state) => ({
        recoveryBusy: false,
        errorNotices: state.errorNotices.filter((item) => item !== targetNotice)
      }));
    } catch (error) {
      const raw = error instanceof Error ? error.message : String(error);
      const details = sanitizeErrorMessage(raw) || raw;
      set((state) => ({
        recoveryBusy: false,
        errorNotices: state.errorNotices.map((item) => (item === targetNotice ? { ...item, details } : item))
      }));
    }
  },

  async runRecoveryAction(noticeId, kindOrIndex = "primary") {
    const notice = get().errorNotices.find((item) => item.id === noticeId);
    const handler =
      typeof kindOrIndex === "number"
        ? notice?.actions?.[kindOrIndex]?.run
        : kindOrIndex === "secondary"
          ? notice?.onSecondary ?? notice?.actions?.[1]?.run
          : notice?.onRecover ?? notice?.actions?.[0]?.run;
    if (!notice || !handler) return;
    await get().runNoticeCallback(noticeId, handler);
  },

  reset() {
    clearPendingToastTimer();
    toastPaused = false;
    toastRemainingMs = TOAST_DURATION_MS;
    syncNsfwDocumentAttributes(DEFAULT_PRIVACY_SETTINGS, false);
    set({
      ...initialState,
      privacy: { ...DEFAULT_PRIVACY_SETTINGS },
      updateSettings: { autoCheck: true }
    });
  }
}));
