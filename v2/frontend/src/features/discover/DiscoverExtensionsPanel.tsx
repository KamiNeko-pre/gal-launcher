import { useState } from "react";
import { Bookmark, ExternalLink, Plus, Puzzle, Search, Shield, Sparkles, Trash2 } from "lucide-react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import type { CustomBookmark, ExtensionSummary, Game, MetadataCandidate } from "../../domain/types";
import { useUiStore } from "../../stores/uiStore";

function expandBookmarkUrl(template: string, game: Game | null): string {
  const title = encodeURIComponent(game?.title || "");
  const orig = encodeURIComponent(game?.originalTitle || game?.title || "");
  const dev = encodeURIComponent(game?.developer || "");
  return template
    .replace(/\{title\}/g, title)
    .replace(/\{originalTitle\}/g, orig)
    .replace(/\{developer\}/g, dev);
}

export function DiscoverExtensionsPanel({
  selectedGame,
  bookmarks,
  extensions,
  loadError = "",
  onRetryLoad,
  onBookmarksChange,
  onExtensionsChange
}: {
  selectedGame: Game | null;
  bookmarks: CustomBookmark[];
  extensions: ExtensionSummary[];
  loadError?: string;
  onRetryLoad?: () => void;
  onBookmarksChange: (next: CustomBookmark[]) => void;
  onExtensionsChange: (next: ExtensionSummary[]) => void;
}) {
  const showToast = useUiStore((s) => s.showToast);
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);

  const [addingBookmark, setAddingBookmark] = useState(false);
  const [bmName, setBmName] = useState("");
  const [bmTemplate, setBmTemplate] = useState("");
  const [bmFormError, setBmFormError] = useState("");
  const [bmResolveNote, setBmResolveNote] = useState("");
  const [resolvingUrl, setResolvingUrl] = useState(false);
  const [importingExt, setImportingExt] = useState(false);
  const [extJson, setExtJson] = useState("");
  const [pendingDeleteExtId, setPendingDeleteExtId] = useState<string | null>(null);
  const [extKeyword, setExtKeyword] = useState("");
  const [extResults, setExtResults] = useState<MetadataCandidate[]>([]);
  const [hasSearchedExt, setHasSearchedExt] = useState(false);
  const [busy, setBusy] = useState(false);

  async function handleOpenBookmark(bm: CustomBookmark) {
    const url = expandBookmarkUrl(bm.urlTemplate, selectedGame);
    try {
      await getLauncherApi().window.openExternalUrl(url);
    } catch (err) {
      pushErrorNotice({
        severity: "modal",
        title: "打开跳转书签失败",
        guidance: "请确认链接模板格式为 http/https。",
        details: normalizeApiError(err).message,
        actions: [{ label: "重试打开", variant: "primary", run: () => handleOpenBookmark(bm) }]
      });
    }
  }

  async function handleResolveBookmarkUrl() {
    const raw = bmTemplate.trim();
    if (!raw) {
      setBmFormError("请先粘贴任意游戏页面或搜索结果网址，再点击自动解析");
      return;
    }
    setBmFormError("");
    setBmResolveNote("");
    setResolvingUrl(true);
    try {
      const resolved = await getLauncherApi().metadata.resolveBookmarkURL(raw);
      setBmTemplate(resolved.urlTemplate);
      if (!bmName.trim() && resolved.name) {
        setBmName(resolved.name);
      }
      setBmResolveNote(resolved.note || "已生成可用搜索模板");
    } catch (err) {
      const msg = normalizeApiError(err).message;
      setBmFormError(msg);
      pushErrorNotice({
        severity: "modal",
        title: "未能自动解析该网址",
        guidance: "如果目标站点由前端脚本动态搜索，请先在该站内搜一次任意关键词，再复制搜索结果页链接过来即可。",
        details: msg,
        actions: [{ label: "重试解析", variant: "primary", run: () => handleResolveBookmarkUrl() }]
      });
    } finally {
      setResolvingUrl(false);
    }
  }

  function toggleBookmarkPlaceholder() {
    if (bmTemplate.includes("{originalTitle}")) {
      setBmTemplate((cur) => cur.replace(/\{originalTitle\}/g, "{title}"));
      return;
    }
    if (bmTemplate.includes("{title}")) {
      setBmTemplate((cur) => cur.replace(/\{title\}/g, "{originalTitle}"));
    }
  }

  async function submitBookmark() {
    let name = bmName.trim();
    let urlTemplate = bmTemplate.trim();
    if (!urlTemplate) {
      setBmFormError("请粘贴网页链接或填写 URL 模板");
      return;
    }
    if (!/\{(title|originalTitle|developer|query|keyword)\}/.test(urlTemplate)) {
      setResolvingUrl(true);
      try {
        const resolved = await getLauncherApi().metadata.resolveBookmarkURL(urlTemplate);
        urlTemplate = resolved.urlTemplate;
        setBmTemplate(resolved.urlTemplate);
        if (!name && resolved.name) {
          name = resolved.name;
          setBmName(resolved.name);
        }
        setBmResolveNote(resolved.note || "已自动识别搜索模板");
      } catch (err) {
        setBmFormError(normalizeApiError(err).message);
        return;
      } finally {
        setResolvingUrl(false);
      }
    }
    if (!name || !/^https?:\/\//i.test(urlTemplate)) {
      setBmFormError("请填写书签名称和以 http:// 或 https:// 开头的网址");
      return;
    }
    setBmFormError("");
    setBusy(true);
    try {
      const next = await getLauncherApi().metadata.saveCustomBookmarks([
        ...bookmarks,
        { id: `custom-${Date.now()}`, name, urlTemplate, builtIn: false }
      ]);
      onBookmarksChange(next);
      setBmName("");
      setBmTemplate("");
      setBmResolveNote("");
      setAddingBookmark(false);
      showToast(`已添加书签「${name}」`);
    } catch (err) {
      pushErrorNotice({
        severity: "modal",
        title: "保存书签失败",
        guidance: "请稍后重试。",
        details: normalizeApiError(err).message,
        actions: [{ label: "重试保存", variant: "primary", run: () => submitBookmark() }]
      });
    } finally {
      setBusy(false);
    }
  }

  async function handleAddBookmark(e: React.FormEvent) {
    e.preventDefault();
    await submitBookmark();
  }

  async function handleRemoveBookmark(id: string) {
    setBusy(true);
    try {
      const next = await getLauncherApi().metadata.saveCustomBookmarks(bookmarks.filter((b) => b.id !== id));
      onBookmarksChange(next);
      showToast("已删除自定义书签");
    } catch (err) {
      pushErrorNotice({
        severity: "modal",
        title: "删除书签失败",
        guidance: "请重试。",
        details: normalizeApiError(err).message,
        actions: [{ label: "重试删除", variant: "primary", run: () => handleRemoveBookmark(id) }]
      });
    } finally {
      setBusy(false);
    }
  }

  async function submitImportExt() {
    if (!extJson.trim()) return;
    setBusy(true);
    try {
      const summary = await getLauncherApi().metadata.importDeclarativeExtension(extJson.trim());
      onExtensionsChange([...extensions.filter((x) => x.id !== summary.id), summary]);
      setExtJson("");
      setImportingExt(false);
      showToast(`已导入扩展「${summary.name}」`);
    } catch (err) {
      pushErrorNotice({
        severity: "modal",
        title: "导入扩展源 JSON 失败",
        guidance: "请检查粘贴的配置是否完整，确保包含名称、搜索网址以及允许访问的网站域名。",
        details: normalizeApiError(err).message,
        actions: [{ label: "重试导入", variant: "primary", run: () => submitImportExt() }]
      });
    } finally {
      setBusy(false);
    }
  }

  async function handleImportExt(e: React.FormEvent) {
    e.preventDefault();
    await submitImportExt();
  }

  async function handleToggleExt(id: string, enabled: boolean) {
    try {
      onExtensionsChange(await getLauncherApi().metadata.toggleExtension(id, enabled));
    } catch (err) {
      pushErrorNotice({
        severity: "modal",
        title: "切换扩展状态失败",
        guidance: "请重试。",
        details: normalizeApiError(err).message,
        actions: [{ label: "重试", variant: "primary", run: () => handleToggleExt(id, enabled) }]
      });
    }
  }

  async function handleDeleteExt(id: string) {
    try {
      onExtensionsChange(await getLauncherApi().metadata.deleteExtension(id));
      setPendingDeleteExtId(null);
      showToast("已移除扩展");
    } catch (err) {
      pushErrorNotice({
        severity: "modal",
        title: "删除扩展失败",
        guidance: "请重试。",
        details: normalizeApiError(err).message,
        actions: [{ label: "重试删除", variant: "primary", run: () => handleDeleteExt(id) }]
      });
    }
  }

  async function runSearchExt(kw: string) {
    if (!kw.trim()) return;
    setBusy(true);
    try {
      const list = await getLauncherApi().metadata.searchExtensions(kw.trim());
      setExtResults(Array.isArray(list) ? list : []);
      setHasSearchedExt(true);
    } catch (err) {
      pushErrorNotice({
        severity: "modal",
        title: "扩展检索失败",
        guidance: "请检查扩展状态、域名白名单和网络连接。",
        details: normalizeApiError(err).message,
        actions: [{ label: "重试扩展检索", variant: "primary", run: () => runSearchExt(kw) }]
      });
    } finally {
      setBusy(false);
    }
  }

  async function handleSearchExt(e: React.FormEvent) {
    e.preventDefault();
    await runSearchExt(extKeyword);
  }

  return (
    <div className="discover-side-panels">
      {loadError && (
        <div className="provider-blocked" role="alert" style={{ gridColumn: "1 / -1", marginTop: 0 }}>
          加载书签与扩展列表失败：{loadError}{" "}
          {onRetryLoad && (
            <button type="button" className="text-button" onClick={onRetryLoad}>
              重新加载
            </button>
          )}
        </div>
      )}
      <section className="discover-panel">
        <div className="discover-panel-head">
          <strong><Bookmark size={14} /> 站外快捷跳转书签</strong>
          <button type="button" className="text-button" onClick={() => setAddingBookmark((v) => !v)}>
            <Plus size={13} /> {addingBookmark ? "取消" : "新增"}
          </button>
        </div>
        <small className="sheet-hint">
          {selectedGame
            ? `当前代入作品：${selectedGame.originalTitle || selectedGame.title}`
            : "当前未选中作品，点击将以空关键词打开"}
        </small>
        <div className="discover-bookmark-row">
          {bookmarks.map((bm) => (
            <div key={bm.id} className="discover-bookmark-chip">
              <button type="button" className="soft-button" onClick={() => void handleOpenBookmark(bm)}>
                <ExternalLink size={12} /> {bm.name}
              </button>
              {!bm.builtIn && (
                <button
                  type="button"
                  className="icon-button"
                  aria-label={`删除书签 ${bm.name}`}
                  disabled={busy}
                  onClick={() => void handleRemoveBookmark(bm.id)}
                >
                  <Trash2 size={12} />
                </button>
              )}
            </div>
          ))}
        </div>
        {addingBookmark && (
          <form className="discover-inline-form" onSubmit={(e) => void handleAddBookmark(e)}>
            <div className="discover-bookmark-url-row">
              <input
                value={bmTemplate}
                onChange={(e) => {
                  setBmTemplate(e.target.value);
                  setBmFormError("");
                  setBmResolveNote("");
                }}
                placeholder="粘贴任意游戏页或搜索页网址，点右侧自动解析"
                aria-label="书签 URL 模板"
              />
              <button
                type="button"
                className="soft-button"
                disabled={busy || resolvingUrl || !bmTemplate.trim()}
                onClick={() => void handleResolveBookmarkUrl()}
              >
                <Sparkles size={12} /> {resolvingUrl ? "解析中…" : "自动解析"}
              </button>
            </div>
            <input
              value={bmName}
              onChange={(e) => {
                setBmName(e.target.value);
                setBmFormError("");
              }}
              placeholder="书签名称（自动解析时会顺带识别站点名）"
              aria-label="书签名称"
            />
            {bmResolveNote && (
              <div className="discover-resolve-preview">
                <small className="sheet-hint">{bmResolveNote}</small>
                {(bmTemplate.includes("{originalTitle}") || bmTemplate.includes("{title}")) && (
                  <button type="button" className="text-button" onClick={toggleBookmarkPlaceholder}>
                    切换为{bmTemplate.includes("{originalTitle}") ? "译名搜索" : "原名搜索"}
                  </button>
                )}
              </div>
            )}
            {bmTemplate && /\{(title|originalTitle|developer|query|keyword)\}/.test(bmTemplate) && selectedGame && (
              <small className="sheet-hint discover-url-preview">
                将打开：{expandBookmarkUrl(bmTemplate, selectedGame)}
              </small>
            )}
            {bmFormError && <small className="provider-blocked" role="alert" style={{ marginTop: 0 }}>{bmFormError}</small>}
            <button type="submit" className="play-button" disabled={busy || resolvingUrl}>保存书签</button>
          </form>
        )}
      </section>

      <section className="discover-panel">
        <div className="discover-panel-head">
          <strong><Puzzle size={14} /> 扩展搜索源（JSON）</strong>
          <button type="button" className="text-button" onClick={() => setImportingExt((v) => !v)}>
            <Plus size={13} /> {importingExt ? "收起" : "导入源 JSON"}
          </button>
        </div>
        {importingExt && (
          <form className="discover-inline-form" onSubmit={(e) => void handleImportExt(e)}>
            <textarea
              rows={4}
              value={extJson}
              onChange={(e) => setExtJson(e.target.value)}
              placeholder="粘贴第三方搜索源 JSON 配置内容"
              aria-label="扩展 JSON 内容"
            />
            <button type="submit" className="play-button" disabled={busy || !extJson.trim()}>导入扩展</button>
          </form>
        )}
        {extensions.length > 0 ? (
          <div className="discover-ext-list">
            {extensions.map((ext) => (
              <div key={ext.id} className="discover-ext-item">
                <div>
                  <strong>{ext.name} <small>v{ext.version}</small></strong>
                  <small className="discover-domain-allowlist">
                    <Shield size={11} /> 允许访问域名：{ext.domains.join(", ") || "无"}
                  </small>
                </div>
                <div className="discover-ext-actions">
                  <label className="discover-ext-toggle">
                    <input
                      type="checkbox"
                      checked={ext.enabled}
                      onChange={(e) => void handleToggleExt(ext.id, e.target.checked)}
                    />
                    <span>{ext.enabled ? "已启用" : "已停用"}</span>
                  </label>
                  {pendingDeleteExtId === ext.id ? (
                    <>
                      <button type="button" className="soft-button danger" onClick={() => void handleDeleteExt(ext.id)}>确认</button>
                      <button type="button" className="soft-button" onClick={() => setPendingDeleteExtId(null)}>取消</button>
                    </>
                  ) : (
                    <button type="button" className="icon-button" aria-label={`删除扩展 ${ext.name}`} onClick={() => setPendingDeleteExtId(ext.id)}>
                      <Trash2 size={13} />
                    </button>
                  )}
                </div>
              </div>
            ))}
          </div>
        ) : (
          <p className="sheet-hint">尚未导入扩展源；导入后可在本页直接搜索外部站点资料，且仅允许访问配置内声明的网站域名。</p>
        )}
        {extensions.some((e) => e.enabled) && (
          <form className="discover-ext-search" onSubmit={(e) => void handleSearchExt(e)}>
            <input
              value={extKeyword}
              onChange={(e) => setExtKeyword(e.target.value)}
              placeholder="使用已启用扩展检索关键词…"
              aria-label="扩展检索关键词"
            />
            <button type="submit" className="soft-button" disabled={busy}><Search size={13} /> 检索</button>
          </form>
        )}
        {extResults.length > 0 ? (
          <div className="discover-ext-results">
            {extResults.slice(0, 5).map((cand) => (
              <div key={`${cand.source}-${cand.sourceId}-${cand.title}`} className="discover-ext-hit">
                <span>{cand.title}</span>
                <small>{cand.source} · {cand.developer || cand.releaseDate || ""}</small>
              </div>
            ))}
          </div>
        ) : (
          hasSearchedExt && !busy && (
            <p className="sheet-hint">未从已启用的扩展中找到匹配条目，可尝试更换关键词或检查扩展解析规则。</p>
          )
        )}
      </section>
    </div>
  );
}
