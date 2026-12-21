const test = require("node:test");
const assert = require("node:assert/strict");
const { createWriteGate } = require("./write-gate.cjs");

test("pause waits for active writers and blocks new writes until resumed", async () => {
  const gate = createWriteGate();
  let finishFirst;
  let secondStarted = false;
  const first = gate.withWrite(() => new Promise(resolve => { finishFirst = resolve; }));
  const pause = gate.pause();
  const second = gate.withWrite(async () => { secondStarted = true; });

  await Promise.resolve();
  assert.equal(secondStarted, false);
  finishFirst();
  const resume = await pause;
  await first;
  await Promise.resolve();
  assert.equal(secondStarted, false);
  resume();
  await second;
  assert.equal(secondStarted, true);
});

test("rejects overlapping pauses without releasing the first pause", async () => {
  const gate = createWriteGate();
  const resume = await gate.pause();
  await assert.rejects(gate.pause(), /already paused/i);
  let started = false;
  const write = gate.withWrite(() => { started = true; });
  await Promise.resolve();
  assert.equal(started, false);
  resume();
  await write;
  assert.equal(started, true);
});
