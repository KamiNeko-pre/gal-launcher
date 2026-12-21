import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, afterEach, it, expect, vi } from "vitest";
import { createPreviewLauncherApi, setLauncherApi, resetLauncherApi } from "../api/client";
import { useLibraryStore } from "../stores/libraryStore";
import { useUiStore } from "../stores/uiStore";
import { useFilterStore } from "../stores/filterStore";
import { ProviderSettingsSection } from "./settings/ProviderSettingsSection";
import { SettingsModal } from "./settings/SettingsModal";
import { GameEditorModal } from "./detail-sheet/GameEditorModal";
import { DetailSheet } from "./detail-sheet/DetailSheet";
import { CommandPalette } from "./command-palette/CommandPalette";
import type { Game } from "../domain/types";

const game: Game = {id:"local", title:"Local wishlist", status:"想玩", executablePath:"D:\\test\\game.exe"};
beforeEach(() => {useLibraryStore.getState().reset(); useFilterStore.getState().reset(); useUiStore.getState().reset();});
afterEach(resetLauncherApi);

it("keeps source controls read-only after a failed load and retries before permitting a save", async () => {
  const api = createPreviewLauncherApi([]);
  const get = vi.spyOn(api.window, "getProviderSettings").mockRejectedValueOnce(new Error("offline"));
  const save = vi.spyOn(api.window, "setProviderSettings");
  setLauncherApi(api); render(<ProviderSettingsSection />);
  await screen.findByText(/offline/);
  const toggle = screen.getAllByRole("checkbox")[0];
  expect(toggle).toBeDisabled(); fireEvent.click(toggle);
  expect(save).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button",{name:"重试读取资料源"}));
  await waitFor(() => expect(toggle).toBeEnabled());
  expect(get).toHaveBeenCalledTimes(2);
});

it("controller Back on the editor or Settings does not discard an unsaved draft", async () => {
  const api = createPreviewLauncherApi([game]); setLauncherApi(api);
  await useLibraryStore.getState().hydrate(api);
  const editor = render(<GameEditorModal />);
  act(() => useUiStore.getState().openEditor(game.id));
  fireEvent.change(await screen.findByLabelText("标题"),{target:{value:"unfinished"}});
  act(() => {useUiStore.getState().closeTopOverlay();});
  expect(screen.getByLabelText("标题")).toHaveValue("unfinished");
  expect(screen.getByRole("button",{name:"放弃修改"})).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button",{name:"放弃修改"})); editor.unmount();
  render(<SettingsModal />);
  act(() => useUiStore.getState().setIsThemeOpen(true, "data"));
  const dir = await screen.findByLabelText("本地同步目录");
  await waitFor(() => expect(dir).toBeEnabled());
  fireEvent.change(dir, { target: { value: "D:\\SyncDirty" } });
  act(() => {useUiStore.getState().closeTopOverlay();});
  expect(screen.getByRole("button",{name:"放弃改动并继续"})).toBeInTheDocument();
  expect(dir).toHaveValue("D:\\SyncDirty");
});

it("wishlist status is not an install verdict: EXE and Steam entries stay launchable, unbound entries do not",async () => {
  const games: Game[]=[game,{id:"steam", title:"Steam protocol",status:"想玩",steamAppId:42,executablePath:"steam://rungameid/42"},{id:"metadata",title:"Metadata ID only",status:"想玩",steamAppId:43},{id:"virtual",title:"No target",status:"想玩"}];
  const api=createPreviewLauncherApi(games); setLauncherApi(api);
  await useLibraryStore.getState().hydrate(api);
  act(()=>{useFilterStore.getState().setSelectedId(game.id);useUiStore.getState().setIsInfoOpen(true);useUiStore.getState().setIsCommandPaletteOpen(true);});
  render(<><DetailSheet/><CommandPalette/></>);
  expect(screen.queryByText("想玩 · 未安装本地文件")).not.toBeInTheDocument();
  const input=await screen.findByPlaceholderText(/搜索游戏标题/);
  for (const g of games) {
    fireEvent.change(input,{target:{value:g.title}});
    const btn=screen.queryByRole("button",{name:"启动 "+g.title});
    if(g.id==="virtual" || g.id==="metadata") expect(btn).toBeNull(); else expect(btn).toBeInTheDocument();
  }
});

it("relinking a missing executable preserves the reading status of a bound wishlist game", async () => {
  const api = createPreviewLauncherApi([game]);
  const replacement = "D:\\moved\\game.exe";
  vi.spyOn(api.import, "pickLaunchFile").mockResolvedValue({
    title: game.title, executablePath: replacement, installPath: "D:\\moved",
    workingDirectory: "D:\\moved", launchFileType: "EXE"
  });
  setLauncherApi(api);
  await useLibraryStore.getState().hydrate(api);
  useLibraryStore.getState().applyInstallStatusBatch([{
    gameId: game.id, executableExists: false, status: "missing-executable", checkedAt: new Date().toISOString()
  }]);
  useFilterStore.getState().setSelectedId(game.id);
  useUiStore.getState().setIsInfoOpen(true);
  render(<DetailSheet />);
  fireEvent.click(await screen.findByRole("button", { name: "重新选择启动文件" }));
  await waitFor(() => expect(useLibraryStore.getState().gamesById[game.id].executablePath).toBe(replacement));
  expect(useLibraryStore.getState().gamesById[game.id].status).toBe("想玩");
});
