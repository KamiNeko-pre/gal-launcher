const { test } = require('node:test');
const assert = require('node:assert/strict');
const { selectSessionProcesses, readProcessTable } = require('./session-processes.cjs');
const row = (pid, parentPid, seconds) => ({ pid, parentPid, createdAt: new Date(seconds * 1000).toISOString() });

test('continuously adopts children while the parent is alive, then survives parent exit', () => {
  const root = row(10, 1, 100), child = row(20, 10, 110);
  const first = selectSessionProcesses([root], [root, child, row(99, 1, 120)]);
  assert.deepEqual(first.pids, [10, 20]);
  assert.deepEqual(selectSessionProcesses(first.identities, [child]).pids, [20]);
  assert.deepEqual(selectSessionProcesses(first.identities, []).pids, []);
});

test('discovers sibling wrapper chains after exit without depending on executable directory', () => {
  const root = row(10, 1, 100), wrapper = row(20, 10, 110), engine = row(30, 20, 120);
  assert.deepEqual(selectSessionProcesses([root], [engine, wrapper]).pids.sort(), [20, 30]);
  assert.deepEqual(selectSessionProcesses([root, wrapper], [engine]).pids, [30]);
});

test('protects unrelated processes, older children and reused parent identities', () => {
  const root = row(10, 1, 100);
  assert.deepEqual(selectSessionProcesses([root], [row(99, 1, 110), row(20, 10, 90)]).pids, []);
  assert.deepEqual(selectSessionProcesses([root], [row(10, 1, 200), row(20, 10, 210)]).pids, []);
  assert.equal(selectSessionProcesses([], []).state, 'unknown');
  assert.equal(selectSessionProcesses([root], null).state, 'unknown');
});

test('snapshot errors and malformed creation dates never become evidence of exit', async () => {
  const fake = stdout => (_exe, _args, _opts, cb) => cb(null, stdout);
  assert.equal(await readProcessTable(fake('broken')), null);
  assert.equal(await readProcessTable(fake('[{"pid":1,"parentPid":0,"createdAt":null}]')), null);
  assert.deepEqual(await readProcessTable(fake('[]')), []);
});
