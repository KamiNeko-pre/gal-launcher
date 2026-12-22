import { useState } from "react";
import { Clock3, ExternalLink, FileText, FolderOpen, ShieldCheck } from "lucide-react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import { classifyFault } from "../../components/faultDiagnostics";
import { completeness, formatDate, metadataChecks, metadataSourceLabel, metadataSourceUrl } from "../../domain/gameUtils";
import { formatPlayTime } from "../../domain/playTime";
import type { Game } from "../../domain/types";
import { useLibraryStore } from "../../stores/libraryStore";
import { useUiStore } from "../../stores/uiStore";
import { SaveBackupsSection } from "./SaveBackupsSection";

export function DetailSheetMetadataSection({
  game,
  onChangeLaunchFile,
  changingLaunchFile = false
}: {
  game: Game;
  onChangeLaunchFile?: () => void;
  changingLaunchFile?: boolean;
}) {
  const applyAuthoritativeGame = useLibraryStore((s) => s.applyAuthoritativeGame);
  const openEditor = useUiStore((s) => s.openEditor);
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);
  const showToast = useUiStore((s) => s.showToast);

  const [showOriginalDesc, setShowOriginalDesc] = useState(false);
  const [translating, setTranslating] = useState(false);

  const comp = completeness(game);
  const checks = metadataChecks(game);
  const missingChecks = checks.filter((item) => !item.ok);
  const sourceLink = metadataSourceUrl(game.metadataSource, game.metadataSourceId);

  const displayedDescription = showOriginalDesc
    ? game.descriptionOriginal || game.description || game.descriptionZh
    : game.descriptionZh || game.description || game.descriptionOriginal;

  async function handleRetranslate() {
    setTranslating(true);
    try {
      const updated = await getLauncherApi().metadata.retranslateDescription(game.id);
      applyAuthoritativeGame(updated);
      if (updated.translationStatus === "failed") {
        throw new Error("简介翻译服务暂不可用，原有中文简介已保留");
      }
      if (updated.translationStatus === "empty") {
        showToast("当前作品没有可翻译的原文简介");
      } else if (updated.translationStatus === "already_zh") {
        showToast("简介已是中文，无需重复翻译");
      } else if (updated.translationStatus === "partial") {
        showToast("部分简介翻译完成，未成功部分保留原文");
      } else {
        showToast("简介翻译已更新");
      }
    } catch (error) {
      const normalized = normalizeApiError(error, "重新翻译失败");
      const diagnosis = classifyFault({ error, message: normalized.message, scope: "metadata" });
      pushErrorNotice({
        severity: "modal",
        code: normalized.code,
        title: "重新翻译失败",
        guidance: `原有中文简介和评分已保留。${diagnosis.summary}`,
        steps: diagnosis.steps,
        details: normalized.message,
        actions: [
          { label: "重试翻译", variant: "primary", run: () => handleRetranslate() },
          {
            label: "检查翻译与资料源设置",
            variant: "secondary",
            run: () => useUiStore.getState().setIsThemeOpen(true, "data")
          },
          { label: "手动编辑简介", variant: "secondary", run: () => openEditor(game.id) }
        ]
      });
    } finally {
      setTranslating(false);
    }
  }

  function handleOpenSourceLink(url: string) {
    void getLauncherApi()
      .window.openExternalUrl(url)
      .catch((error) => {
        const msg = normalizeApiError(error, "打开资料来源页面失败").message;
        pushErrorNotice({
          severity: "modal",
          title: "打开资料来源页面失败",
          guidance: "请检查默认浏览器设置或链接格式后重试。",
          details: msg,
          actions: [{ label: "重试打开", variant: "primary", run: () => handleOpenSourceLink(url) }]
        });
      });
  }

  return (
    <>
      <div className="sheet-section">
        <div className="completeness-head">
          <ShieldCheck size={16} />
          <span>资料完整度</span>
          <strong>{comp}%</strong>
        </div>
        <div className="completeness-bar">
          <div className="completeness-fill" style={{ width: `${comp}%` }} />
        </div>
        {missingChecks.length > 0 && (
          <div className="completeness-missing">
            {missingChecks.map((item) => (
              <span key={item.label}>{item.label}</span>
            ))}
          </div>
        )}
        {sourceLink && (
          <div style={{ marginTop: 8 }}>
            <button
              type="button"
              className="text-button"
              style={{ display: "inline-flex", alignItems: "center", gap: 4 }}
              onClick={() => handleOpenSourceLink(sourceLink)}
            >
              <ExternalLink size={14} />
              资料来源：{metadataSourceLabel(game.metadataSource)} ({game.metadataSourceId})
            </button>
          </div>
        )}
      </div>

      <div className="sheet-section">
        <div className="section-heading">
          <FileText size={16} />
          <span>作品简介</span>
        </div>
        {displayedDescription ? (
          <>
            {(game.translationStatus === "failed" ||
              game.translationStatus === "partial" ||
              (!showOriginalDesc && !game.descriptionZh && !game.description && Boolean(game.descriptionOriginal))) && (
              <p className="sheet-hint">
                {game.translationStatus === "partial"
                  ? "翻译未完全完成，未成功部分保留原文"
                  : game.translationStatus === "failed"
                    ? "翻译暂不可用，当前显示原文"
                    : "暂无中文简介，当前显示原文，可点击「重新翻译」尝试翻译"}
              </p>
            )}
            <div style={{ display: "flex", gap: 10, marginTop: 6 }}>
              {(game.descriptionOriginal || game.descriptionZh) && (
                <button type="button" className="text-button" onClick={() => setShowOriginalDesc((v) => !v)}>
                  {showOriginalDesc ? "显示中文" : "显示原文"}
                </button>
              )}
              <button type="button" className="text-button" disabled={translating} onClick={() => void handleRetranslate()}>
                {translating ? "翻译中…" : "重新翻译"}
              </button>
            </div>
            <p className="sheet-description" style={{ marginTop: 10 }}>{displayedDescription}</p>
          </>
        ) : (
          <p className="sheet-hint">暂无简介</p>
        )}
      </div>

      <details className="session-collapsible" open>
        <summary>
          <Clock3 size={16} />
          游玩记录
          {game.sessions && game.sessions.length > 0 ? <span>{game.sessions.length} 次</span> : null}
        </summary>
        <div className="session-collapsible-body">
          {game.sessions && game.sessions.length > 0 ? (
            <div className="sessions-list">
              {game.sessions.slice().reverse().slice(0, 5).map((session, i) => (
                <div key={session.sessionId || i} className="session-item">
                  <span className="session-date">{formatDate(session.startedAt)}</span>
                  <span className="session-duration">{formatPlayTime(session.durationSeconds)}</span>
                </div>
              ))}
            </div>
          ) : (
            <p className="sheet-hint">还没有游玩记录</p>
          )}
        </div>
      </details>

      <SaveBackupsSection game={game} />

      {game.executablePath && (
        <div className="sheet-path">
          <FolderOpen size={15} />
          <span>{game.executablePath}</span>
          {onChangeLaunchFile && (
            <button type="button" className="text-button" disabled={changingLaunchFile} onClick={onChangeLaunchFile}>
              {changingLaunchFile ? "选择中…" : "更换"}
            </button>
          )}
        </div>
      )}
    </>
  );
}
