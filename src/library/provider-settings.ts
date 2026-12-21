import {
  METADATA_CAPABILITIES,
  CAPABILITY_LABELS,
  DEFAULT_PROVIDERS,
  defaultProviderSettings,
  normalizeProviderSettings,
  isProviderEnabled as isEnabled,
  canProviderServe as canServe,
  activeProvidersFor as activeProviders,
  type MetadataCapability,
  type ProviderDefinition,
  type ProviderSettings
} from "../../electron/metadata/provider-settings.cjs";

export type { MetadataCapability, ProviderDefinition, ProviderSettings };

export { METADATA_CAPABILITIES, CAPABILITY_LABELS, DEFAULT_PROVIDERS, defaultProviderSettings, normalizeProviderSettings };

export function isProviderEnabled(settings: ProviderSettings, providerId: string): boolean {
  return isEnabled(settings, providerId);
}

export function canProviderServe(settings: ProviderSettings, provider: string | ProviderDefinition, capability: MetadataCapability): boolean {
  return canServe(settings, typeof provider === "string" ? provider : provider.id, capability);
}

export function activeProvidersFor(
  settings: ProviderSettings,
  providers: ProviderDefinition[] = DEFAULT_PROVIDERS,
  capability?: MetadataCapability
): ProviderDefinition[] {
  if (providers === DEFAULT_PROVIDERS) return activeProviders(settings, capability);
  const normalized = normalizeProviderSettings(settings);
  return providers
    .filter(provider => capability
      ? canServe(normalized, provider.id, capability)
      : isEnabled(normalized, provider.id))
    .slice()
    .sort((left, right) => (normalized.priority[left.id] ?? providers.indexOf(left)) -
      (normalized.priority[right.id] ?? providers.indexOf(right)) || left.id.localeCompare(right.id));
}

export function providerSearchPlan(
  settings: ProviderSettings,
  providers: ProviderDefinition[] = DEFAULT_PROVIDERS,
  capability: MetadataCapability = "basic"
) {
  const active = activeProvidersFor(settings, providers, capability);
  return {
    providers: active.map(provider => provider.id),
    blocked: active.length === 0,
    reason: active.length === 0
      ? (providers.length === 0 ? "没有可用的资料源" : `所有资料源都已关闭（${CAPABILITY_LABELS[capability]}）`)
      : ""
  };
}

export const capabilityLabel = (capability: MetadataCapability): string => CAPABILITY_LABELS[capability] || capability;
