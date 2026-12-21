import { useCallback, useEffect, useRef, useState } from "react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import { ENHANCEMENT_TOOL_META } from "../../components/faultDiagnostics";
import type {
  EnhancementToolId,
  EnhancementToolProgress,
  EnhancementToolStatus,
  MagpiePresetOption,
  TranslatorToolSettings
} from "../../domain/types";
import { useTaskStore } from "../../stores/taskStore";
import { useUiStore } from "../../stores/uiStore";

const PROGRESS_PHASE_LABELS: Record<string, string> = {
  checking: "正在检查工具环境…",
  verifying: "正在校验 SHA-256…",
  deploying: "正在解压部署…",
  "using-local-archive": "正在校验并部署本地压缩包…",
  available: "已部署就绪",
  cancelled: "已取消安装"
};

/** Formats backend `enhancement:progress` events into clear Chinese status copy. */
export function formatEnhancementProgress(progress: EnhancementToolProgress | null): string {
  if (!progress) return "";
  let label: string;
  if (progress.phase === "downloading") {
    label = progress.sourceLabel
      ? `正在下载（${progress.sourceLabel}）…`
      : "正在下载安装包…";
  } else if (progress.phase === "failed") {
    label = progress.error ? `安装失败：${progress.error}` : "安装失败";
  } else {
    label = PROGRESS_PHASE_LABELS[progress.phase] || progress.phase;
  }
  const showPercent =
    progress.percent != null &&
    Number.isFinite(progress.percent) &&
    progress.phase !== "available" &&
    progress.phase !== "cancelled" &&
    progress.phase !== "failed";
  return showPercent ? `${label} (${Math.round(progress.percent as number)}%)` : label;
}

function parentDirOf(filePath: string): string {
  return filePath.replace(/[\\/][^\\/]+$/, "") || filePath;
}

export function EnhancementToolsSection() {
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);
  const showToast = useUiStore((s) => s.showToast);
  const enhancementProgress = useTaskStore((s) => s.enhancementTool.progress);

  const [tools, setTools] = useState<EnhancementToolStatus[]>([]);
  const [presets, setPresets] = useState<MagpiePresetOption[]>([]);
  const [translatorTools, setTranslatorTools] = useState<TranslatorToolSettings>({});
  const [busyTool, setBusyTool] = useState<EnhancementToolId | null>(null);
  const [pendingConfirm, setPendingConfirm] = useState<{
    toolId: EnhancementToolId;
    mode: "install" | "redeploy";
  } | null>(null);
  const [savingTranslator, setSavingTranslator] = useState(false);
  const [loadError, setLoadError] = useState("");
  const [translatorLoadError, setTranslatorLoadError] = useState("");
  const savedTranslatorRef = useRef<TranslatorToolSettings>({});

  const loadTools = useCallback(async () => {
    setLoadError("");
    setTranslatorLoadError("");
    const api = getLauncherApi();
    try {
      const [toolList, presetList] = await Promise.all([
        api.integration.getEnhancementTools(),
        api.integration.getMagpiePresets()
      ]);
      setTools(Array.isArray(toolList) ? toolList : []);
      setPresets(Array.isArray(presetList) ? presetList : []);
    } catch (err) {
      setLoadError(normalizeApiError(err, "读取增强工具状态失败").message);
    }

    try {
      const trTools = await api.integration.getTranslatorToolSettings();
      const next = trTools || {};
      savedTranslatorRef.current = next;
      setTranslatorTools(next);
    } catch (err) {
      setTranslatorLoadError(normalizeApiError(err, "读取实时翻译联动设置失败").message);
    }
  }, []);

  useEffect(() => {
    void loadTools();
  }, [loadTools]);

  async function persistTranslatorTools(next: TranslatorToolSettings) {
    setTranslatorTools(next);
    setSavingTranslator(true);
    try {
      const saved = await getLauncherApi().integration.saveTranslatorToolSettings(next);
      savedTranslatorRef.current = saved;
      setTranslatorTools(saved);
      showToast("实时翻译工具联动设置已保存");
    } catch (err) {
      pushErrorNotice({
        title: "保存翻译工具设置失败",
        guidance: "请确认路径有效后重试。",
        details: normalizeApiError(err).message,
        actionLabel: "重试保存",
        onRecover: () => persistTranslatorTools(next)
      });
    } finally {
      setSavingTranslator(false);
    }
  }

  function handleTranslatorBlur() {
    const prev = savedTranslatorRef.current;
    if (
      (translatorTools.lunaPath || "") === (prev.lunaPath || "") &&
      (translatorTools.textractorPath || "") === (prev.textractorPath || "")
    ) {
      return;
    }
    void persistTranslatorTools(translatorTools);
  }

  async function handlePickTranslatorExe(field: "lunaPath" | "textractorPath") {
    try {
      const picked = await getLauncherApi().import.pickLaunchFile(translatorTools[field] || undefined);
      if (picked?.executablePath) {
        await persistTranslatorTools({ ...translatorTools, [field]: picked.executablePath });
      }
    } catch (err) {
      pushErrorNotice({
        title: "选择程序失败",
        guidance: "请确认选择了有效的可执行文件。",
        details: normalizeApiError(err).message,
        actionLabel: "重新选择",
        onRecover: () => handlePickTranslatorExe(field)
      });
    }
  }

  const syncLunaPathIfNeeded = useCallback(
    async (toolId: EnhancementToolId, updated: EnhancementToolStatus) => {
      if (toolId !== "lunaTranslator") return;
      try {
        const refreshed = await getLauncherApi().integration.getTranslatorToolSettings();
        if (refreshed?.lunaPath) {
          savedTranslatorRef.current = refreshed;
          setTranslatorTools(refreshed);
          return;
        }
        const merged = {
          ...(refreshed || savedTranslatorRef.current),
          lunaPath: updated.executablePath || savedTranslatorRef.current.lunaPath
        };
        savedTranslatorRef.current = merged;
        setTranslatorTools(merged);
      } catch (err) {
        setTranslatorLoadError(normalizeApiError(err, "刷新 LunaTranslator 联动路径失败").message);
      }
    },
    []
  );

  async function handleConfirmedInstall(toolId: EnhancementToolId, fromArchive = false) {
    const meta = ENHANCEMENT_TOOL_META[toolId];
    setBusyTool(toolId);
    try {
      const api = getLauncherApi();
      const archivePath = fromArchive ? await api.integration.pickEnhancementToolArchive(toolId) : undefined;
      if (fromArchive && !archivePath) return;
      setPendingConfirm(null);
      useTaskStore.getState().clearEnhancementProgress();
      const updated = await api.integration.installEnhancementTool(toolId, archivePath || undefined);
      setTools((cur) => cur.map((t) => (t.id === toolId ? updated : t)));
      await syncLunaPathIfNeeded(toolId, updated);
      showToast(`${updated.name} 已部署就绪`);
    } catch (err) {
      const normalized = normalizeApiError(err);
      const currentTool = tools.find((t) => t.id === toolId) as
        | (EnhancementToolStatus & { configuredPath?: string })
        | undefined;
      pushErrorNotice({
        code: normalized.code,
        kind: normalized.kind,
        targetPath: normalized.path || currentTool?.executablePath || currentTool?.configuredPath || undefined,
        diagnosticContext: `enhancement.install.${toolId}`,
        title: `${fromArchive ? "导入本地包部署" : "安装"} ${meta.name} 失败`,
        guidance:
          toolId === "lunaTranslator"
            ? "可重试操作、导入本地压缩包或选择本机已有程序；如遇 Windows Defender / 杀软拦截，请将工具目录加入白名单。"
            : "可重试操作、选择本机已有程序或导入官方本地压缩包。",
        details: normalized.message,
        actions: [
          {
            label: fromArchive ? "重新选择本地包" : "重试下载安装",
            variant: "primary",
            run: () => handleConfirmedInstall(toolId, fromArchive)
          },
          {
            label: `选择已有 ${meta.executable}`,
            variant: "secondary",
            run: () => handleSelectExisting(toolId)
          },
          ...(fromArchive
            ? []
            : [
                {
                  label: "导入本地安装包",
                  variant: "secondary" as const,
                  run: () => handleConfirmedInstall(toolId, true)
                }
              ])
        ]
      });
    } finally {
      setBusyTool(null);
    }
  }

  async function handleSelectExisting(toolId: EnhancementToolId) {
    const meta = ENHANCEMENT_TOOL_META[toolId];
    setBusyTool(toolId);
    try {
      const api = getLauncherApi();
      const picked = await api.import.pickLaunchFile();
      if (!picked?.executablePath) return;
      const updated = await api.integration.selectExistingEnhancementTool(toolId, picked.executablePath);
      setPendingConfirm(null);
      setTools((cur) => cur.map((t) => (t.id === toolId ? updated : t)));
      await syncLunaPathIfNeeded(toolId, updated);
      showToast(`已绑定 ${updated.name}`);
    } catch (err) {
      const normalized = normalizeApiError(err);
      pushErrorNotice({
        code: normalized.code,
        kind: normalized.kind,
        targetPath: normalized.path,
        diagnosticContext: `enhancement.bind.${toolId}`,
        title: `绑定已有 ${meta.name} 失败`,
        guidance: `请确认选择了有效的 ${meta.executable}；也可以改为导入本地包或在线下载。`,
        details: normalized.message,
        actions: [
          {
            label: `重新选择 ${meta.executable}`,
            variant: "primary",
            run: () => handleSelectExisting(toolId)
          },
          {
            label: "导入本地安装包",
            variant: "secondary",
            run: () => handleConfirmedInstall(toolId, true)
          },
          {
            label: "去确认在线下载",
            variant: "secondary",
            run: () => setPendingConfirm({ toolId, mode: "install" })
          }
        ]
      });
    } finally {
      setBusyTool(null);
    }
  }

  async function handleOpenToolFolder(tool: EnhancementToolStatus) {
    if (!tool.executablePath) return;
    try {
      await getLauncherApi().window.openPath(parentDirOf(tool.executablePath));
    } catch (err) {
      pushErrorNotice({
        title: `打开 ${tool.name} 目录失败`,
        guidance: "请确认该目录仍存在于磁盘。",
        details: normalizeApiError(err).message
      });
    }
  }

  return (
    <section className="cache-settings" aria-labelledby="tools-settings-title">
      <div className="cache-settings-head">
        <strong id="tools-settings-title">增强工具（Locale Emulator / Magpie / LunaTranslator）</strong>
        <small>支持优先绑定已有程序、导入本地压缩包或确认后免代理多源下载；转区与超分按每款游戏独立启用。</small>
      </div>
      {loadError && (
        <p className="provider-blocked" role="alert">
          读取增强工具状态失败：{loadError}{" "}
          <button type="button" className="text-button" onClick={() => void loadTools()}>
            重试读取
          </button>
        </p>
      )}
      {tools.map((tool) => {
        const meta = ENHANCEMENT_TOOL_META[tool.id];
        const confirming = pendingConfirm?.toolId === tool.id ? pendingConfirm : null;
        const toolDiagnostic = tool as EnhancementToolStatus & {
          error?: string;
          errorCode?: string;
          configuredPath?: string;
        };
        return (
          <div key={tool.id}>
            <div className="display-setting-row">
              <span>
                {tool.name} ({tool.version})
                {tool.status === "available" ? (
                  <small>{tool.executablePath}</small>
                ) : toolDiagnostic.error ? (
                  <small style={{ color: "var(--modal-warn-text)" }}>
                    {toolDiagnostic.error}
                    {toolDiagnostic.configuredPath ? `（原路径：${toolDiagnostic.configuredPath}）` : ""}
                  </small>
                ) : (
                  <small>尚未配置</small>
                )}
                {tool.id === "lunaTranslator" && (
                  <small className="tool-safety-hint">
                    免代理多源自动下载；如被 Windows Defender / 杀软拦截，请将工具目录加入白名单。
                  </small>
                )}
              </span>
              <div style={{ display: "flex", gap: 6, flexShrink: 0, flexWrap: "wrap", justifyContent: "flex-end" }}>
                <button type="button" className="soft-button" disabled={busyTool !== null} onClick={() => void handleSelectExisting(tool.id)}>
                  选择已有
                </button>
                <button
                  type="button"
                  className="soft-button"
                  disabled={busyTool !== null}
                  onClick={() =>
                    setPendingConfirm({
                      toolId: tool.id,
                      mode: tool.status === "available" ? "redeploy" : "install"
                    })
                  }
                >
                  {busyTool === tool.id ? "处理中…" : tool.status === "available" ? "重新部署" : "一键安装"}
                </button>
                <button type="button" className="soft-button" disabled={busyTool !== null} onClick={() => void handleConfirmedInstall(tool.id, true)}>
                  本地包
                </button>
                {tool.status === "available" && tool.executablePath && (
                  <button type="button" className="soft-button" disabled={busyTool !== null} onClick={() => void handleOpenToolFolder(tool)}>
                    打开目录
                  </button>
                )}
              </div>
            </div>
            {confirming && (
              <div className="settings-tool-confirm" role="region" aria-label={`确认部署 ${meta.name}`}>
                <span>
                  {confirming.mode === "redeploy"
                    ? `确认重新下载并覆盖部署 ${meta.name}（${meta.sizeHint}）？`
                    : `确认在线下载 ${meta.name}（${meta.sizeHint}）？`}
                  {" "}
                  {meta.downloadNote}
                </span>
                <div className="settings-tool-confirm-actions">
                  <button
                    type="button"
                    className="play-button"
                    disabled={busyTool !== null}
                    onClick={() => void handleConfirmedInstall(tool.id, false)}
                  >
                    {confirming.mode === "redeploy" ? "确认重新下载部署" : "确认在线下载安装"}
                  </button>
                  <button
                    type="button"
                    className="soft-button"
                    disabled={busyTool !== null}
                    onClick={() => setPendingConfirm(null)}
                  >
                    取消
                  </button>
                </div>
              </div>
            )}
          </div>
        );
      })}
      {enhancementProgress && (
        <small className="sheet-hint" role="status">
          当前进度：{formatEnhancementProgress(enhancementProgress)}
        </small>
      )}
      {presets.length > 0 && (
        <small className="sheet-hint">
          可用超分预设：{presets.map((p) => p.label).join(" / ")}
        </small>
      )}

      <div className="translator-tools-block">
        <div className="cache-settings-head" style={{ marginTop: 14 }}>
          <strong>实时翻译联动（LunaTranslator / TextractorCLI）</strong>
          <small>为每款作品隔离 --userconfig 配置，支持在详情页一键同启或导出角色词典。</small>
        </div>

        {translatorLoadError && (
          <p className="provider-blocked" role="alert">
            {translatorLoadError}{" "}
            <button type="button" className="text-button" onClick={() => void loadTools()}>
              重试读取
            </button>
          </p>
        )}

        <div className="archive-path-row">
          <input
            value={translatorTools.lunaPath || ""}
            onChange={(e) => setTranslatorTools((cur) => ({ ...cur, lunaPath: e.target.value }))}
            onBlur={handleTranslatorBlur}
            placeholder="LunaTranslator.exe 路径"
            aria-label="LunaTranslator 路径"
            disabled={savingTranslator}
          />
          <button type="button" className="soft-button" disabled={savingTranslator} onClick={() => void handlePickTranslatorExe("lunaPath")}>
            选择 Luna
          </button>
        </div>
        <label className="display-setting-row">
          <input
            type="checkbox"
            checked={Boolean(translatorTools.autoLaunchLuna)}
            disabled={savingTranslator}
            onChange={(e) => void persistTranslatorTools({ ...translatorTools, autoLaunchLuna: e.target.checked })}
          />
          <span>启动游戏时自动联动开启 LunaTranslator</span>
        </label>

        <div className="archive-path-row">
          <input
            value={translatorTools.textractorPath || ""}
            onChange={(e) => setTranslatorTools((cur) => ({ ...cur, textractorPath: e.target.value }))}
            onBlur={handleTranslatorBlur}
            placeholder="TextractorCLI.exe 路径（可选）"
            aria-label="TextractorCLI 路径"
            disabled={savingTranslator}
          />
          <button type="button" className="soft-button" disabled={savingTranslator} onClick={() => void handlePickTranslatorExe("textractorPath")}>
            选择 TextractorCLI
          </button>
        </div>
        <label className="display-setting-row">
          <input
            type="checkbox"
            checked={Boolean(translatorTools.autoAttachTextractor)}
            disabled={savingTranslator}
            onChange={(e) => void persistTranslatorTools({ ...translatorTools, autoAttachTextractor: e.target.checked })}
          />
          <span>启动游戏后自动通过 TextractorCLI 附加进程</span>
        </label>
      </div>
    </section>
  );
}
