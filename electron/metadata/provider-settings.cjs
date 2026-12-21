const METADATA_CAPABILITIES = ['basic', 'rating', 'image', 'translation'];

const CAPABILITY_LABELS = {
  basic: '基础资料',
  rating: '评分',
  image: '图片',
  translation: '简介翻译'
};

// Translation is an operation applied to descriptions from these sources; it
// is not a translation service supplied by either metadata provider.
const DEFAULT_PROVIDERS = [
  { id: 'vndb', label: 'VNDB', capabilities: ['basic', 'image', 'translation'], builtIn: true },
  { id: 'community', label: '社区信息', capabilities: ['basic', 'image'], builtIn: true },
  { id: 'bangumi', label: 'Bangumi', capabilities: ['basic', 'rating', 'image', 'translation'], builtIn: true },
  { id: 'steam', label: 'Steam', capabilities: ['image'], builtIn: true }
];

function defaultProviderSettings() {
  return { disabled: [], priority: {}, capabilityOff: {} };
}

function normalizeProviderSettings(value) {
  const fallback = defaultProviderSettings();
  if (!value || typeof value !== 'object' || Array.isArray(value)) return fallback;
  const known = new Set(DEFAULT_PROVIDERS.map(provider => provider.id));
  const disabled = Array.isArray(value.disabled)
    ? [...new Set(value.disabled.filter(id => typeof id === 'string' && known.has(id)))]
    : [];
  const priority = {};
  if (value.priority && typeof value.priority === 'object' && !Array.isArray(value.priority)) {
    for (const [id, rank] of Object.entries(value.priority)) {
      if (known.has(id) && Number.isFinite(Number(rank))) priority[id] = Number(rank);
    }
  }
  const capabilityOff = {};
  if (value.capabilityOff && typeof value.capabilityOff === 'object' && !Array.isArray(value.capabilityOff)) {
    for (const [id, list] of Object.entries(value.capabilityOff)) {
      if (!known.has(id) || !Array.isArray(list)) continue;
      capabilityOff[id] = [...new Set(list.filter(item => METADATA_CAPABILITIES.includes(item)))];
    }
  }
  return { disabled, priority, capabilityOff };
}

function isProviderEnabled(settings, providerId) {
  return !normalizeProviderSettings(settings).disabled.includes(providerId);
}

function canProviderServe(settings, providerId, capability) {
  const normalized = normalizeProviderSettings(settings);
  const definition = DEFAULT_PROVIDERS.find(provider => provider.id === providerId);
  return Boolean(definition && !normalized.disabled.includes(providerId) && definition.capabilities.includes(capability) &&
    !(normalized.capabilityOff[providerId] || []).includes(capability));
}

function activeProvidersFor(settings, capability) {
  const normalized = normalizeProviderSettings(settings);
  return DEFAULT_PROVIDERS
    .filter(provider => capability
      ? canProviderServe(normalized, provider.id, capability)
      : !normalized.disabled.includes(provider.id))
    .slice()
    .sort((left, right) => (normalized.priority[left.id] ?? DEFAULT_PROVIDERS.indexOf(left)) -
      (normalized.priority[right.id] ?? DEFAULT_PROVIDERS.indexOf(right)) || left.id.localeCompare(right.id));
}

async function runProvider(settings, providerId, capability, invoke) {
  if (!canProviderServe(settings, providerId, capability)) return [];
  const result = await invoke();
  return Array.isArray(result) ? result : result == null ? [] : [result];
}

function providerIdForSource(source) {
  const label = String(source || '').trim().toLowerCase();
  const legacySourceProviders = {
    steam: 'steam',
    vndb: 'vndb', 'vndb截图': 'vndb', 'vndb封面': 'vndb', 'vndb(official)': 'vndb', 'vndb(image)': 'vndb',
    官网: 'vndb', bangumi: 'bangumi', 'bangumi封面': 'bangumi', bgm: 'bangumi',
    lzacg: 'community', '量子acg': 'community', dlsite: 'community', '2dfan': 'community', galgamewiki: 'community',
    '本地文件夹': 'local', '当前横版图': 'local'
  };
  return legacySourceProviders[label] || '';
}

function filterProviderResults(settings, capability, results) {
  return (Array.isArray(results) ? results : []).filter(item => {
    const providerId = item?.providerId || providerIdForSource(item?.source || item?.provider || item?.metadataSource);
    return providerId === 'local' || Boolean(providerId && canProviderServe(settings, providerId, capability));
  });
}

function tagProviderResults(providerId, results) {
  return (Array.isArray(results) ? results : []).map(item => ({ ...item, providerId }));
}

function orderByProviderPriority(settings, capability, results) {
  const rank = new Map(activeProvidersFor(settings, capability).map((provider, index) => [provider.id, index]));
  return filterProviderResults(settings, capability, results).slice().sort((left, right) => {
    const leftId = left?.providerId || providerIdForSource(left?.source || left?.provider || left?.metadataSource);
    const rightId = right?.providerId || providerIdForSource(right?.source || right?.provider || right?.metadataSource);
    return (rank.get(leftId) ?? Number.MAX_SAFE_INTEGER) - (rank.get(rightId) ?? Number.MAX_SAFE_INTEGER) ||
      Number(right.confidence || right.score || 0) - Number(left.confidence || left.score || 0);
  });
}

module.exports = {
  METADATA_CAPABILITIES,
  CAPABILITY_LABELS,
  DEFAULT_PROVIDERS,
  defaultProviderSettings,
  normalizeProviderSettings,
  isProviderEnabled,
  canProviderServe,
  activeProvidersFor,
  runProvider,
  providerIdForSource,
  tagProviderResults,
  filterProviderResults,
  orderByProviderPriority
};
