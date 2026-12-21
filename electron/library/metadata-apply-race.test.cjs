'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const test = require('node:test');
const vm = require('node:vm');
const ts = require('typescript');

function makeDeferred() {
  let resolve;
  const promise = new Promise((done) => { resolve = done; });
  return { promise, resolve };
}

function loadMetadataApplyHarness(initialGame) {
  const source = fs.readFileSync(require.resolve('../../src/useLibrary.ts'), 'utf8');
  const ast = ts.createSourceFile('useLibrary.ts', source, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS);
  const hook = ast.statements.find((node) => ts.isFunctionDeclaration(node) && node.name?.text === 'useLibrary');
  assert.ok(hook, 'useLibrary hook exists');
  const functions = new Map();
  function visit(node) {
    if (ts.isFunctionDeclaration(node) && node.name) functions.set(node.name.text, node);
    ts.forEachChild(node, visit);
  }
  visit(hook);
  const names = ['mergeMetadata', 'persistGame', 'persistGameUpdate', 'applyMetadataCandidate', 'retryTranslation', 'rescanMetadata'];
  const declarations = names.filter(name => functions.has(name)).map(name => functions.get(name).getText(ast)).join('\n');
  const executable = ts.transpileModule(declarations, {
    compilerOptions: { target: ts.ScriptTarget.ES2022 }
  }).outputText;
  const deferred = makeDeferred();
  let tick = 0;
  const context = vm.createContext({
    games: [initialGame],
    candidateGameId: initialGame.id,
    selectedIdRef: { current: initialGame.id },
    isApplyingMetadata: false,
    isBulkMetadataReviewOpen: false,
    window: { galLauncher: {
      applyMetadataCandidate: () => deferred.promise,
      enrichOnlineMetadata: () => deferred.promise,
      rescanMetadata: () => deferred.promise
    } },
    setGames: update => { context.games = update(context.games); },
    nowIso: () => `2026-10-02T00:00:00.00${tick++}Z`,
    setIsApplyingMetadata() {},
    setNotice() {},
    setSelectedId() {},
    setCandidateGameId() {},
    setMetadataCandidates() {},
    setMetadataKeyword() {},
    setIsCandidatePickerOpen() {},
    setIsBulkMetadataReviewOpen() {},
    openMetadataCandidates: async candidate => { context.candidateSearchGame = candidate; }
  });
  vm.runInContext(`${executable}; globalThis.__apply = applyMetadataCandidate; globalThis.__retry = retryTranslation; globalThis.__rescan = rescanMetadata; globalThis.__persist = persistGame;`, context);
  return { context, deferred };
}

const game = () => ({
  id: 'g', title: 'Original', developer: 'Auto old', tags: ['old'], bookshelfIds: ['shelf-a'],
  updatedAt: '2026-10-01T00:00:00.000Z'
});

test('delayed candidate apply preserves a manual field and a concurrent sibling edit', async () => {
  const { context, deferred } = loadMetadataApplyHarness(game());
  const applying = context.__apply({ title: 'Provider title' });
  context.__persist({
    ...context.games[0],
    developer: 'Manual dev',
    tags: ['manual-tag'],
    metadataManualFields: ['developer', 'tags'],
    bookshelfIds: ['shelf-b'],
    magpieEnabled: true
  });
  deferred.resolve({ developer: 'Provider dev', tags: ['provider'] });
  await applying;

  assert.equal(context.games[0].developer, 'Manual dev');
  assert.deepEqual(Array.from(context.games[0].metadataManualFields), ['developer', 'tags']);
  assert.deepEqual(Array.from(context.games[0].bookshelfIds), ['shelf-b']);
  assert.equal(context.games[0].magpieEnabled, true);
  assert.deepEqual(Array.from(context.games[0].tags), ['manual-tag']);
});

test('delayed candidate apply does not resurrect a game removed while it was pending', async () => {
  const { context, deferred } = loadMetadataApplyHarness(game());
  const applying = context.__apply({ title: 'Provider title' });
  context.setGames(current => current.filter(item => item.id !== 'g'));
  deferred.resolve({ developer: 'Provider dev' });
  await applying;

  assert.deepEqual(Array.from(context.games), []);
});

test('a normal candidate response still applies provider metadata', async () => {
  const { context, deferred } = loadMetadataApplyHarness(game());
  const applying = context.__apply({ title: 'Provider title' });
  deferred.resolve({ developer: 'Provider dev', tags: ['provider'] });
  await applying;

  assert.equal(context.games[0].developer, 'Provider dev');
  assert.deepEqual(Array.from(context.games[0].tags), ['provider']);
});

test('delayed translation retry preserves a manual description and current sibling fields', async () => {
  const { context, deferred } = loadMetadataApplyHarness({ ...game(), description: 'original' });
  const applying = context.__retry(context.games[0]);
  context.__persist({
    ...context.games[0],
    description: 'Manual description',
    metadataManualFields: ['description'],
    bookshelfIds: ['shelf-b'],
    executablePath: 'D:\\new\\game.exe',
    runAsAdministrator: true
  });
  deferred.resolve({ description: 'Provider description', descriptionZh: '资料简介', translationStatus: 'success' });
  await applying;

  assert.equal(context.games[0].description, 'Manual description');
  assert.deepEqual(Array.from(context.games[0].metadataManualFields), ['description']);
  assert.deepEqual(Array.from(context.games[0].bookshelfIds), ['shelf-b']);
  assert.equal(context.games[0].executablePath, 'D:\\new\\game.exe');
  assert.equal(context.games[0].runAsAdministrator, true);
});

test('delayed metadata rescan preserves a manual description and current sibling fields', async () => {
  const { context, deferred } = loadMetadataApplyHarness({ ...game(), description: 'original' });
  const applying = context.__rescan(context.games[0]);
  context.__persist({
    ...context.games[0],
    description: 'Manual description',
    metadataManualFields: ['description'],
    bookshelfIds: ['shelf-b'],
    executablePath: 'D:\\new\\game.exe',
    runAsAdministrator: true
  });
  deferred.resolve({ description: 'Provider description', descriptionZh: '资料简介', translationStatus: 'success' });
  await applying;

  assert.equal(context.games[0].description, 'Manual description');
  assert.deepEqual(Array.from(context.games[0].metadataManualFields), ['description']);
  assert.deepEqual(Array.from(context.games[0].bookshelfIds), ['shelf-b']);
  assert.equal(context.games[0].executablePath, 'D:\\new\\game.exe');
  assert.equal(context.games[0].runAsAdministrator, true);
  assert.equal(context.candidateSearchGame.description, '资料简介');
});

test('delayed translation retry does not resurrect a deleted game', async () => {
  const { context, deferred } = loadMetadataApplyHarness({ ...game(), description: 'original' });
  const applying = context.__retry(context.games[0]);
  context.setGames(current => current.filter(item => item.id !== 'g'));
  deferred.resolve({ description: 'Provider description' });
  await applying;

  assert.deepEqual(Array.from(context.games), []);
});

test('delayed metadata rescan does not resurrect a deleted game', async () => {
  const { context, deferred } = loadMetadataApplyHarness({ ...game(), description: 'original' });
  const applying = context.__rescan(context.games[0]);
  context.setGames(current => current.filter(item => item.id !== 'g'));
  deferred.resolve({ description: 'Provider description' });
  await applying;

  assert.deepEqual(Array.from(context.games), []);
});

test('translation preserves ratings for both successful and retry-pending bindings; candidate apply invalidates the old rating', async () => {
  for (const bgmRatingStatus of ['success', 'failed']) {
    const ratings={bgmScore:83.4,bgmScoreCount:172,bgmRank:241,bgmId:9001,bgmRatingStatus,bgmRatingCheckedAt:'2026-10-01',bgmRatingLastAttemptAt:'2026-10-02',bgmRatingNextRetryAt:'2026-10-03'};
    const {context,deferred}=loadMetadataApplyHarness({...game(),...ratings});
    const translating=context.__retry(context.games[0]);
    deferred.resolve({descriptionZh:'译文',translationStatus:'success'});await translating;
    for(const [key,value] of Object.entries(ratings))assert.equal(context.games[0][key],value,key);
    assert.equal(context.games[0].descriptionZh,'译文');
  }
  const {context,deferred}=loadMetadataApplyHarness({...game(),bgmScore:83.4,bgmId:9001,bgmRatingStatus:'success'});
  const applying=context.__apply({title:'New binding'});deferred.resolve({title:'New title'});await applying;
  assert.equal(context.games[0].bgmScore,0);assert.equal(context.games[0].bgmId,0);assert.equal(context.games[0].bgmRatingStatus,undefined);
});
