import { useEffect, useRef, useState } from "react";
import { getLauncherApi, normalizeApiError } from "../../api/client";
import {
  CAPABILITY_LABELS,
  DEFAULT_PROVIDERS,
  METADATA_CAPABILITIES,
  canProviderServe,
  defaultProviderSettings,
  isProviderEnabled,
  normalizeProviderSettings,
  providerSearchPlan
} from "../../domain/providerSettings";
import type { GatewayHealthStatus, MetadataCapability, ProviderSettings } from "../../domain/types";
import { useUiStore } from "../../stores/uiStore";

export function ProviderSettingsSection({ onDirtyChange }: { onDirtyChange?: (dirty: boolean) => void } = {}) {
  const pushErrorNotice = useUiStore((s) => s.pushErrorNotice);
  const showToast = useUiStore((s) => s.showToast);
  const [settings, setSettings] = useState<ProviderSettings>(defaultProviderSettings);
  const [gatewayUrlDraft, setGatewayUrlDraft] = useState("");
  const [gatewayTokenDraft, setGatewayTokenDraft] = useState("");
  const [gatewayTesting, setGatewayTesting] = useState(false);
  const [gatewayStatus, setGatewayStatus] = useState<GatewayHealthStatus | null>(null);
  const [sgdbKeyDraft, setSgdbKeyDraft] = useState("");
  const [igdbIdDraft, setIgdbIdDraft] = useState("");
  const [igdbSecretDraft, setIgdbSecretDraft] = useState("");
  const [llmEnabled, setLlmEnabled] = useState(false);
  const [llmEndpoint, setLlmEndpoint] = useState("");
  const [llmModel, setLlmModel] = useState("");
  const [llmApiKey, setLlmApiKey] = useState("");
  const [llmHasKey, setLlmHasKey] = useState(false);
  const [llmSaving, setLlmSaving] = useState(false);
  const [llmLoadError, setLlmLoadError] = useState("");
  const [ready, setReady] = useState(false);
  const [unreadableCredentials, setUnreadableCredentials] = useState(false);
  const [confirmKeyReset, setConfirmKeyReset] = useState(false);
  const [resettingKeys, setResettingKeys] = useState(false);
  const [loadAttempt, retryLoad] = useState(0);
  const [error, setError] = useState("");
  const saveSeqRef = useRef(0);
  const savedLlmRef = useRef({ enabled: false, endpoint: "", model: "" });

  const loadLlmSettings = async (cancelledRef?: { current: boolean }) => {
    setLlmLoadError("");
    try {
      const llm = await getLauncherApi().metadata.getLLMTranslatorSettings();
      if (cancelledRef?.current) return;
      const nextEnabled = Boolean(llm.enabled);
      const nextEndpoint = llm.endpoint || "";
      const nextModel = llm.model || "";
      savedLlmRef.current = { enabled: nextEnabled, endpoint: nextEndpoint, model: nextModel };
      setLlmEnabled(nextEnabled);
      setLlmEndpoint(nextEndpoint);
      setLlmModel(nextModel);
      setLlmHasKey(Boolean(llm.hasApiKey));
    } catch (err) {
      if (cancelledRef?.current) return;
      setLlmLoadError(normalizeApiError(err, "读取 AI 翻译配置失败").message);
    }
  };

  useEffect(() => {
    const cancelledRef = { current: false };
    setReady(false);
    setError("");
    setUnreadableCredentials(false);
    setConfirmKeyReset(false);
    void getLauncherApi()
      .window.getProviderSettings()
      .then((res) => {
        if (!cancelledRef.current && saveSeqRef.current === 0) {
          if (!res.ok || !res.settings) throw new Error("读取资料源设置失败");
          const norm = normalizeProviderSettings(res.settings);
          setSettings(norm);
          setGatewayUrlDraft(norm.coverGatewayUrl || "");
          setGatewayTokenDraft(norm.coverGatewayToken || "");
          setSgdbKeyDraft(norm.steamGridDBApiKey || "");
          setIgdbIdDraft(norm.igdbClientId || "");
          setIgdbSecretDraft(norm.igdbClientSecret || "");
          setReady(true);
        }
      })
      .catch((err) => {
        if (!cancelledRef.current) {
          const failure = normalizeApiError(err, "读取资料源设置失败");
          setError(failure.message);
          setUnreadableCredentials(failure.kind === "provider-unlock");
        }
      });
    return () => { cancelledRef.current = true; };
  }, [loadAttempt]);

  useEffect(() => {
    const cancelledRef = { current: false };
    void loadLlmSettings(cancelledRef);
    return () => {
      cancelledRef.current = true;
    };
  }, []);

  const hasUnsavedDrafts =
    ready &&
    !llmSaving &&
    (gatewayUrlDraft.trim().replace(/\/+$/, "") !== (settings.coverGatewayUrl || "") ||
      gatewayTokenDraft.trim() !== (settings.coverGatewayToken || "") ||
      sgdbKeyDraft.trim() !== (settings.steamGridDBApiKey || "") ||
      igdbIdDraft.trim() !== (settings.igdbClientId || "") ||
      igdbSecretDraft.trim() !== (settings.igdbClientSecret || "") ||
      llmEnabled !== savedLlmRef.current.enabled ||
      llmEndpoint.trim() !== savedLlmRef.current.endpoint ||
      llmModel.trim() !== savedLlmRef.current.model ||
      llmApiKey.trim().length > 0);

  useEffect(() => {
    onDirtyChange?.(hasUnsavedDrafts);
  }, [hasUnsavedDrafts, onDirtyChange]);

  async function save(patch: Partial<ProviderSettings>): Promise<boolean> {
    if (!ready) return false;
    const prev = settings;
    const next = { ...settings, ...patch };
    const seq = ++saveSeqRef.current;
    setSettings(next);
    setError("");
    try {
      const res = await getLauncherApi().window.setProviderSettings(patch);
      if (seq !== saveSeqRef.current) return false;
      const saved = normalizeProviderSettings(res.settings);
      setSettings(saved);
      if (patch.coverGatewayToken !== undefined || patch.coverGatewayUrl !== undefined) {
        setGatewayTokenDraft((draft) => draft === gatewayTokenDraft ? saved.coverGatewayToken || "" : draft);
      }
      if (patch.steamGridDBApiKey !== undefined) {
        setSgdbKeyDraft((draft) => draft === sgdbKeyDraft ? saved.steamGridDBApiKey || "" : draft);
      }
      if (patch.igdbClientSecret !== undefined) {
        setIgdbSecretDraft((draft) => draft === igdbSecretDraft ? saved.igdbClientSecret || "" : draft);
      }
      return true;
    } catch (err) {
      if (seq !== saveSeqRef.current) return false;
      setSettings(prev);
      const msg = normalizeApiError(err, "保存资料源设置失败").message;
      setError(msg);
      pushErrorNotice({
        title: "资料源偏好未能保存",
        guidance: "已恢复原有设置，请重试。",
        details: msg,
        actionLabel: "重试保存",
        onRecover: async () => {
          await save(patch);
        }
      });
      return false;
    }
  }

  async function resetUnreadableKeys() {
    if (!confirmKeyReset) { setConfirmKeyReset(true); return; }
    const reset = getLauncherApi().window.resetUnreadableProviderCredentials;
    if (!reset || resettingKeys) return;
    setResettingKeys(true);
    try {
      await reset(true);
      showToast("已清除当前账户无法读取的资料源密钥，可重新填写。");
      retryLoad((n) => n + 1);
    } catch (err) {
      setError(normalizeApiError(err, "未能清除资料源密钥").message);
    } finally {
      setResettingKeys(false);
      setConfirmKeyReset(false);
    }
  }

  function toggleProvider(providerId: string) {
    const disabled = isProviderEnabled(settings, providerId)
      ? [...settings.disabled, providerId]
      : settings.disabled.filter((id) => id !== providerId);
    void save({ disabled });
  }

  function toggleCapability(providerId: string, capability: MetadataCapability) {
    const currentOff = settings.capabilityOff[providerId] || [];
    const nextOff = currentOff.includes(capability)
      ? currentOff.filter((item) => item !== capability)
      : [...currentOff, capability];
    void save({
      capabilityOff: { ...settings.capabilityOff, [providerId]: nextOff }
    });
  }

  function setPriority(providerId: string, rank: number) {
    void save({
      priority: { ...settings.priority, [providerId]: rank }
    });
  }

  function saveGatewayConfig() {
    const nextUrl = gatewayUrlDraft.trim().replace(/\/+$/, "");
    const nextToken = gatewayTokenDraft.trim();
    const patch: Partial<ProviderSettings> = {};
    if (nextUrl !== (settings.coverGatewayUrl || "")) patch.coverGatewayUrl = nextUrl;
    if (nextToken !== (settings.coverGatewayToken || "")) patch.coverGatewayToken = nextToken;
    if (!Object.keys(patch).length) return;
    void save(patch).then((ok) => {
      if (ok && nextUrl && patch.coverGatewayUrl !== undefined && patch.coverGatewayToken === undefined && settings.coverGatewayToken) {
        showToast("已保存新地址，未沿用旧网关令牌；如需认证，请重新填写。");
      } else if (ok) showToast(nextUrl ? "自建搜图聚合网关已保存" : "已清空搜图网关，将使用本地多源搜图");
    });
  }

  async function testGatewayConnection() {
    const target = gatewayUrlDraft.trim().replace(/\/+$/, "");
    if (!target) {
      showToast("请先输入网关域名（例如 https://cover.yourdomain.com）");
      return;
    }
    setGatewayTesting(true);
    try {
      const res = await getLauncherApi().cover.testCoverGateway(target, gatewayTokenDraft.trim());
      setGatewayStatus(res);
      showToast(res.ok ? `网关连接正常（${res.latencyMs}ms）` : res.message || "网关连接失败");
    } catch (err) {
      const msg = normalizeApiError(err, "网关测试失败").message;
      setGatewayStatus({ ok: false, url: target, latencyMs: 0, message: msg });
      showToast(msg);
    } finally {
      setGatewayTesting(false);
    }
  }

  function saveApiKeys() {
    const sgdb = sgdbKeyDraft.trim();
    const igdbId = igdbIdDraft.trim();
    const igdbSecret = igdbSecretDraft.trim();
    const patch: Partial<ProviderSettings> = {};
    if (sgdb !== (settings.steamGridDBApiKey || "")) patch.steamGridDBApiKey = sgdb;
    if (igdbId !== (settings.igdbClientId || "")) patch.igdbClientId = igdbId;
    if (igdbSecret !== (settings.igdbClientSecret || "")) patch.igdbClientSecret = igdbSecret;
    if (!Object.keys(patch).length) return;
    void save(patch).then((ok) => {
      if (ok) showToast("图片源 API Key 已保存");
    });
  }

  async function saveLLMSettings(clearApiKey = false) {
    setLlmSaving(true);
    onDirtyChange?.(false);
    try {
      const saved = await getLauncherApi().metadata.saveLLMTranslatorSettings({
        enabled: llmEnabled,
        endpoint: llmEndpoint.trim(),
        model: llmModel.trim(),
        apiKey: llmApiKey.trim() || undefined,
        clearApiKey
      });
      savedLlmRef.current = { enabled: saved.enabled, endpoint: saved.endpoint, model: saved.model };
      setLlmEnabled(saved.enabled);
      setLlmEndpoint(saved.endpoint);
      setLlmModel(saved.model);
      setLlmHasKey(saved.hasApiKey);
      setLlmApiKey("");
      showToast("自定义 AI 简介翻译配置已保存并热生效");
    } catch (err) {
      pushErrorNotice({
        title: "保存 AI 翻译配置失败",
        guidance: "请检查 Endpoint URL 与模型名称格式。",
        details: normalizeApiError(err).message,
        actionLabel: "重试保存",
        onRecover: () => saveLLMSettings(clearApiKey)
      });
    } finally {
      setLlmSaving(false);
    }
  }

  const basicPlan = providerSearchPlan(settings, DEFAULT_PROVIDERS, "basic");

  return (
    <div className="provider-settings">
      <div className="cache-settings-head">
        <strong>资料源</strong>
        <small>分别控制资料、评分和图片；优先级数字越小越先尝试。</small>
      </div>
      <div className="provider-rows">
        {DEFAULT_PROVIDERS.map((provider, index) => {
          const enabled = isProviderEnabled(settings, provider.id);
          return (
            <div key={provider.id} className="provider-row">
              <label className="provider-row-main">
                <input
                  type="checkbox"
                  checked={enabled}
                  disabled={!ready}
                  onChange={() => toggleProvider(provider.id)}
                />
                <span>{provider.label}</span>
              </label>
              <div className="provider-capabilities">
                {METADATA_CAPABILITIES.map((capability) => {
                  const capable = provider.capabilities.includes(capability);
                  const on = capable && canProviderServe(settings, provider.id, capability);
                  return (
                    <button
                      key={capability}
                      type="button"
                      className={`provider-capability ${on ? "on" : "off"} ${capable ? "" : "unavailable"}`}
                      disabled={!ready || !enabled || !capable}
                      onClick={() => toggleCapability(provider.id, capability)}
                    >
                      {CAPABILITY_LABELS[capability]}
                    </button>
                  );
                })}
              </div>
              <label className="provider-priority">
                优先级
                <select
                  disabled={!ready || !enabled}
                  value={settings.priority[provider.id] ?? index}
                  onChange={(e) => setPriority(provider.id, Number(e.target.value))}
                >
                  {DEFAULT_PROVIDERS.map((item, rank) => (
                    <option key={item.id} value={rank}>
                      {rank + 1}
                    </option>
                  ))}
                </select>
              </label>
            </div>
          );
        })}
      </div>
      <div className="cache-settings-location" style={{ marginTop: 12, flexDirection: "column", alignItems: "stretch", gap: 8 }}>
        <div>
          <strong>自建横版搜图聚合网关（推荐，免本地填 Key，失联自动降级本地搜图）</strong>
          <small style={{ display: "block", marginTop: 2 }}>
            部署 <code>v2/deploy/cover-gateway</code> 到你的服务器后填入域名，客户端将优先秒级拉取服务端缓存的 SteamGridDB / IGDB / 官网主视觉。
          </small>
        </div>
        <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
          <input
            type="url"
            aria-label="搜图聚合网关地址"
            value={gatewayUrlDraft}
            disabled={!ready}
            placeholder="https://cover.yourdomain.com"
            style={{ flex: 2, minWidth: 220 }}
            onChange={(e) => setGatewayUrlDraft(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                e.preventDefault();
                saveGatewayConfig();
              }
            }}
          />
          <input
            type="password"
            aria-label="网关访问令牌"
            value={gatewayTokenDraft}
            disabled={!ready}
            placeholder="访问令牌（若服务端未设可留空）"
            style={{ flex: 1, minWidth: 160 }}
            onChange={(e) => setGatewayTokenDraft(e.target.value)}
          />
          <button type="button" className="soft-button" disabled={!ready} onClick={saveGatewayConfig}>
            保存网关
          </button>
          <button type="button" className="soft-button" disabled={!ready || gatewayTesting} onClick={() => void testGatewayConnection()}>
            {gatewayTesting ? "测试中..." : "测试连接"}
          </button>
        </div>
        {gatewayStatus && (
          <div style={{ fontSize: 12, opacity: 0.9 }}>
            <span>
              {gatewayStatus.ok ? "✓" : "✕"} {gatewayStatus.message || (gatewayStatus.ok ? "连接正常" : "连接失败")}
              {gatewayStatus.ok ? ` · ${gatewayStatus.latencyMs}ms · 缓存 ${gatewayStatus.cachedEntries ?? 0} 条 / ${gatewayStatus.cachedAssets ?? 0} 图` : ""}
            </span>
            {gatewayStatus.ok && gatewayStatus.capabilities && (
              <span style={{ marginLeft: 8 }}>
                已启用：
                {Object.entries(gatewayStatus.capabilities)
                  .filter(([, enabled]) => enabled)
                  .map(([k]) => k)
                  .join(" / ")}
              </span>
            )}
          </div>
        )}
      </div>
      <details className="llm-translator-collapsible" style={{ marginTop: 10 }}>
        <summary>本地直连 API Key（未部署自建网关时可选填 SteamGridDB / IGDB）</summary>
        <div className="llm-translator-body" style={{ display: "grid", gap: 8 }}>
          <input
            type="password"
            aria-label="SteamGridDB API Key"
            value={sgdbKeyDraft}
            disabled={!ready}
            placeholder="SteamGridDB API Key（用于 1920×620 Hero 与 920×430 宽卡）"
            onChange={(e) => setSgdbKeyDraft(e.target.value)}
          />
          <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
            <input
              type="text"
              aria-label="IGDB Client ID"
              value={igdbIdDraft}
              disabled={!ready}
              placeholder="IGDB Twitch Client ID（可选）"
              style={{ flex: 1, minWidth: 180 }}
              onChange={(e) => setIgdbIdDraft(e.target.value)}
            />
            <input
              type="password"
              aria-label="IGDB Client Secret"
              value={igdbSecretDraft}
              disabled={!ready}
              placeholder="IGDB Twitch Client Secret（可选）"
              style={{ flex: 1, minWidth: 180 }}
              onChange={(e) => setIgdbSecretDraft(e.target.value)}
            />
          </div>
          <div>
            <button type="button" className="soft-button" disabled={!ready} onClick={saveApiKeys}>
              保存 Key
            </button>
          </div>
        </div>
      </details>
      <details className="llm-translator-collapsible">
        <summary>自定义 AI 简介翻译（OpenAI-compatible / DeepSeek / Ollama）</summary>
        <div className="llm-translator-body">
          {llmLoadError && (
            <p className="provider-blocked" role="alert">
              {llmLoadError}{" "}
              <button type="button" className="text-button" onClick={() => void loadLlmSettings()}>
                重试读取
              </button>
            </p>
          )}
          <label className="display-setting-row">
            <input type="checkbox" checked={llmEnabled} onChange={(e) => setLlmEnabled(e.target.checked)} />
            <span>优先使用自定义 AI 模型翻译作品简介（失败时自动回退默认翻译器）</span>
          </label>
          <input
            value={llmEndpoint}
            onChange={(e) => setLlmEndpoint(e.target.value)}
            placeholder="Endpoint（如 https://api.deepseek.com/v1 或 http://127.0.0.1:11434/v1）"
            aria-label="LLM Endpoint"
          />
          <input
            value={llmModel}
            onChange={(e) => setLlmModel(e.target.value)}
            placeholder="Model（如 deepseek-chat / qwen2.5:7b）"
            aria-label="LLM Model"
          />
          <input
            type="password"
            value={llmApiKey}
            onChange={(e) => setLlmApiKey(e.target.value)}
            placeholder={llmHasKey ? "API Key 已加密保存（留空保持不变）" : "API Key（本地 Ollama 可留空）"}
            aria-label="LLM API Key"
          />
          <div className="cloud-sync-actions">
            <button type="button" className="play-button" disabled={llmSaving} onClick={() => void saveLLMSettings(false)}>
              {llmSaving ? "保存中…" : "保存 AI 翻译设置"}
            </button>
            {llmHasKey && (
              <button type="button" className="soft-button" disabled={llmSaving} onClick={() => void saveLLMSettings(true)}>
                清除 Key
              </button>
            )}
          </div>
        </div>
      </details>

      <p className="sheet-hint" style={{ marginTop: 8 }}>
        开放资料接口支持：VNDB、月幕Galgame、Bangumi、Steam、DLsite、SteamGridDB。
      </p>
      {basicPlan.blocked && (
        <p className="provider-blocked" role="status">
          所有基础资料源都已关闭，搜索资料会无法进行。请至少开启一个提供基础资料的来源。
        </p>
      )}
      {hasUnsavedDrafts && (
        <p className="settings-dirty-hint" role="status">
          有未保存的输入改动（网关 / API Key / AI 翻译），请点击对应的保存按钮后才会生效。
        </p>
      )}
      {error && (
        <p className="provider-blocked" role="alert">
          资料源偏好未能读取或保存：{error}
          {!ready && <button type="button" onClick={() => retryLoad((n) => n + 1)}>重试读取资料源</button>}
          {!ready && unreadableCredentials && (
            <>
              {confirmKeyReset && <span>此操作会永久移除当前书库的五项资料源密钥，不影响作品和其他偏好。确定继续？</span>}
              <button type="button" disabled={resettingKeys} onClick={() => void resetUnreadableKeys()}>
                {confirmKeyReset ? "确认仅清除上述密钥" : "重新配置本机密钥"}
              </button>
              {confirmKeyReset && <button type="button" disabled={resettingKeys} onClick={() => setConfirmKeyReset(false)}>保留原设置</button>}
            </>
          )}
        </p>
      )}
    </div>
  );
}
