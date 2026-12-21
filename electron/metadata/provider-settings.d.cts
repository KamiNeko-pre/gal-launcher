export type MetadataCapability = "basic" | "rating" | "image" | "translation";
export interface ProviderDefinition {
  id: string;
  label: string;
  capabilities: MetadataCapability[];
  builtIn?: boolean;
}
export interface ProviderSettings {
  disabled: string[];
  priority: Record<string, number>;
  capabilityOff: Record<string, MetadataCapability[]>;
}
export const METADATA_CAPABILITIES: MetadataCapability[];
export const CAPABILITY_LABELS: Record<MetadataCapability, string>;
export const DEFAULT_PROVIDERS: ProviderDefinition[];
export function defaultProviderSettings(): ProviderSettings;
export function normalizeProviderSettings(value: unknown): ProviderSettings;
export function isProviderEnabled(settings: ProviderSettings, providerId: string): boolean;
export function canProviderServe(settings: ProviderSettings, providerId: string, capability: MetadataCapability): boolean;
export function activeProvidersFor(settings: ProviderSettings, capability?: MetadataCapability): ProviderDefinition[];
export function runProvider<T>(settings: ProviderSettings, providerId: string, capability: MetadataCapability, invoke: () => Promise<T> | T): Promise<T[]>;
export function providerIdForSource(source: unknown): string;
export function tagProviderResults<T extends object>(providerId: string, results: T[]): Array<T & { providerId: string }>;
export function filterProviderResults<T>(settings: ProviderSettings, capability: MetadataCapability, results: T[]): T[];
export function orderByProviderPriority<T>(settings: ProviderSettings, capability: MetadataCapability, results: T[]): T[];
