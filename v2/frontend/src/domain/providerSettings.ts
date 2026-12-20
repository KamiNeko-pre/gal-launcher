import type {
  MetadataCapability,
  ProviderDefinition,
  ProviderSettings
} from "./types";

export const METADATA_CAPABILITIES: readonly MetadataCapability[] = [
  "basic",
  "rating",
  "image",
  "translation"
];

export const CAPABILITY_LABELS: Record<MetadataCapability, string> = {
  basic: "基础资料",
  rating: "评分",
  image: "图片",
  translation: "简介翻译"
};

export const DEFAULT_PROVIDERS: readonly ProviderDefinition[] = [
  { id: "vndb", label: "VNDB", capabilities: ["basic", "image", "translation"], builtIn: true },
  { id: "ymgal", label: "月幕 Galgame", capabilities: ["basic", "image"], builtIn: true },
  { id: "bangumi", label: "Bangumi", capabilities: ["basic", "rating", "image", "translation"], builtIn: true },
  { id: "steam", label: "Steam", capabilities: ["basic", "image"], builtIn: true },
  { id: "community", label: "社区信息", capabilities: ["basic", "image"], builtIn: true },
  { id: "steamgriddb", label: "SteamGridDB", capabilities: ["image"], builtIn: true },
  { id: "cngal", label: "CnGal 资料站", capabilities: ["image"], builtIn: true },
  { id: "igdb", label: "IGDB", capabilities: ["image"], builtIn: true }
];

export function defaultProviderSettings(): ProviderSettings {
  return { disabled: [], priority: {}, capabilityOff: {} };
}

export function normalizeProviderSettings(value: unknown): ProviderSettings {
  const fallback = defaultProviderSettings();
  if (!value || typeof value !== "object" || Array.isArray(value)) return fallback;
  const raw = value as Record<string, unknown>;
  const known = new Set(DEFAULT_PROVIDERS.map((p) => p.id));

  const disabled = Array.isArray(raw.disabled)
    ? Array.from(new Set(raw.disabled.filter((id): id is string => typeof id === "string" && known.has(id))))
    : [];

  const priority: Record<string, number> = {};
  if (raw.priority && typeof raw.priority === "object" && !Array.isArray(raw.priority)) {
    for (const [id, rank] of Object.entries(raw.priority as Record<string, unknown>)) {
      if (known.has(id) && Number.isFinite(Number(rank))) priority[id] = Number(rank);
    }
  }

  const capabilityOff: Record<string, MetadataCapability[]> = {};
  if (raw.capabilityOff && typeof raw.capabilityOff === "object" && !Array.isArray(raw.capabilityOff)) {
    for (const [id, list] of Object.entries(raw.capabilityOff as Record<string, unknown>)) {
      if (!known.has(id) || !Array.isArray(list)) continue;
      capabilityOff[id] = Array.from(
        new Set(list.filter((item): item is MetadataCapability => METADATA_CAPABILITIES.includes(item as MetadataCapability)))
      );
    }
  }
  const trimOpt = (val: unknown): string | undefined =>
    typeof val === "string" && val.trim() ? val.trim() : undefined;

  const out: ProviderSettings = { disabled, priority, capabilityOff };
  const steamGridDBApiKey = trimOpt(raw.steamGridDBApiKey);
  if (steamGridDBApiKey) out.steamGridDBApiKey = steamGridDBApiKey;
  const igdbClientId = trimOpt(raw.igdbClientId);
  if (igdbClientId) out.igdbClientId = igdbClientId;
  const igdbClientSecret = trimOpt(raw.igdbClientSecret);
  if (igdbClientSecret) out.igdbClientSecret = igdbClientSecret;
  const braveSearchApiKey = trimOpt(raw.braveSearchApiKey);
  if (braveSearchApiKey) out.braveSearchApiKey = braveSearchApiKey;
  const googleCseApiKey = trimOpt(raw.googleCseApiKey);
  if (googleCseApiKey) out.googleCseApiKey = googleCseApiKey;
  const googleCseCx = trimOpt(raw.googleCseCx);
  if (googleCseCx) out.googleCseCx = googleCseCx;
  const coverGatewayUrl = trimOpt(raw.coverGatewayUrl)?.replace(/\/+$/, "");
  if (coverGatewayUrl) out.coverGatewayUrl = coverGatewayUrl;
  const coverGatewayToken = trimOpt(raw.coverGatewayToken);
  if (coverGatewayToken) out.coverGatewayToken = coverGatewayToken;
  return out;
}

export function isProviderEnabled(settings: ProviderSettings, providerId: string): boolean {
  return !normalizeProviderSettings(settings).disabled.includes(providerId);
}

export function canProviderServe(
  settings: ProviderSettings,
  providerId: string,
  capability: MetadataCapability
): boolean {
  const normalized = normalizeProviderSettings(settings);
  const definition = DEFAULT_PROVIDERS.find((p) => p.id === providerId);
  return Boolean(
    definition &&
      !normalized.disabled.includes(providerId) &&
      definition.capabilities.includes(capability) &&
      !(normalized.capabilityOff[providerId] || []).includes(capability)
  );
}

export function activeProvidersFor(
  settings: ProviderSettings,
  providers: readonly ProviderDefinition[] = DEFAULT_PROVIDERS,
  capability?: MetadataCapability
): ProviderDefinition[] {
  const normalized = normalizeProviderSettings(settings);
  return providers
    .filter((provider) =>
      capability ? canProviderServe(normalized, provider.id, capability) : !normalized.disabled.includes(provider.id)
    )
    .slice()
    .sort(
      (left, right) =>
        (normalized.priority[left.id] ?? providers.indexOf(left)) -
          (normalized.priority[right.id] ?? providers.indexOf(right)) ||
        left.id.localeCompare(right.id)
    );
}

export function providerSearchPlan(
  settings: ProviderSettings,
  providers: readonly ProviderDefinition[] = DEFAULT_PROVIDERS,
  capability: MetadataCapability = "basic"
) {
  const active = activeProvidersFor(settings, providers, capability);
  return {
    providers: active.map((p) => p.id),
    blocked: active.length === 0,
    reason:
      active.length === 0
        ? providers.length === 0
          ? "没有可用的资料源"
          : `所有资料源都已关闭（${CAPABILITY_LABELS[capability]}）`
        : ""
  };
}
