import { useCallback, useEffect, useRef, useState } from "react";
import { BookmarkPlus, Check, Compass, ExternalLink, Search, X } from "lucide-react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import { isVirtualWishlistGame } from "../../domain/gameUtils";
import { isDiscoverItemNsfw } from "../../domain/nsfw";
import type { DiscoverFeedRequest, DiscoverItem } from "../../domain/types";
import { useFilterStore } from "../../stores/filterStore";
import { useLibraryStore } from "../../stores/libraryStore";
import { useUiStore } from "../../stores/uiStore";

const SOURCES: readonly { id: DiscoverFeedRequest["source"]; label: string }[] = [
  { id: "ymgal", label: "月幕 Galgame" },
  { id: "bangumi", label: "Bangumi" },
  { id: "vndb", label: "VNDB" }
];

const MODES: readonly { id: DiscoverFeedRequest["mode"]; label: string }[] = [
  { id: "recent", label: "近期新作" },
  { id: "top", label: "高分榜" },
  { id: "chinese", label: "官中" }
];

export function DiscoverModal() {
  const isOpen = useUiStore((s) => s.isDiscoverOpen);
  const setIsOpen = useUiStore((s) => s.setIsDiscoverOpen);
  const setIsInfoOpen = useUiStore((s) => s.setIsInfoOpen);
  const showToast = useUiStore((s) => s.showToast);
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);

  const setSelectedId = useFilterStore((s) => s.setSelectedId);
  const selectCollectionScope = useFilterStore((s) => s.selectCollectionScope);
  const setViewMode = useFilterStore((s) => s.setViewMode);
  const games = useLibraryStore((s) => s.games);
  const applyAuthoritativeGame = useLibraryStore((s) => s.applyAuthoritativeGame);

  const [source, setSource] = useState<DiscoverFeedRequest["source"]>("ymgal");
  const [mode, setMode] = useState<DiscoverFeedRequest["mode"]>("recent");
  const [queryDraft, setQueryDraft] = useState("");
  const [query, setQuery] = useState("");
  const [page, setPage] = useState(1);
  const [items, setItems] = useState<DiscoverItem[]>([]);
  const [hasMore, setHasMore] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [addingKey, setAddingKey] = useState<string | null>(null);
  const [erroredCovers, setErroredCovers] = useState<Set<string>>(new Set());
  const feedSeqRef = useRef(0);

  const loadFeed = useCallback(async (req: DiscoverFeedRequest) => {
    const seq = ++feedSeqRef.current;
    setLoading(true);
    setError("");
    setItems([]);
    setHasMore(false);
    setErroredCovers(new Set());
    try {
      const res = await getLauncherApi().metadata.fetchDiscoverFeed(req);
      if (seq !== feedSeqRef.current) return;
      setItems(Array.isArray(res.items) ? res.items : []);
      setHasMore(Boolean(res.hasMore));
      setErroredCovers(new Set());
    } catch (err) {
      if (seq !== feedSeqRef.current) return;
      setItems([]);
      setHasMore(false);
      setErroredCovers(new Set());
      setError(normalizeApiError(err, "加载发现列表失败").message);
    } finally {
      if (seq === feedSeqRef.current) {
        setLoading(false);
      }
    }
  }, []);

  useEffect(() => {
    if (!isOpen) return;
    void loadFeed({ source, mode, query: query || undefined, page });
  }, [isOpen, source, mode, query, page, loadFeed]);

  if (!isOpen) return null;

  function findLibraryMatch(item: DiscoverItem): string | undefined {
    if (item.inLibraryGameId) return item.inLibraryGameId;
    const hit = games.find(
      (g) =>
        (g.metadataSource === item.source && g.metadataSourceId === item.sourceId) ||
        g.title === item.title ||
        (item.originalTitle && g.originalTitle === item.originalTitle)
    );
    return hit?.id;
  }

  async function handleAddWishlist(item: DiscoverItem) {
    const key = `${item.source}:${item.sourceId}`;
    setAddingKey(key);
    try {
      const created = await getLauncherApi().metadata.addDiscoverItemToWishlist(item);
      applyAuthoritativeGame(created);
      setItems((cur) =>
        cur.map((entry) =>
          entry.source === item.source && entry.sourceId === item.sourceId
            ? { ...entry, inLibraryGameId: created.id }
            : entry
        )
      );
      showToast(`已将「${created.title}」加入想玩清单（与本地游戏库分开存放，可在分类切换查看）`);
    } catch (err) {
      pushErrorNotice({
        severity: "modal",
        title: "加入想玩失败",
        guidance: "原有游戏库未被修改，请重试。",
        details: normalizeApiError(err).message,
        actions: [{ label: "重试加入", variant: "primary", run: () => handleAddWishlist(item) }]
      });
    } finally {
      setAddingKey(null);
    }
  }

  function handleOpenOfficial(url: string) {
    void getLauncherApi()
      .window.openExternalUrl(url)
      .catch((err) => {
        pushErrorNotice({
          severity: "modal",
          title: "打开官方页面失败",
          guidance: "请检查链接协议或默认浏览器设置。",
          details: normalizeApiError(err).message,
          actions: [{ label: "重试打开", variant: "primary", run: () => handleOpenOfficial(url) }]
        });
      });
  }

  return (
    <div
      className="modal-backdrop"
      onClick={(e) => {
        if (e.target === e.currentTarget) setIsOpen(false);
      }}
    >
      <section className="modal discover-modal" role="dialog" aria-modal="true" aria-labelledby="discover-modal-title">
        <div className="modal-header">
          <h2 id="discover-modal-title">
            <Compass size={18} /> 发现游戏
          </h2>
          <button type="button" className="icon-button" aria-label="关闭发现页" onClick={() => setIsOpen(false)}>
            <X size={18} />
          </button>
        </div>

        <div className="discover-toolbar">
          <div className="discover-pills" role="tablist" aria-label="发现数据源">
            {SOURCES.map((s) => (
              <button
                key={s.id}
                type="button"
                role="tab"
                aria-selected={source === s.id}
                className={`settings-tab ${source === s.id ? "active" : ""}`}
                onClick={() => {
                  setSource(s.id);
                  setPage(1);
                }}
              >
                {s.label}
              </button>
            ))}
          </div>

          <div className="discover-pills" role="group" aria-label="发现模式">
            {MODES.map((m) => (
              <button
                key={m.id}
                type="button"
                className={`provider-capability ${mode === m.id ? "on" : ""}`}
                onClick={() => {
                  setMode(m.id);
                  setPage(1);
                }}
              >
                {m.label}
              </button>
            ))}
          </div>

          <form
            className="discover-search-form"
            onSubmit={(e) => {
              e.preventDefault();
              setQuery(queryDraft.trim());
              setPage(1);
            }}
          >
            <input
              value={queryDraft}
              onChange={(e) => setQueryDraft(e.target.value)}
              placeholder="按标题或关键词筛选…"
              aria-label="发现页搜索关键词"
            />
            <button type="submit" className="soft-button">
              <Search size={14} /> 搜索
            </button>
          </form>
        </div>

        {error && (
          <p className="provider-blocked" role="alert" style={{ margin: "0 20px 10px" }}>
            {error}{" "}
            <button type="button" className="text-button" onClick={() => void loadFeed({ source, mode, query: query || undefined, page })}>
              重试
            </button>
          </p>
        )}

        <div className="discover-grid">
          {loading && items.length === 0 ? (
            <p className="candidate-empty">正在加载 {source.toUpperCase()} 榜单…</p>
          ) : error && items.length === 0 ? null : items.length === 0 ? (
            <p className="candidate-empty">暂无匹配的官方条目</p>
          ) : (
            items.map((item) => {
              const libId = findLibraryMatch(item);
              const itemKey = `${item.source}:${item.sourceId}`;
              const hasOfficialChinese = Boolean(
                item.hasChinese === true ||
                  (item.hasChinese !== false && item.tags?.some((t) => t === "官中" || t === "官方中文"))
              );
              const displayTags = (item.tags || [])
                .filter((t) => t && !(hasOfficialChinese && (t === "官中" || t === "官方中文")))
                .slice(0, 3);
              const coverFailed = !item.coverUrl || erroredCovers.has(itemKey);
              return (
                <article key={itemKey} className="discover-card" data-nsfw={isDiscoverItemNsfw(item) ? "true" : undefined}>
                  <div className="discover-card-art">
                    {!coverFailed ? (
                      <img
                        src={item.coverUrl}
                        alt={item.title}
                        loading="lazy"
                        onError={() => setErroredCovers((cur) => new Set(cur).add(itemKey))}
                      />
                    ) : (
                      <span>{item.source.toUpperCase()}</span>
                    )}
                  </div>
                  <div className="discover-card-body">
                    <div className="discover-card-head">
                      <strong title={item.title}>{item.title}</strong>
                      {hasOfficialChinese && <em className="discover-badge">官中</em>}
                    </div>
                    {item.originalTitle && item.originalTitle !== item.title && (
                      <small className="discover-orig" title={item.originalTitle}>{item.originalTitle}</small>
                    )}
                    <div className="discover-meta-row">
                      {typeof item.rating === "number" && item.rating > 0 && (
                        <span className="discover-rating">
                          ★ {item.rating.toFixed(1)}
                          {item.ratingCount ? ` (${item.ratingCount})` : ""}
                        </span>
                      )}
                      {(item.developer || item.releaseDate) && (
                        <small className="discover-meta">
                          {[item.developer, item.releaseDate].filter(Boolean).join(" · ")}
                        </small>
                      )}
                    </div>
                    {displayTags.length > 0 && (
                      <div className="discover-tags">
                        {displayTags.map((tag) => (
                          <span key={tag} className="discover-tag-chip">
                            {tag}
                          </span>
                        ))}
                      </div>
                    )}
                    <div className="discover-card-actions">
                      {item.officialUrl && (
                        <button type="button" className="soft-button" onClick={() => handleOpenOfficial(item.officialUrl)}>
                          <ExternalLink size={12} /> 官方页
                        </button>
                      )}
                      {libId ? (
                        (() => {
                          const linkedGame = games.find((g) => g.id === libId);
                          const isWish = linkedGame ? isVirtualWishlistGame(linkedGame) : true;
                          return (
                            <button
                              type="button"
                              className="soft-button"
                              onClick={() => {
                                setViewMode("library");
                                selectCollectionScope(isWish ? "wishlist" : "all");
                                setSelectedId(libId);
                                setIsOpen(false);
                                setIsInfoOpen(true);
                              }}
                            >
                              <Check size={12} /> {isWish ? "已在想玩清单" : "已在游戏库"}
                            </button>
                          );
                        })()
                      ) : (
                        <button
                          type="button"
                          className="play-button"
                          disabled={addingKey === itemKey}
                          onClick={() => void handleAddWishlist(item)}
                        >
                          <BookmarkPlus size={13} /> {addingKey === itemKey ? "添加中…" : "+ 想玩"}
                        </button>
                      )}
                    </div>
                  </div>
                </article>
              );
            })
          )}
        </div>

        <div className="discover-pagination">
          <button type="button" className="soft-button" disabled={loading || page <= 1} onClick={() => setPage((p) => Math.max(1, p - 1))}>
            上一页
          </button>
          <span>第 {page} 页</span>
          <button type="button" className="soft-button" disabled={loading || !hasMore} onClick={() => setPage((p) => p + 1)}>
            下一页
          </button>
        </div>
      </section>
    </div>
  );
}
