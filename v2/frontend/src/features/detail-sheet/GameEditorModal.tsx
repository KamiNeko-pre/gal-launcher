import { useEffect, useRef, useState } from "react";
import { ImagePlus, X } from "lucide-react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import {
  createEditableDraft,
  diffGameDraft,
  normalizeTags,
  parseRatingInput,
  type EditableGameDraft
} from "../../domain/gameUtils";
import { extractDroppedImagePath } from "../../domain/imageDrop";
import {
  GAME_STATUSES,
  type GameStatus,
  type MagpiePresetId,
  type MagpiePresetOption,
  type SavePathCandidate
} from "../../domain/types";
import { useLibraryStore } from "../../stores/libraryStore";
import { useUiStore } from "../../stores/uiStore";

export function GameEditorModal() {
  const editingGameId = useUiStore((s) => s.editingGameId);
  const closeEditor = useUiStore((s) => s.closeEditor);
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);
  const showToast = useUiStore((s) => s.showToast);

  const game = useLibraryStore((s) => (editingGameId ? s.gamesById[editingGameId] ?? null : null));
  const bookshelves = useLibraryStore((s) => s.bookshelves);
  const patchGame = useLibraryStore((s) => s.patchGame);

  const baselineRef = useRef<EditableGameDraft | null>(null);
  const [draft, setDraft] = useState<EditableGameDraft | null>(null);
  const [ratingText, setRatingText] = useState("");
  const [ratingError, setRatingError] = useState("");
  const [tagsText, setTagsText] = useState("");
  const [savePathsText, setSavePathsText] = useState("");
  const [saveCandidates, setSaveCandidates] = useState<SavePathCandidate[] | null>(null);
  const [locatingSave, setLocatingSave] = useState(false);
  const [saving, setSaving] = useState(false);
  const [presets, setPresets] = useState<MagpiePresetOption[]>([]);
  const [launchIconUrl, setLaunchIconUrl] = useState("");
  const [launchIconType, setLaunchIconType] = useState("UNKNOWN");
  const [pickingLaunchFile, setPickingLaunchFile] = useState(false);
  const [confirmDiscardOpen, setConfirmDiscardOpen] = useState(false);

  useEffect(() => {
    setConfirmDiscardOpen(false);
    if (!game) {
      baselineRef.current = null;
      setDraft(null);
      setRatingText("");
      setRatingError("");
      return;
    }
    const base = createEditableDraft(game);
    baselineRef.current = base;
    setDraft(createEditableDraft(game));
    setRatingText(base.rating > 0 ? String(base.rating) : "");
    setRatingError("");
    setTagsText(base.tags.join(", "));
    setSavePathsText(base.savePaths.join("\n"));
    setSaveCandidates(null);
    setLocatingSave(false);
  }, [game?.id]);

  const computeHasUnsavedChanges = () => {
    if (!game || !draft || !baselineRef.current) return false;
    const parsedRating = parseRatingInput(ratingText);
    if (parsedRating === null) return true;
    const normalizedDraft: EditableGameDraft = {
      ...draft,
      rating: parsedRating,
      tags: normalizeTags(tagsText),
      savePaths: savePathsText
        .split(/\r?\n/)
        .map((line) => line.trim())
        .filter(Boolean)
    };
    const latestGame = useLibraryStore.getState().gamesById[game.id];
    return diffGameDraft(baselineRef.current, normalizedDraft, latestGame?.localeEmulator) !== null;
  };

  useEffect(() => {
    if (!editingGameId) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.defaultPrevented) return;
      const ui = useUiStore.getState();
      if (ui.errorNotices.some((item) => (item.severity ?? "modal") === "modal")) return;
      if (saving) {
        event.preventDefault();
        return;
      }
      event.preventDefault();
      event.stopPropagation();
      if (!computeHasUnsavedChanges() || confirmDiscardOpen) {
        setConfirmDiscardOpen(false);
        closeEditor();
      } else {
        setConfirmDiscardOpen(true);
      }
    };
    window.addEventListener("keydown", onKeyDown, true);
    return () => window.removeEventListener("keydown", onKeyDown, true);
  });

  useEffect(() => {
    if (!editingGameId) return;
    void getLauncherApi()
      .integration.getMagpiePresets()
      .then((list) => setPresets(Array.isArray(list) ? list : []))
      .catch((error) => {
        console.warn("[editor] getMagpiePresets failed", normalizeApiError(error).message);
      });
  }, [editingGameId]);

  const draftExecutablePath = draft?.executablePath?.trim() || "";
  useEffect(() => {
    if (!editingGameId || !draftExecutablePath) {
      setLaunchIconUrl("");
      setLaunchIconType("UNKNOWN");
      return;
    }
    let active = true;
    void getLauncherApi()
      .import.getLaunchIconMetadata(draftExecutablePath)
      .then((meta) => {
        if (!active) return;
        setLaunchIconUrl(meta?.iconDataUrl || "");
        setLaunchIconType(meta?.fileType || "UNKNOWN");
      })
      .catch((error) => {
        console.warn("[editor] getLaunchIconMetadata failed", normalizeApiError(error).message);
        if (!active) return;
        setLaunchIconUrl("");
        setLaunchIconType("UNKNOWN");
      });
    return () => {
      active = false;
    };
  }, [editingGameId, draftExecutablePath]);

  useEffect(() => {
    if (!editingGameId || !game || !draft) return;
    const onBack = (event: Event) => { event.preventDefault(); requestClose(); };
    window.addEventListener("gal:request-editor-close", onBack);
    return () => window.removeEventListener("gal:request-editor-close", onBack);
  });

  if (!editingGameId || !game || !draft) return null;

  function requestClose() {
    if (saving) return;
    if (!computeHasUnsavedChanges()) {
      setConfirmDiscardOpen(false);
      closeEditor();
      return;
    }
    setConfirmDiscardOpen(true);
  }

  function addSavePath(path: string) {
    const key = (value: string) => value.trim().replace(/\//g, "\\").replace(/\\+$/, "").toLowerCase();
    setSavePathsText((text) => {
      const paths = text.split(/\r?\n/).map((p) => p.trim()).filter(Boolean);
      if (!paths.some((p) => key(p) === key(path))) paths.push(path);
      return paths.join("\n");
    });
    setSaveCandidates((current) =>
      current?.filter((c) => key(c.path) !== key(path) && key(c.portablePath || c.path) !== key(path)) ?? null
    );
  }

  async function locateSave(mode: "file" | "folder" | "find") {
    if (!editingGameId) return;
    const id = editingGameId;
    setLocatingSave(true);
    try {
      const api = getLauncherApi().backup;
      if (mode === "find") {
        let candidates: SavePathCandidate[] = [];
        if (typeof api.discoverSavePathCandidates === "function") {
          candidates = await api.discoverSavePathCandidates(id);
        } else {
          const paths = await api.findSavePathCandidates(id);
          candidates = (paths || []).map((path) => ({
            path,
            portablePath: path,
            reason: "常见存档目录",
            fileCount: 0,
            confidence: "medium" as const
          }));
        }
        if (useUiStore.getState().editingGameId !== id) return;
        setSaveCandidates(candidates);
        if (!candidates.length) showToast("未在游戏目录及系统常见位置找到匹配的存档；请手动选择文件或文件夹。");
      } else {
        const picked = await api.pickSavePath(id, mode === "folder");
        if (picked && useUiStore.getState().editingGameId === id) addSavePath(picked);
      }
    } catch (err) {
      if (useUiStore.getState().editingGameId === id) {
        pushErrorNotice({ title: "查找存档位置失败", guidance: "仍可在存档路径框中粘贴完整路径。", details: normalizeApiError(err).message });
      }
    } finally {
      if (useUiStore.getState().editingGameId === id) setLocatingSave(false);
    }
  }

  async function handleSave() {
    if (!game || !draft || !baselineRef.current) return;
    const parsedRating = parseRatingInput(ratingText);
    if (parsedRating === null) {
      setRatingError("个人评分需在 0–10 之间，或留空清空。");
      return;
    }
    setRatingError("");
    const normalizedDraft: EditableGameDraft = {
      ...draft,
      rating: parsedRating,
      tags: normalizeTags(tagsText),
      savePaths: savePathsText
        .split(/\r?\n/)
        .map((line) => line.trim())
        .filter(Boolean)
    };
    const latestGame = useLibraryStore.getState().gamesById[game.id];
    const patch = diffGameDraft(baselineRef.current, normalizedDraft, latestGame?.localeEmulator);
    if (!patch) {
      setConfirmDiscardOpen(false);
      closeEditor();
      return;
    }
    setSaving(true);
    try {
      await patchGame(game.id, patch);
      setConfirmDiscardOpen(false);
      closeEditor();
      showToast("已保存修改");
    } catch (error) {
      pushErrorNotice({
        title: "保存资料失败",
        guidance: "你的编辑仍保留在当前弹窗中，可点击“重试保存”或继续修改。",
        details: normalizeApiError(error).message,
        actionLabel: "重试保存",
        onRecover: () => handleSave()
      });
    } finally {
      setSaving(false);
    }
  }

  async function handlePickImage(field: "coverPath" | "backgroundPath") {
    try {
      const picked = await getLauncherApi().import.pickImage();
      if (picked) setDraft((cur) => (cur ? { ...cur, [field]: picked } : cur));
    } catch (error) {
      pushErrorNotice({
        title: "选择本地图片失败",
        guidance: "请确认图片路径可读后重试。",
        details: normalizeApiError(error).message,
        actionLabel: "重新选择",
        onRecover: () => handlePickImage(field)
      });
    }
  }

  async function handlePickLaunchFile() {
    setPickingLaunchFile(true);
    try {
      const picked = await getLauncherApi().import.pickLaunchFile(draft?.executablePath || undefined);
      if (picked?.executablePath) {
        setDraft((cur) =>
          cur
            ? {
                ...cur,
                executablePath: picked.executablePath,
                workingDirectory: cur.workingDirectory.trim()
                  ? cur.workingDirectory
                  : picked.workingDirectory || cur.workingDirectory
              }
            : cur
        );
        if (picked.launchIconDataUrl) setLaunchIconUrl(picked.launchIconDataUrl);
        if (picked.launchFileType) setLaunchIconType(picked.launchFileType);
      }
    } catch (error) {
      pushErrorNotice({
        title: "选择启动文件失败",
        guidance: "请确认选择了有效的可执行文件或快捷方式。",
        details: normalizeApiError(error).message,
        actionLabel: "重新选择",
        onRecover: () => handlePickLaunchFile()
      });
    } finally {
      setPickingLaunchFile(false);
    }
  }

  async function handlePickLeProc() {
    try {
      const picked = await getLauncherApi().import.pickLaunchFile(draft?.localeEmulator.executablePath || undefined);
      if (picked?.executablePath) {
        setDraft((cur) =>
          cur
            ? { ...cur, localeEmulator: { enabled: true, executablePath: picked.executablePath } }
            : cur
        );
      }
    } catch (error) {
      pushErrorNotice({
        title: "选择 LEProc 失败",
        guidance: "请确认已选择有效的可执行文件。",
        details: normalizeApiError(error).message,
        actionLabel: "重新选择",
        onRecover: () => handlePickLeProc()
      });
    }
  }

  return (
    <div className="modal-backdrop" onClick={(e) => { if (e.target === e.currentTarget) requestClose(); }}>
      <section className="modal" role="dialog" aria-modal="true" aria-labelledby="edit-game-title">
        <div className="modal-header">
          <h2 id="edit-game-title">编辑资料</h2>
          <button type="button" className="icon-button" aria-label="关闭编辑" disabled={saving} onClick={requestClose}>
            <X size={18} />
          </button>
        </div>

        <div className="editor-sections">
          <fieldset className="form-group">
            <legend>基础信息</legend>
            <div className="form-grid">
              <label>
                标题
                <input value={draft.title} onChange={(e) => setDraft({ ...draft, title: e.target.value })} />
              </label>
              <label>
                原名
                <input value={draft.originalTitle} onChange={(e) => setDraft({ ...draft, originalTitle: e.target.value })} />
              </label>
              <label className="full form-checkbox-row">
                <input
                  type="checkbox"
                  checked={draft.preferProviderName}
                  onChange={(e) => setDraft({ ...draft, preferProviderName: e.target.checked })}
                />
                <span>优先显示资料源标题（即使已手工改名，仅影响显示）</span>
              </label>
              <label>
                会社
                <input value={draft.developer} onChange={(e) => setDraft({ ...draft, developer: e.target.value })} />
              </label>
              <label>
                发售日期
                <input value={draft.releaseDate} onChange={(e) => setDraft({ ...draft, releaseDate: e.target.value })} placeholder="YYYY-MM-DD" />
              </label>
              <label>
                状态
                <select value={draft.status} onChange={(e) => setDraft({ ...draft, status: e.target.value as GameStatus })}>
                  {GAME_STATUSES.map((status) => (
                    <option key={status} value={status}>{status}</option>
                  ))}
                </select>
              </label>
              <label>
                内容分级（R18 防护）
                <select
                  aria-label="内容分级"
                  value={draft.nsfwMode}
                  onChange={(e) => setDraft({ ...draft, nsfwMode: e.target.value as EditableGameDraft["nsfwMode"] })}
                >
                  <option value="auto">自动识别（按标签 / 来源）</option>
                  <option value="nsfw">标记为 R18（启用遮罩/隐藏）</option>
                  <option value="sfw">设为全年龄（豁免 R18 防护）</option>
                </select>
              </label>
              <label>
                个人评分（0–10）
                <div className="rating-input-row">
                  <input
                    type="number"
                    min={0}
                    max={10}
                    step={0.1}
                    value={ratingText}
                    onChange={(e) => {
                      const raw = e.target.value;
                      setRatingText(raw);
                      const parsed = parseRatingInput(raw);
                      if (parsed !== null) {
                        setRatingError("");
                        setDraft({ ...draft, rating: parsed });
                      }
                    }}
                    placeholder="留空表示未评分"
                  />
                  {ratingText && (
                    <button
                      type="button"
                      className="soft-button rating-clear-btn"
                      onClick={() => {
                        setRatingText("");
                        setRatingError("");
                        setDraft({ ...draft, rating: 0 });
                      }}
                    >
                      清空
                    </button>
                  )}
                </div>
                {ratingError && <small className="form-field-error" role="alert">{ratingError}</small>}
              </label>
              <label className="full">
                个人评语
                <textarea
                  rows={2}
                  maxLength={500}
                  value={draft.ratingNote}
                  onChange={(e) => setDraft({ ...draft, ratingNote: e.target.value })}
                  placeholder="写下简评、推完感想或备忘（可选）"
                />
              </label>
              <label className="full">
                标签
                <input value={tagsText} onChange={(e) => setTagsText(e.target.value)} placeholder="纯爱, 悬疑, 汉化" />
              </label>
              {bookshelves.length > 0 && (
                <fieldset className="full bookshelf-assignment">
                  <legend>收纳到书架</legend>
                  <div className="bookshelf-assignment-list">
                    {bookshelves.map((shelf) => {
                      const checked = draft.bookshelfIds.includes(shelf.id);
                      return (
                        <label key={shelf.id}>
                          <input
                            type="checkbox"
                            checked={checked}
                            onChange={(e) => {
                              const next = new Set(draft.bookshelfIds);
                              if (e.target.checked) next.add(shelf.id);
                              else next.delete(shelf.id);
                              setDraft({ ...draft, bookshelfIds: Array.from(next) });
                            }}
                          />
                          <span>{shelf.name}</span>
                        </label>
                      );
                    })}
                  </div>
                  <small>同一部游戏可以同时放入多个书架；这里只改变书架归属，不会复制游戏或记录。</small>
                </fieldset>
              )}
              <label className="full">
                简介
                <textarea value={draft.description} onChange={(e) => setDraft({ ...draft, description: e.target.value })} />
              </label>
            </div>
          </fieldset>

          <fieldset className="form-group">
            <legend>启动与路径</legend>
            <div className="form-grid">
              <label className="full">
                启动文件
                <div className="rating-input-row launch-file-row">
                  {launchIconUrl ? (
                    <img className="launch-file-icon" src={launchIconUrl} alt="启动文件图标" draggable={false} />
                  ) : (
                    <span className="launch-file-icon fallback" aria-hidden="true">
                      {launchIconType === "LNK" ? "↗" : launchIconType === "BAT" || launchIconType === "CMD" ? ">_" : "◆"}
                    </span>
                  )}
                  <input value={draft.executablePath} onChange={(e) => setDraft({ ...draft, executablePath: e.target.value })} placeholder="想玩建档作品可先留空，安装后在此绑定" />
                  <button
                    type="button"
                    className="soft-button rating-clear-btn"
                    disabled={saving || pickingLaunchFile}
                    onClick={() => void handlePickLaunchFile()}
                  >
                    {pickingLaunchFile ? "选择中…" : "选择文件"}
                  </button>
                </div>
              </label>
              <label className="full">
                启动参数
                <input value={draft.launchArguments} onChange={(e) => setDraft({ ...draft, launchArguments: e.target.value })} placeholder="例如：--windowed --language=ja" />
                <small>快捷方式自带参数会保留，并与这里填写的参数一起传给目标程序。</small>
              </label>
              <label className="full">
                工作目录
                <input value={draft.workingDirectory} onChange={(e) => setDraft({ ...draft, workingDirectory: e.target.value })} />
              </label>
              <div className="full">
                <label>存档路径（每行一个目录或文件）
                  <textarea value={savePathsText} onChange={(e) => setSavePathsText(e.target.value)} placeholder="D:\Games\MyGame\save" />
                </label>
                <div className="save-toolbar-row">
                  <button type="button" className="soft-button" disabled={saving || locatingSave} onClick={() => void locateSave("folder")}>选存档文件夹</button>
                  <button type="button" className="soft-button" disabled={saving || locatingSave} onClick={() => void locateSave("file")}>选存档文件</button>
                  <button type="button" className="soft-button" disabled={saving || locatingSave} onClick={() => void locateSave("find")}>查找本作常见存档位置</button>
                </div>
                {Boolean(saveCandidates?.length) && (
                  <div className="sheet-hint save-candidate-box">
                    <span>检测到以下疑似存档位置（点击即可填入，随后记得保存资料）：</span>
                    <div className="save-candidate-list">
                      {saveCandidates?.map((candidate) => (
                        <button
                          type="button"
                          className="soft-button save-candidate-chip"
                          key={candidate.path}
                          onClick={() => addSavePath(candidate.portablePath || candidate.path)}
                          title={candidate.path}
                        >
                          <span className="save-candidate-path">添加：{candidate.path}</span>
                          <small className="save-candidate-meta">
                            {[
                              candidate.engine,
                              candidate.reason,
                              candidate.fileCount > 0 ? `${candidate.fileCount} 个文件` : ""
                            ]
                              .filter(Boolean)
                              .join(" · ")}
                          </small>
                        </button>
                      ))}
                    </div>
                  </div>
                )}
              </div>
              <label className="full form-checkbox-row">
                <input
                  type="checkbox"
                  checked={draft.runAsAdministrator}
                  onChange={(e) => setDraft({ ...draft, runAsAdministrator: e.target.checked })}
                />
                <span>以管理员身份启动</span>
                <small>默认关闭；启用后，Windows 会在每次启动时请求授权。</small>
              </label>
              {draft.isoPath && (
                <label className="full">
                  ISO 镜像和内部路径
                  <input value={draft.isoPath} readOnly />
                  <small>镜像内启动文件：{draft.isoInternalPath || "尚未指定"}</small>
                </label>
              )}
            </div>
          </fieldset>

          <fieldset className="form-group">
            <legend>画面与转区</legend>
            <div className="form-grid">
              <label className="full form-checkbox-row">
                <input
                  type="checkbox"
                  checked={draft.localeEmulator.enabled}
                  onChange={(e) =>
                    setDraft({
                      ...draft,
                      localeEmulator: { enabled: e.target.checked, executablePath: draft.localeEmulator.executablePath }
                    })
                  }
                />
                <span>使用 Locale Emulator 转区启动</span>
              </label>
              {draft.localeEmulator.enabled && (
                <label className="full">
                  LEProc 路径
                  <div className="rating-input-row">
                    <input value={draft.localeEmulator.executablePath} readOnly placeholder="请选择 LEProc.exe" />
                    <button type="button" className="soft-button" onClick={() => void handlePickLeProc()}>
                      选择 LEProc
                    </button>
                  </div>
                </label>
              )}
              <label className="full form-checkbox-row">
                <input
                  type="checkbox"
                  checked={draft.magpieEnabled}
                  onChange={(e) => setDraft({ ...draft, magpieEnabled: e.target.checked })}
                />
                <span>启用 Magpie 超分</span>
              </label>
              {draft.magpieEnabled && (
                <label className="full">
                  Magpie 画质方案
                  <select
                    value={draft.magpiePresetId || "balanced"}
                    onChange={(e) => setDraft({ ...draft, magpiePresetId: e.target.value as MagpiePresetId })}
                  >
                    {presets.length > 0
                      ? presets.map((p) => <option key={p.id} value={p.id}>{p.label}（{p.target}）</option>)
                      : (
                        <>
                          <option value="light">轻量</option>
                          <option value="balanced">均衡</option>
                          <option value="quality">精细</option>
                          <option value="fourK">极致</option>
                        </>
                      )}
                  </select>
                </label>
              )}
            </div>

            <div
              className="asset-row asset-drop-zone"
              aria-label="拖入图片替换封面"
              onDragOver={(e) => {
                e.preventDefault();
                e.stopPropagation();
              }}
              onDrop={(e) => {
                e.preventDefault();
                e.stopPropagation();
                const dropped = extractDroppedImagePath(e.dataTransfer);
                if (dropped) {
                  setDraft((cur) => (cur ? { ...cur, coverPath: dropped } : cur));
                  showToast("已暂存拖入的封面图片，点击保存生效");
                } else {
                  showToast("请拖入有效的图片文件（PNG / JPG / WebP / GIF）");
                }
              }}
            >
              <button type="button" onClick={() => void handlePickImage("coverPath")}>
                <ImagePlus size={18} />
                选择竖版封面
              </button>
              <button type="button" onClick={() => void handlePickImage("backgroundPath")}>
                <ImagePlus size={18} />
                选择横版主图
              </button>
            </div>
          </fieldset>
        </div>

        {confirmDiscardOpen && (
          <div className="inline-unsaved-confirm" role="alert">
            <span>当前资料有未保存的修改，是否放弃？</span>
            <div className="inline-unsaved-confirm-actions">
              <button type="button" className="soft-button" disabled={saving} onClick={() => setConfirmDiscardOpen(false)}>
                继续编辑
              </button>
              <button
                type="button"
                className="soft-button danger"
                disabled={saving}
                onClick={() => {
                  setConfirmDiscardOpen(false);
                  closeEditor();
                }}
              >
                放弃修改
              </button>
              <button type="button" className="play-button" disabled={saving} onClick={() => void handleSave()}>
                保存并关闭
              </button>
            </div>
          </div>
        )}

        <div className="modal-actions">
          <button type="button" className="soft-button" disabled={saving} onClick={requestClose}>取消</button>
          <button type="button" className="play-button" disabled={saving} onClick={() => void handleSave()}>
            {saving ? "保存中…" : "保存"}
          </button>
        </div>
      </section>
    </div>
  );
}
