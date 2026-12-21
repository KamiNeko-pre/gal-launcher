'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const test = require('node:test');
const vm = require('node:vm');
const ts = require('typescript');

function harness() {
  const source = fs.readFileSync(require.resolve('../../src/useLibrary.ts'), 'utf8');
  const ast = ts.createSourceFile('useLibrary.ts', source, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS);
  const names = new Set(['startEdit', 'closeEdit', 'saveDraft', 'persistGame', 'persistGameUpdate', 'mergeEditedGame']);
  const declarations = [];
  function visit(node) {
    if (ts.isFunctionDeclaration(node) && names.has(node.name?.text)) declarations.push(node.getText(ast));
    ts.forEachChild(node, visit);
  }
  visit(ast);
  const game = { id: 'g', title: 'Old title', developer: 'Old developer', description: 'Old description', tags: ['old'], bookshelfIds: ['a'], localeEmulator: { enabled: false, executablePath: 'old.exe' }, bgmScore: 7, metadataManualFields: [] };
  const context = vm.createContext({ games: [game], draft: null, editBaselineRef: { current: null }, structuredClone,
    setGames: update => { context.games = update(context.games); },
    setDraft: value => { context.draft = typeof value === 'function' ? value(context.draft) : value; },
    setIsEditing() {}, setNotice() {}, nowIso: () => '2026-10-03T00:00:00Z' });
  const js = ts.transpileModule(declarations.join('\n'), { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText;
  vm.runInContext(js, context);
  context.startEdit(game);
  return context;
}

test('saving one edited field preserves concurrent metadata, rating and library settings', () => {
  const h = harness();
  h.draft = { ...h.draft, title: 'My title' };
  h.games = [{ ...h.games[0], developer: 'New developer', description: 'New description', bgmScore: 9, bookshelfIds: ['b'], magpieEnabled: true }];
  h.saveDraft();
  assert.equal(h.games[0].title, 'My title');
  assert.equal(h.games[0].developer, 'New developer');
  assert.equal(h.games[0].description, 'New description');
  assert.equal(h.games[0].bgmScore, 9);
  assert.deepEqual(Array.from(h.games[0].bookshelfIds), ['b']);
  assert.equal(h.games[0].magpieEnabled, true);
  assert.deepEqual(Array.from(h.games[0].metadataManualFields), ['title']);
});

test('editing a nested launch preference preserves a concurrently changed sibling property', () => {
  const h = harness();
  h.draft = { ...h.draft, localeEmulator: { ...h.draft.localeEmulator, enabled: true } };
  h.games = [{ ...h.games[0], localeEmulator: { enabled: false, executablePath: 'new.exe' }, runAsAdministrator: true }];
  h.saveDraft();
  assert.equal(h.games[0].localeEmulator.enabled, true);
  assert.equal(h.games[0].localeEmulator.executablePath, 'new.exe');
  assert.equal(h.games[0].runAsAdministrator, true);
});

test('saving an untouched draft preserves updates and does not mark automatic metadata manual', () => {
  const h = harness();
  h.games = [{ ...h.games[0], developer: 'Automatic developer', metadataManualFields: ['tags'] }];
  h.saveDraft();
  assert.equal(h.games[0].developer, 'Automatic developer');
  assert.deepEqual(Array.from(h.games[0].metadataManualFields), ['tags']);
});

test('ordinary edits, explicit empty values and same-field user changes still apply', () => {
  const h = harness();
  h.draft = { ...h.draft, developer: '', tags: [], runAsAdministrator: true, launchArguments: '--windowed' };
  h.games = [{ ...h.games[0], developer: 'Concurrent developer' }];
  h.saveDraft();
  assert.equal(h.games[0].developer, '');
  assert.equal(h.games[0].tags.length, 0);
  assert.equal(h.games[0].runAsAdministrator, true);
  assert.equal(h.games[0].launchArguments, '--windowed');
  assert.deepEqual(Array.from(h.games[0].metadataManualFields), ['developer', 'tags']);
});

test('a game removed while editing is not resurrected by save', () => {
  const h = harness(); h.games = []; h.saveDraft();
  assert.equal(h.games.length, 0);
});

test('cancel discards edits and leaves the current record unchanged', () => {
  const h = harness(); const current = h.games[0];
  h.draft = { ...h.draft, title: 'Discarded' }; h.closeEdit();
  assert.equal(h.games[0], current); assert.equal(h.draft, null);
});
