import { useMemo, useState } from "react";
import { Download, Filter, RefreshCw, X } from "lucide-react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import { classifyFault } from "../../components/faultDiagnostics";
import { formatPlayTime } from "../../domain/playTime";
import type { SteamGameCandidate, SteamImportSelection } from "../../domain/types";
import { useLibraryStore } from "../../stores/libraryStore";
import { useUiStore } from "../../stores/uiStore";

function launchChoice(c: SteamGameCandidate, choices: Record<number, string>): string {
  if (choices[c.appId] !== undefined) return choices[c.appId];
  if (c.matchedGameId || c.alreadyImported) return "keep";
  if (c.executablePath) return "exe:" + c.executablePath;
  return c.executableOptions?.length ? "" : "steam:";
}

export function SteamImportModal() {
  const isOpen = useUiStore((s) => s.isSteamImportOpen);
  const setIsOpen = useUiStore((s) => s.setIsSteamImportOpen);
  const setIsImportMenuOpen = useUiStore((s) => s.setIsImportMenuOpen);
  const showToast = useUiStore((s) => s.showToast);
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);

  const applyAuthoritativeGame = useLibraryStore((s) => s.applyAuthoritativeGame);

  const [tab, setTab] = useState<"local" | "webapi">("local");
  const [steamId, setSteamId] = useState("");
  const [apiKey, setApiKey] = useState("");
  const [candidates, setCandidates] = useState<SteamGameCandidate[]>([]);
  const [warnings, setWarnings] = useState<string[]>([]);
  const [selectedIds, setSelectedIds] = useState<number[]>([]);
  const [launchModes, setLaunchModes] = useState<Record<number, string>>({});
  const [extraPrograms, setExtraPrograms] = useState<Record<number, string>>({});
  const [accounts, setAccounts] = useState<{ id: string; label: string }[]>([]);
  const [selectedAccount, setSelectedAccount] = useState("");
  const [onlyVN, setOnlyVN] = useState(false);
  const [keyword, setKeyword] = useState("");
  const [scanning, setScanning] = useState(false);
  const [importing, setImporting] = useState(false);
  const [hasScannedTab, setHasScannedTab] = useState<"local" | "webapi" | null>(null);
  const [error, setError] = useState("");
  const [showPrivacyGuide, setShowPrivacyGuide] = useState(false);

  const filtered = useMemo(() => {
    const q = keyword.trim().toLowerCase();
    return candidates.filter((item) => {
      if (onlyVN && !item.isVisualNovel) return false;
      if (q && !item.name.toLowerCase().includes(q) && !String(item.appId).includes(q)) return false;
      return true;
    });
  }, [candidates, onlyVN, keyword]);

  const visibleSelected = useMemo(() => {
    const selectedSet = new Set(selectedIds);
    return filtered.filter((c) => selectedSet.has(c.appId));
  }, [filtered, selectedIds]);

  if (!isOpen) return null;

  function applyScanResults(games: SteamGameCandidate[], scanWarnings?: string[]) {
    setCandidates(games);
    setWarnings(scanWarnings || []);
    setSelectedIds(games.map((g) => g.appId));
    setLaunchModes({});
    setExtraPrograms({});
  }

  async function handleLocalScan(accountId = "") {
    applyScanResults([]);
    setScanning(true);
    setError("");
    setShowPrivacyGuide(false);
    try {
      const res = await getLauncherApi().import.scanLocalSteamGames(accountId);
      setAccounts(res.accounts || []);
      setSelectedAccount(res.selectedAccount || (accountId === "install-only" ? accountId : ""));
      applyScanResults(res.games || [], res.warnings);
      setHasScannedTab("local");
      if (!res.games?.length && !(res.accounts && res.accounts.length > 1 && !accountId)) showToast("未检测到已安装的 Steam 游戏");
    } catch (err) {
      setHasScannedTab("local");
      setError(normalizeApiError(err, "扫描本机 Steam 失败").message);
    } finally {
      setScanning(false);
    }
  }

  async function runWebApiFetch() {
    applyScanResults([]);
    if (!steamId.trim() || !apiKey.trim()) {
      const msg = "请输入 64 位 SteamID 与 Steam Web API Key。";
      setError(msg);
      showToast("请输入 SteamID 与 Web API Key");
      return;
    }
    setScanning(true);
    setError("");
    setShowPrivacyGuide(false);
    try {
      const res = await getLauncherApi().import.fetchSteamOwnedGames(steamId.trim(), apiKey.trim());
      applyScanResults(res.games || [], res.warnings);
      setHasScannedTab("webapi");
      if (!res.games?.length) showToast("未拉取到游戏库数据");
    } catch (err) {
      setHasScannedTab("webapi");
      setError(normalizeApiError(err, "拉取 Steam 库失败").message);
    } finally {
      setScanning(false);
    }
  }

  async function handleWebApiFetch(e: React.FormEvent) {
    e.preventDefault();
    await runWebApiFetch();
  }

  async function handleImport() {
    if (scanning || importing || hasScannedTab !== tab || visibleSelected.some(c => !launchChoice(c, launchModes))) return;
    const items: SteamImportSelection[] = visibleSelected.map((c) => {
      const choice = launchChoice(c, launchModes);
      return {
        appId: c.appId, name: c.name, installDir: c.installDir,
        executablePath: choice === "keep" ? c.executablePath : choice.slice(choice.indexOf(":") + 1),
        launchMode: choice.startsWith("exe:") ? "exe" : "steam",
        configureLaunchMode: choice !== "keep",
        playtimeSeconds: (c.hasPlaytime ?? c.playtimeSeconds > 0) ? c.playtimeSeconds : undefined,
        lastPlayedAt: c.lastPlayedAt, headerImageUrl: c.headerImageUrl, targetGameId: c.matchedGameId
      };
    });
    if (!items.length) return;
    setImporting(true);
    try {
      const res = await getLauncherApi().import.importSteamGames(items);
      const created = res.created || [];
      const updated = res.updated || [];
      for (const g of created) applyAuthoritativeGame(g);
      for (const g of updated) applyAuthoritativeGame(g);
      if (created.length > 0) {
        void getLauncherApi()
          .metadata.enqueueMetadata(created.map((g) => g.id))
          .catch((err) => {
            pushErrorNotice({
              severity: "modal",
              title: "Steam 游戏已导入，但自动资料匹配入队失败",
              guidance: "新导入的作品已保存到书库，可点击重试或稍后在详情页手动搜索资料。",
              details: normalizeApiError(err).message,
              actions: [
                {
                  label: "重试资料匹配",
                  variant: "primary",
                  run: async () => {
                    await getLauncherApi().metadata.enqueueMetadata(created.map((g) => g.id));
                  }
                }
              ]
            });
          });
      }
      if (created.length === 0 && updated.length === 0 && res.skipped > 0) {
        const msg = `所选 ${res.skipped} 部 Steam 游戏均被跳过（可能已在库中、路径无效或无可同步更新）。`;
        setError(msg);
        pushErrorNotice({
          severity: "modal",
          title: "未导入任何 Steam 游戏",
          guidance: msg
        });
        return;
      }
      setIsOpen(false);
      const skippedPart = res.skipped > 0 ? `，跳过 ${res.skipped} 部` : "";
      showToast(`Steam 导入完成：新增 ${created.length} 部，合并同步时长 ${updated.length} 部${skippedPart}`);
    } catch (err) {
      const msg = normalizeApiError(err, "导入 Steam 游戏失败").message;
      setError(msg);
      const diagnosis = classifyFault({ error: err, message: msg, scope: "steam" });
      pushErrorNotice({
        severity: "modal",
        title: "导入 Steam 游戏失败",
        guidance: `已选列表与此前已成功提交的项仍保留。${diagnosis.summary}`,
        steps: diagnosis.steps,
        details: msg,
        actions: [{ label: "重试导入", variant: "primary", run: () => handleImport() }]
      });
    } finally {
      setImporting(false);
    }
  }

  async function browseProgram(item: SteamGameCandidate) {
    try {
      const picked = await getLauncherApi().import.pickLaunchFile(item.installDir);
      if (!picked) return;
      const path = picked.executablePath;
      const root = (item.installDir || "").replace(/[\\/]+$/, "").toLowerCase() + "\\";
      if (!path.toLowerCase().startsWith(root) || !path.toLowerCase().endsWith(".exe")) {
        showToast("请选择该游戏安装目录内的 .exe 文件。"); return;
      }
      setExtraPrograms(cur => ({ ...cur, [item.appId]: path }));
      setLaunchModes(cur => ({ ...cur, [item.appId]: "exe:" + path }));
    } catch (err) {
      showToast(normalizeApiError(err, "选择游戏程序失败").message);
    }
  }

  function switchTab(next: "local" | "webapi") {
    if (next === tab) return;
    applyScanResults([]); setError(""); setHasScannedTab(null);
    setAccounts([]); setSelectedAccount(""); setTab(next);
  }
  function toggleOne(appId: number) {
    setSelectedIds((cur) => (cur.includes(appId) ? cur.filter((id) => id !== appId) : [...cur, appId]));
  }

  const isAuthOrPrivacyIssue = /key|401|403|隐私|无权|公开|steamid/i.test(`${error} ${warnings.join(" ")}`);
  const needsAccount = tab === "local" && accounts.length > 1 && !selectedAccount;
  const unresolved = visibleSelected.filter(c => !launchChoice(c, launchModes)).length;
  const showEmptyScanRecovery = !needsAccount && !scanning && candidates.length === 0 && (Boolean(error) || hasScannedTab === tab);

  return (
    <div
      className="modal-backdrop"
      onClick={(e) => {
        if (e.target === e.currentTarget && !importing) setIsOpen(false);
      }}
    >
      <section className="modal steam-import-modal" role="dialog" aria-modal="true" aria-labelledby="steam-import-title">
        <div className="modal-header">
          <h2 id="steam-import-title"><Download size={18} /> Steam 本地与游戏库导入</h2>
          <button type="button" className="icon-button" aria-label="关闭 Steam 导入" disabled={importing} onClick={() => setIsOpen(false)}>
            <X size={18} />
          </button>
        </div>

        <div className="settings-tabs" role="tablist" aria-label="Steam 导入方式">
          <button
            type="button"
            role="tab"
            aria-selected={tab === "local"}
            className={`settings-tab ${tab === "local" ? "active" : ""}`}
            disabled={scanning || importing}
            onClick={() => switchTab("local")}
          >
            扫描本机 Steam（免 Key）
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={tab === "webapi"}
            className={`settings-tab ${tab === "webapi" ? "active" : ""}`}
            disabled={scanning || importing}
            onClick={() => switchTab("webapi")}
          >
            通过 SteamID + Web API Key 拉取全库
          </button>
        </div>

        <div className="steam-import-controls">
          {tab === "local" ? (
            <div className="steam-local-bar">
              {accounts.length > 1 && <label>读取哪个账号的游玩记录？<select value={selectedAccount} disabled={scanning || importing} onChange={e => void handleLocalScan(e.target.value)}><option value="" disabled>请选择账号</option>{accounts.map(a => <option key={a.id} value={a.id}>{a.label}</option>)}<option value="install-only">只导入安装信息，不读取任何账号时长</option></select></label>}
              <small>读取本地 Steam 库目录 appmanifest 与 localconfig.vdf 游玩时长，无需登录。</small>
              <button type="button" className="play-button" disabled={scanning || importing} onClick={() => void handleLocalScan(selectedAccount)}>
                <RefreshCw size={14} /> {scanning ? "扫描中…" : "扫描本机 Steam"}
              </button>
            </div>
          ) : (
            <form className="steam-webapi-form" onSubmit={(e) => void handleWebApiFetch(e)}>
              <input value={steamId} onChange={(e) => setSteamId(e.target.value)} placeholder="64 位 SteamID" aria-label="SteamID" />
              <input
                type="password"
                value={apiKey}
                onChange={(e) => setApiKey(e.target.value)}
                placeholder="Steam Web API Key"
                aria-label="Steam Web API Key"
              />
              <button type="submit" className="play-button" disabled={scanning || importing}>
                {scanning ? "拉取中…" : "拉取全库"}
              </button>
            </form>
          )}
        </div>

        {error && <p className="provider-blocked" role="alert" style={{ margin: "0 20px 10px" }}>{error}</p>}
        {warnings.length > 0 && <p className="sheet-hint" style={{ margin: "0 20px 10px" }}>{warnings.join("；")}</p>}

        {showEmptyScanRecovery && (
          <div className="search-recovery" role="status">
            <p>
              {isAuthOrPrivacyIssue
                ? "Steam Web API Key 无效、SteamID 有误或个人资料「游戏详情」未设为公开，导致无法读取游戏库。"
                : tab === "local"
                  ? "未在本机检测到可用的 Steam 已安装游戏。"
                  : "未能通过 Web API 获取到游戏列表。"}
            </p>
            {showPrivacyGuide && (
              <ol className="sheet-hint" style={{ margin: "0 0 10px", paddingLeft: "18px", lineHeight: 1.6 }}>
                <li>登录 Steam 客户端或网页版 →「编辑个人资料」→「隐私设置」，将「我的个人资料」和「游戏详情」设为「公开」。</li>
                <li>确认 SteamID 为 17 位 64 位数字（如 76561198...），而非自定义昵称或短链接。</li>
                <li>前往 Steam Web API Key 页面核对 Key 是否有效或未过期。</li>
              </ol>
            )}
            <div className="search-recovery-actions">
              <button
                type="button"
                className="soft-button"
                onClick={() => void (tab === "local" ? handleLocalScan() : runWebApiFetch())}
              >
                {tab === "local" ? "重试扫描本机" : "重新拉取"}
              </button>
              {tab === "webapi" && (
                <button
                  type="button"
                  className="soft-button"
                  onClick={() => setShowPrivacyGuide((v) => !v)}
                >
                  {showPrivacyGuide ? "收起隐私与 Key 指引" : "检查 API Key 与隐私设置"}
                </button>
              )}
              <button
                type="button"
                className="soft-button"
                onClick={() => {
                  setError("");
                  switchTab(tab === "local" ? "webapi" : "local");
                }}
              >
                {tab === "local" ? "改用 SteamID + API Key 拉取" : "切换到本机免 Key 扫描"}
              </button>
              <button
                type="button"
                className="soft-button"
                onClick={() => {
                  setIsOpen(false);
                  setIsImportMenuOpen(true);
                }}
              >
                改用本地目录导入
              </button>
            </div>
          </div>
        )}

        {candidates.length > 0 && (
          <>
            <div className="steam-filter-bar">
              <input
                value={keyword}
                onChange={(e) => setKeyword(e.target.value)}
                placeholder="搜索名称或 AppID…"
                aria-label="筛选 Steam 列表"
              />
              <label className="archive-check">
                <input type="checkbox" checked={onlyVN} onChange={(e) => setOnlyVN(e.target.checked)} />
                <span><Filter size={13} /> 仅看视觉小说 / 恋爱模拟</span>
              </label>
              <button type="button" className="soft-button" onClick={() => setSelectedIds(filtered.map((g) => g.appId))}>全选当前</button>
              <button type="button" className="soft-button" onClick={() => setSelectedIds([])}>清空</button>
            </div>

            <div className="bulk-import-list steam-candidate-list">
              {filtered.length === 0 ? (
                <p className="steam-empty-hint">没有符合当前筛选条件的游戏</p>
              ) : (
                filtered.map((item) => {
                  const checked = selectedIds.includes(item.appId);
                  const merged = Boolean(item.alreadyImported || item.matchedGameId);
                  const programs = [...new Set([...(item.executableOptions || (item.executablePath ? [item.executablePath] : [])), ...(extraPrograms[item.appId] ? [extraPrograms[item.appId]] : [])])];
                  return (
                    <div key={item.appId} className="bulk-import-item steam-candidate-row">
                      <label className="steam-candidate-main">
                        <input type="checkbox" checked={checked} onChange={() => toggleOne(item.appId)} />
                        <div>
                          <strong>{item.name} <small>AppID {item.appId}</small></strong>
                          <small>
                            Steam 时长：{(item.hasPlaytime ?? item.playtimeSeconds > 0) ? formatPlayTime(item.playtimeSeconds) : "未知"}
                            {merged && (
                              <em className="steam-merge-badge">
                                合并同步时长{item.matchedGameTitle ? ` → ${item.matchedGameTitle}` : ""}
                              </em>
                            )}
                          </small>
                        </div>
                      </label>
                      <select aria-label={`${item.name} 启动方式`} value={launchChoice(item, launchModes)}
                        onChange={e => { const value = e.target.value; setLaunchModes(cur => ({ ...cur, [item.appId]: value })); }}>
                        {merged && <option value="keep">沿用已绑定的启动方式</option>}
                        {!item.executablePath && (item.executableOptions?.length || 0) > 0 && <option disabled value="">请选择主程序或 Steam 兼容模式</option>}
                        {programs.map(path =>
                          <option key={path} value={"exe:" + path}>直接启动 · {path.split(/[\\/]/).pop()}</option>)}
                        {programs.map(path =>
                          <option key={"steam:" + path} value={"steam:" + path}>Steam 兼容启动，跟踪 {path.split(/[\\/]/).pop()}</option>)}
                        <option value="steam:">Steam 兼容启动（未指定程序）</option>
                      </select>
                      {item.installDir && <button type="button" className="soft-button" disabled={importing} onClick={() => void browseProgram(item)}>另选 .exe</button>}
                    </div>
                  );
                })
              )}
            </div>
          </>
        )}
        {candidates.length === 0 && !scanning && !error && !needsAccount && !showEmptyScanRecovery && (
          <p className="steam-empty-hint">
            {tab === "local"
              ? "点击「扫描本机 Steam」自动读取本地 Steam 游戏与历史时长。"
              : "输入 64 位 SteamID 与 Web API Key 后点击「拉取全库」。"}
          </p>
        )}

        {unresolved > 0 && <p className="sheet-hint" role="status">有 {unresolved} 部作品需要确认主程序。请为其选择启动方式，或取消勾选；选择只需保存一次。</p>}
        <div className="modal-actions">
          <button type="button" className="soft-button" disabled={importing} onClick={() => setIsOpen(false)}>取消</button>
          <button
            type="button"
            className="play-button"
            disabled={scanning || importing || unresolved > 0 || hasScannedTab !== tab || visibleSelected.length === 0}
            onClick={() => void handleImport()}
          >
            {importing ? "导入中…" : `导入 / 同步已选 (${visibleSelected.length})`}
          </button>
        </div>
      </section>
    </div>
  );
}
