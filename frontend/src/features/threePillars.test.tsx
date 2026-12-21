import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "../App";
import { createPreviewLauncherApi, resetLauncherApi, setLauncherApi } from "../api/client";
import { resetLauncherEventBus } from "../api/events";
import { buildBulkImportPayload, findExistingGameForGroup, groupLaunchCandidates } from "../domain/bulkImport";
import { createEditableDraft, diffGameDraft } from "../domain/gameUtils";
import { isGameNsfw, resolveEffectiveHoverReveal, resolveEffectiveNsfwMode } from "../domain/nsfw";
import type { Game } from "../domain/types";
import { useFilterStore } from "../stores/filterStore";
import { useLibraryStore } from "../stores/libraryStore";
import { useSessionStore } from "../stores/sessionStore";
import { useTaskStore } from "../stores/taskStore";
import { useUiStore } from "../stores/uiStore";
import { BulkImportManager } from "./bulk-import/BulkImportModal";
import { DetailSheet } from "./detail-sheet/DetailSheet";
import { GameEditorModal } from "./detail-sheet/GameEditorModal";
import { SaveBackupsSection } from "./detail-sheet/SaveBackupsSection";
import { SettingsModal } from "./settings/SettingsModal";

const nsfwGame: Game = {
  id: "g-r18",
  title: "夜宴物语",
  developer: "Yuzusoft",
  status: "进行中",
  tags: ["R18", "纯爱"],
  executablePath: "D:\\Gal\\Sabbat\\sabbat.exe",
  installPath: "D:\\Gal\\Sabbat",
  workingDirectory: "D:\\Gal\\Sabbat",
  coverPath: "D:\\Gal\\Sabbat\\cover.jpg"
};

const sfwGame: Game = {
  id: "g-sfw",
  title: "星之梦",
  developer: "Key",
  status: "已通关",
  tags: ["全年龄", "催泪"],
  executablePath: "D:\\Gal\\Planetarian\\planetarian.exe",
  installPath: "D:\\Gal\\Planetarian",
  workingDirectory: "D:\\Gal\\Planetarian",
  coverPath: "D:\\Gal\\Planetarian\\cover.jpg"
};

describe("three pillars: R18 privacy, rich save discovery, and bulk-import folder dedup", () => {
  beforeEach(() => {
    useLibraryStore.getState().reset();
    useFilterStore.getState().reset();
    useSessionStore.getState().reset();
    useTaskStore.getState().reset();
    useUiStore.getState().reset();
    resetLauncherApi();
    resetLauncherEventBus();
  });

  afterEach(() => {
    useUiStore.getState().reset();
    resetLauncherApi();
    resetLauncherEventBus();
  });

  it("classifies R18 auto/manual/sfw override, syncs dataset attrs, and triggers Ctrl+Shift+P boss shield", async () => {
    expect(isGameNsfw(nsfwGame)).toBe(true);
    expect(isGameNsfw(sfwGame)).toBe(false);
    expect(isGameNsfw({ ...sfwGame, metadataSource: "dlsite" })).toBe(true);
    expect(isGameNsfw({ ...nsfwGame, nsfw: false })).toBe(false);
    expect(isGameNsfw({ ...sfwGame, nsfw: true })).toBe(true);

    const draftBase = createEditableDraft(nsfwGame);
    expect(draftBase.nsfwMode).toBe("auto");
    expect(diffGameDraft(draftBase, { ...draftBase, nsfwMode: "sfw" })).toEqual({ mode: "manual", nsfw: false });
    const manualSfwBase = createEditableDraft({ ...nsfwGame, nsfw: false });
    expect(diffGameDraft(manualSfwBase, { ...manualSfwBase, nsfwMode: "auto" })).toEqual({
      mode: "manual",
      clearNsfw: true
    });

    expect(resolveEffectiveNsfwMode({ nsfwMode: "off", hoverReveal: true }, true)).toBe("blur-all");
    expect(resolveEffectiveHoverReveal({ nsfwMode: "blur-r18", hoverReveal: true }, true)).toBe(false);

    const api = createPreviewLauncherApi([{ ...nsfwGame }, { ...sfwGame }]);
    setLauncherApi(api);
    render(<App />);

    await waitFor(() => expect(screen.getAllByText("夜宴物语").length).toBeGreaterThan(0));
    expect(document.documentElement.dataset.nsfwMode).toBe("off");

    // Boss key Ctrl+Shift+P immediately forces blur-all and disables hover reveal.
    fireEvent.keyDown(window, { key: "P", ctrlKey: true, shiftKey: true });
    await waitFor(() => {
      expect(document.documentElement.dataset.nsfwMode).toBe("blur-all");
      expect(document.documentElement.dataset.nsfwHover).toBe("false");
    });

    // Pressing Ctrl+Shift+P again restores normal mode.
    fireEvent.keyDown(window, { key: "P", ctrlKey: true, shiftKey: true });
    await waitFor(() => expect(document.documentElement.dataset.nsfwMode).toBe("off"));

    // hide-r18 hides R18 works while keeping SFW works visible.
    act(() => {
      useUiStore.getState().setPrivacy({ nsfwMode: "hide-r18", hoverReveal: true });
    });
    await waitFor(() => {
      expect(screen.queryByText("夜宴物语")).toBeNull();
      expect(screen.getAllByText("星之梦").length).toBeGreaterThan(0);
    });
  });

  it("discovers rich save candidates in SaveBackupsSection & GameEditorModal and binds them cleanly", async () => {
    const api = createPreviewLauncherApi([{ ...nsfwGame, savePaths: [] }]);
    const discoverSpy = vi.spyOn(api.backup, "discoverSavePathCandidates").mockResolvedValue([
      {
        path: "D:\\Gal\\Sabbat\\savedata_chs",
        portablePath: "%GAME_DIR%\\savedata_chs",
        engine: "Kirikiri",
        reason: "游戏安装目录内存档文件夹",
        fileCount: 12,
        confidence: "high"
      }
    ]);
    const patchSpy = vi.spyOn(api.library, "patchGame");
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);

    render(<SaveBackupsSection game={{ ...nsfwGame, savePaths: [] }} />);
    fireEvent.click(screen.getByRole("button", { name: "自动探测存档位置" }));

    await waitFor(() => expect(discoverSpy).toHaveBeenCalledWith("g-r18"));
    const chip = await screen.findByRole("button", { name: /D:\\Gal\\Sabbat\\savedata_chs/ });
    expect(chip.textContent).toContain("Kirikiri");
    expect(chip.textContent).toContain("12 个文件");

    fireEvent.click(chip);
    await waitFor(() =>
      expect(patchSpy).toHaveBeenCalledWith("g-r18", {
        mode: "manual",
        savePaths: ["%GAME_DIR%\\savedata_chs"]
      })
    );

    // Editor modal also lets user change R18 classification & discover rich saves.
    useUiStore.getState().openEditor("g-r18");
    render(<GameEditorModal />);
    const nsfwSelect = await screen.findByLabelText("内容分级");
    fireEvent.change(nsfwSelect, { target: { value: "sfw" } });
    fireEvent.click(screen.getByRole("button", { name: "保存" }));
    await waitFor(() =>
      expect(patchSpy).toHaveBeenCalledWith("g-r18", expect.objectContaining({ nsfw: false }))
    );
  });

  it("detects same-folder already-imported games in BulkImportModal and passes depth preset + dedupeByFolder", async () => {
    const api = createPreviewLauncherApi([{ ...nsfwGame }]);
    vi.spyOn(api.import, "pickFolder").mockResolvedValue("D:\\Gal");
    const scanSpy = vi.spyOn(api.import, "scanLaunchCandidates").mockResolvedValue({
      rootPath: "D:\\Gal",
      gameFolderCount: 2,
      scannedFiles: 3,
      skippedLinks: 0,
      skippedDirectories: 0,
      limitReached: false,
      timeLimitReached: false,
      needsReviewCount: 0,
      candidates: [
        {
          title: "Sabbat",
          executablePath: "D:\\Gal\\Sabbat\\sabbat_chs.exe",
          installPath: "D:\\Gal\\Sabbat",
          workingDirectory: "D:\\Gal\\Sabbat",
          relativePath: "Sabbat\\sabbat_chs.exe",
          recommended: true,
          needsReview: false
        },
        {
          title: "NewVN",
          executablePath: "D:\\Gal\\NewVN\\newvn.exe",
          installPath: "D:\\Gal\\NewVN",
          workingDirectory: "D:\\Gal\\NewVN",
          relativePath: "NewVN\\newvn.exe",
          recommended: true,
          needsReview: false
        }
      ],
      items: []
    });
    const importSpy = vi.spyOn(api.import, "importGames");
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useUiStore.getState().setIsImportMenuOpen(true);

    // Unit check for same-folder dedup helper + payload flag.
    const foundExisting = findExistingGameForGroup([nsfwGame], [
      { executablePath: "D:\\Gal\\Sabbat\\sabbat_chs.exe", installPath: "D:\\Gal\\Sabbat" }
    ]);
    expect(foundExisting?.id).toBe("g-r18");
    const sampleGroups = groupLaunchCandidates([
      {
        title: "NewVN",
        executablePath: "D:\\Gal\\NewVN\\newvn.exe",
        installPath: "D:\\Gal\\NewVN",
        workingDirectory: "D:\\Gal\\NewVN",
        relativePath: "NewVN\\newvn.exe",
        recommended: true,
        needsReview: false
      }
    ]);
    expect(buildBulkImportPayload(sampleGroups, ["D:\\Gal\\NewVN\\newvn.exe"], [])[0].dedupeByFolder).toBe(true);

    render(<BulkImportManager />);
    const depthSelect = screen.getByLabelText("目录扫描深度");
    fireEvent.change(depthSelect, { target: { value: "20" } });
    fireEvent.click(screen.getByRole("button", { name: /批量导入文件夹/ }));

    await waitFor(() => expect(scanSpy).toHaveBeenCalledWith("D:\\Gal", { maxDepth: 20 }));
    await waitFor(() => expect(screen.getByText(/已在库中（同目录：《夜宴物语》）/)).toBeTruthy());

    // Only the new game should be auto-selected; Sabbat (same folder as already-imported game) is NOT auto-selected.
    const importBtn = screen.getByRole("button", { name: "导入已选择的 1 项" });
    fireEvent.click(importBtn);
    await waitFor(() =>
      expect(importSpy).toHaveBeenCalledWith([
        expect.objectContaining({
          executablePath: "D:\\Gal\\NewVN\\newvn.exe",
          dedupeByFolder: true
        })
      ])
    );
  });

  it("supports one-click manual cover blur in DetailSheet (even when global mode is off) and removes providers tab while restoring gradient theme previews", async () => {
    const api = createPreviewLauncherApi([{ ...sfwGame }]);
    const patchSpy = vi.spyOn(api.library, "patchGame");
    setLauncherApi(api);
    await useLibraryStore.getState().hydrate(api);
    useFilterStore.getState().setSelectedId(sfwGame.id);
    useUiStore.getState().setIsInfoOpen(true);
    useUiStore.getState().setIsThemeOpen(true);

    const { container } = render(
      <>
        <DetailSheet />
        <SettingsModal />
      </>
    );

    // DetailSheet exposes direct manual blur toggle button
    const blurBtn = screen.getByRole("button", { name: "手动模糊封面" });
    fireEvent.click(blurBtn);
    await waitFor(() =>
      expect(patchSpy).toHaveBeenCalledWith(sfwGame.id, { mode: "manual", nsfw: true })
    );
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "已模糊封面（点此恢复）" })).toHaveAttribute("aria-pressed", "true")
    );

    // Clicking again clears manual blur
    fireEvent.click(screen.getByRole("button", { name: "已模糊封面（点此恢复）" }));
    await waitFor(() =>
      expect(patchSpy).toHaveBeenCalledWith(sfwGame.id, { mode: "manual", clearNsfw: true })
    );

    // SettingsModal omits removed providers tab and renders pre-Codex gradient span previews
    expect(screen.queryByRole("tab", { name: "资料源与封面" })).toBeNull();
    expect(screen.getByRole("tab", { name: "外观与主题" })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "增强工具" })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "数据与备份" })).toBeInTheDocument();
    expect(container.querySelector("span.theme-preview.theme-preview-atelier")).toBeTruthy();
    expect(container.querySelector("svg.theme-preview")).toBeNull();

    // Unrated personal rating shows a single control label ("未评分") and validates manual score/review input inline
    expect(screen.getAllByText("未评分")).toHaveLength(1);
    fireEvent.click(screen.getByRole("button", { name: "编辑我的评分与评语" }));
    fireEvent.change(screen.getByLabelText("我的评分"), { target: { value: "12" } });
    fireEvent.click(screen.getByRole("button", { name: "保存" }));
    expect(screen.getByRole("alert")).toHaveTextContent(/0–10/);
    fireEvent.change(screen.getByLabelText("我的评分"), { target: { value: "8.8" } });
    fireEvent.change(screen.getByLabelText("个人评语"), { target: { value: "美术与配乐都很耐看" } });
    fireEvent.click(screen.getByRole("button", { name: "保存" }));
    await waitFor(() =>
      expect(patchSpy).toHaveBeenCalledWith(sfwGame.id, {
        mode: "manual",
        rating: 8.8,
        ratingNote: "美术与配乐都很耐看"
      })
    );
    expect(screen.getByText("美术与配乐都很耐看")).toBeInTheDocument();
  });

  it("keeps privacy blur rules un-overridable by late-loaded theme CSS and adapts non-boxy playtime typography across all 6 themes", () => {
    const stylesCss = readFileSync(resolve(__dirname, "../themes/styles/styles.css"), "utf8");
    const atelierCss = readFileSync(resolve(__dirname, "../themes/styles/atelier.css"), "utf8");
    const auroraCss = readFileSync(resolve(__dirname, "../themes/styles/aurora.css"), "utf8");
    const editorialCss = readFileSync(resolve(__dirname, "../themes/styles/editorial.css"), "utf8");
    const monoluxCss = readFileSync(resolve(__dirname, "../themes/styles/monolux.css"), "utf8");
    const arcadeCss = readFileSync(resolve(__dirname, "../themes/styles/arcade.css"), "utf8");
    const sideSheetCss = readFileSync(resolve(__dirname, "./detail-sheet/SideSheet.css"), "utf8");
    const monoluxSource = readFileSync(resolve(__dirname, "../themes/layouts/MonoLuxLayout.tsx"), "utf8");

    expect(stylesCss).toContain("filter: blur(22px) saturate(0.72) brightness(0.82) !important;");
    expect(stylesCss).toContain("filter: none !important;");
    expect(monoluxSource).toContain("data-nsfw={isGameNsfw(nearLeft)");
    expect(monoluxSource).toContain("data-manual-nsfw={nearRight?.nsfw === true");

    expect(sideSheetCss).toContain(".sheet-enhancement-actions > .enhancement-quick:last-child:nth-child(odd)");
    expect(sideSheetCss).toContain(".side-sheet .playtime-quick-row .soft-button");
    expect(sideSheetCss).toContain("--sheet-display-num-font:");
    expect(sideSheetCss).toContain("--sheet-display-num-style: normal;");

    for (const css of [atelierCss, auroraCss, editorialCss]) {
      expect(css).toContain(".side-sheet .sheet-enhancement{");
      expect(css).toContain(".side-sheet .enhancement-quick{");
      expect(css).toContain(".side-sheet .text-button");
      expect(css).toContain(".side-sheet .soft-button{");
    }
    for (const css of [atelierCss, auroraCss, editorialCss, monoluxCss, arcadeCss]) {
      expect(css).toContain("--sheet-display-num-font:");
      expect(css).toContain("--sheet-display-num-style:normal");
    }
    expect(atelierCss).toContain('--sheet-display-num-font:"Caveat","STKaiti","KaiTi",cursive');
    expect(atelierCss).toContain("clip-path: inset(0);");
  });
});
