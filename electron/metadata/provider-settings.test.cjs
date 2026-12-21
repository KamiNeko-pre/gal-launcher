const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const ts = require('typescript');
const policy = require('./provider-settings.cjs');
const {
  DEFAULT_PROVIDERS,
  defaultProviderSettings,
  normalizeProviderSettings,
  canProviderServe,
  runProvider,
  filterProviderResults
} = policy;

function mainFunction(name, dependencies) {
  const file = path.join(__dirname, '..', 'main.cjs');
  const source = fs.readFileSync(file, 'utf8');
  const ast = ts.createSourceFile('main.cjs', source, ts.ScriptTarget.Latest, true, ts.ScriptKind.JS);
  const declaration = ast.statements.find(node => ts.isFunctionDeclaration(node) && node.name?.text === name);
  assert.ok(declaration, `${name} is declared in main.cjs`);
  const context = vm.createContext({
    Date,
    console,
    process,
    crypto: require('node:crypto'),
    ...policy,
    ...dependencies
  });
  vm.runInContext(declaration.getText(ast), context);
  return context[name];
}

test('a disabled source does not reach its injected request boundary', async () => {
  const settings = normalizeProviderSettings({ disabled: ['vndb'] });
  let requested = false;
  const result = await runProvider(settings, 'vndb', 'basic', async () => {
    requested = true;
    return ['VNDB result'];
  });
  assert.deepEqual(result, []);
  assert.equal(requested, false);
});

test('turning off one capability leaves an enabled sibling capability usable', async () => {
  const settings = normalizeProviderSettings({ capabilityOff: { vndb: ['image'] } });
  let basicRequested = false;
  let imageRequested = false;
  await runProvider(settings, 'vndb', 'basic', async () => { basicRequested = true; return ['metadata']; });
  await runProvider(settings, 'vndb', 'image', async () => { imageRequested = true; return ['image']; });
  assert.equal(basicRequested, true);
  assert.equal(imageRequested, false);
});

test('enabled sibling sources still run when one provider capability is disabled', async () => {
  const settings = normalizeProviderSettings({ disabled: ['steam'] });
  let bangumiRequested = false;
  const rating = await runProvider(settings, 'bangumi', 'rating', async () => {
    bangumiRequested = true;
    return ['rating'];
  });
  assert.deepEqual(rating, ['rating']);
  assert.equal(bangumiRequested, true);
});

test('provider capability definitions describe implemented source boundaries', () => {
  const byId = Object.fromEntries(DEFAULT_PROVIDERS.map(provider => [provider.id, provider.capabilities]));
  assert.equal(byId.steam.includes('basic'), false);
  assert.equal(byId.vndb.includes('translation'), true);
  assert.equal(byId.bangumi.includes('translation'), true);
  assert.equal(byId.vndb.includes('rating'), false);
});

test('disabled providers are removed from previously cached source results', () => {
  const settings = normalizeProviderSettings({ disabled: ['community'] });
  const cached = [
    { source: 'Steam', url: 'steam-image' },
    { source: 'Lzacg', url: 'community-image' },
    { source: 'VNDB截图', url: 'vndb-image' }
  ];
  assert.deepEqual(filterProviderResults(settings, 'image', cached), [cached[0], cached[2]]);
});

test('main-process metadata paths use the central provider policy at their request boundary', () => {
  const source = fs.readFileSync(path.join(__dirname, '..', 'main.cjs'), 'utf8');
  assert.match(source, /require\(["']\.\/metadata\/provider-settings\.cjs["']\)/);
  for (const functionName of ['searchMetadataCandidates', 'lookupBangumiRating', 'findCoverCandidates', 'hydrateMetadataCandidate']) {
    const start = source.indexOf(`async function ${functionName}`);
    assert.notEqual(start, -1, `${functionName} exists`);
    const next = source.indexOf('\nasync function ', start + 1);
    const body = source.slice(start, next < 0 ? undefined : next);
    assert.match(body, /runProvider\(/, `${functionName} must guard provider work centrally`);
  }
});

test('main search with every basic source disabled makes zero provider requests', async () => {
  const calls = [];
  const search = mainFunction('searchMetadataCandidates', {
    titleQueriesFor: () => ['fixture'],
    searchVndb: async () => { calls.push('vndb'); return []; },
    galgameWikiClient: { search: async () => { calls.push('community'); return []; } },
    directNetworkClient: { requestJson: async () => { calls.push('bangumi'); return { status: 'success', data: { data: [] } }; } },
    app: { getVersion: () => 'test' },
    coverDomainLimiter: { run: (_domain, _limit, callback) => callback() }
  });
  await assert.rejects(search({ title: 'Fixture' }, '', normalizeProviderSettings({ disabled: ['vndb', 'community', 'bangumi', 'steam'] })), /所有基础资料源都已关闭/);
  assert.deepEqual(calls, []);
});

test('main community provider is reached after higher-priority VNDB is disabled', async () => {
  const calls = [];
  const search = mainFunction('searchMetadataCandidates', {
    titleQueriesFor: () => ['fixture'],
    galgameWikiClient: { search: async () => { calls.push('community'); return [{ id: 'c1', title: '社区条目' }]; } },
    toGalgameWikiCandidate: (_query, item) => ({ source: 'galgamewiki', sourceId: item.id, confidence: 1, title: item.title }),
    similarity: () => 1,
    coverDomainLimiter: { run: (_domain, _limit, callback) => callback() }
  });
  const settings = normalizeProviderSettings({ disabled: ['vndb', 'bangumi', 'steam'] });
  const candidates = await search({ title: 'Fixture' }, '', settings);
  assert.equal(candidates[0].providerId, 'community');
  assert.deepEqual(calls, ['community']);
});

test('main search respects provider priority and can fall through to Bangumi basic data while ratings remain disabled', async () => {
  const calls = [];
  const settings = normalizeProviderSettings({
    disabled: ['vndb', 'community', 'steam'],
    capabilityOff: { bangumi: ['rating'] },
    priority: { bangumi: 0 }
  });
  const search = mainFunction('searchMetadataCandidates', {
    titleQueriesFor: () => ['fixture'],
    directNetworkClient: { requestJson: async () => {
      calls.push('bangumi-basic');
      return { status: 'success', data: { data: [{ id: 7, name: 'Original', name_cn: '中文名', images: { large: 'cover' } }] } };
    } },
    app: { getVersion: () => 'test' },
    similarity: () => 1,
    stripMarkup: value => value
  });
  const candidates = await search({ title: 'Fixture' }, '', settings);
  assert.equal(candidates[0].providerId, 'bangumi');
  assert.equal(candidates[0].coverUrl, 'cover');
  assert.deepEqual(calls, ['bangumi-basic']);
  assert.equal(canProviderServe(settings, 'bangumi', 'rating'), false);
  assert.equal(canProviderServe(settings, 'bangumi', 'basic'), true);
});

test('main rating lookup does not invoke Bangumi when only rating is disabled', async () => {
  let called = false;
  const lookup = mainFunction('lookupBangumiRating', {
    lookupBangumiRatingFromSource: async () => { called = true; return { bgmScore: 9 }; }
  });
  const result = await lookup({ id: 'g' }, normalizeProviderSettings({ capabilityOff: { bangumi: ['rating'] } }));
  assert.equal(JSON.stringify(result), '{}');
  assert.equal(called, false);
});

test('main translation hydration preserves original text and skips translation when source translation is disabled', async () => {
  let translated = false;
  const hydrate = mainFunction('hydrateMetadataCandidate', {
    getVndbById: async () => ({ id: 'v1', title: 'Title', description: 'original text', developers: [], titles: [] }),
    searchVndb: async () => [],
    translateToChinese: async () => { translated = true; return { text: '译文', status: 'success' }; },
    stripMarkup: value => value,
    vndbTitleFields: () => ({}),
    pickPreferredTitle: vn => vn.title
  });
  const result = await hydrate({ id: 'g' }, { source: 'vndb', sourceId: 'v1', confidence: 1 }, {
    settings: normalizeProviderSettings({ capabilityOff: { vndb: ['translation'] } })
  });
  assert.equal(translated, false);
  assert.equal(result.description, 'original text');
  assert.equal(result.translationStatus, 'empty');
});

test('main cover cache omits disabled community candidates while retaining enabled Steam candidates', async () => {
  const cached = [
    { id: 'c', source: 'Lzacg', providerId: 'community', path: 'community' },
    { id: 's', source: 'Steam', providerId: 'steam', path: 'steam' }
  ];
  const find = mainFunction('findCoverCandidates', {
    coverSearchAttempts: { run: (_context, callback) => callback() },
    readCoverCandidateCache: () => cached,
    hasCachedCoverCandidates: items => items.length > 0
  });
  const result = await find({ id: 'g' }, normalizeProviderSettings({ disabled: ['community'] }));
  assert.deepEqual(result.map(item => item.providerId), ['steam']);
});

test('community cover search does not query VNDB for aliases when VNDB basic data is disabled', async () => {
  let vndbCalls = 0;
  let communityCalls = 0;
  const find = mainFunction('findLzacgCandidates', {
    rawTitleQueriesFor: () => ['Fixture'],
    searchVndb: async () => { vndbCalls++; return []; },
    searchLzacgArticles: async () => { communityCalls++; return []; },
    cleanText: value => value,
    isGenericSearchText: () => false,
    expandSearchAlias: value => [value],
    lzacgCandidatesForArticle: async () => []
  });
  await find({ title: 'Fixture' }, {
    fast: false,
    settings: normalizeProviderSettings({ disabled: ['vndb'] })
  });
  assert.equal(vndbCalls, 0);
  assert.equal(communityCalls, 1);
});
