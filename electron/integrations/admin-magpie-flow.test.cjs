const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { needsAdminMagpieChoice, buildAdminMagpieConflictDialog, resolveAdminMagpieChoice } = require("./admin-magpie-flow.cjs");

test("new or permission-compatible Magpie instances need no prelaunch choice", () => {
  assert.equal(needsAdminMagpieChoice({ state: "none" }), false);
  assert.equal(needsAdminMagpieChoice({ state: "compatible" }), false);
  assert.equal(resolveAdminMagpieChoice({ state: "none" }, null), "integrated");
});

test("an incompatible running instance offers the three specified choices", () => {
  const probe = { state: "incompatible", activeScaling: false };
  assert.equal(needsAdminMagpieChoice(probe), true);
  assert.deepEqual(buildAdminMagpieConflictDialog(probe).buttons, ["重启 Magpie 并启动", "本次不超分", "取消启动"]);
  assert.equal(resolveAdminMagpieChoice(probe, 0), "restart");
  assert.equal(resolveAdminMagpieChoice(probe, 1), "skip");
  assert.equal(resolveAdminMagpieChoice(probe, 2), "cancel");
});

test("Magpie scaling another window removes restart from the available choices", () => {
  const probe = { state: "incompatible", activeScaling: true };
  const dialog = buildAdminMagpieConflictDialog(probe);
  assert.deepEqual(dialog.buttons, ["本次不超分", "取消启动"]);
  assert.match(dialog.message, /正在缩放其他窗口/);
  assert.equal(resolveAdminMagpieChoice(probe, 0), "skip");
  assert.equal(resolveAdminMagpieChoice(probe, 1), "cancel");
});

test("unknown preflight state fails closed into an explicit choice", () => {
  const probe = { state: "unknown", activeScaling: false, reason: "读取失败" };
  assert.equal(needsAdminMagpieChoice(probe), true);
  assert.equal(resolveAdminMagpieChoice(probe, 2), "cancel");
});

test("main process preflights the Magpie conflict before launching an elevated game", () => {
  const main = fs.readFileSync(path.join(__dirname, "..", "main.cjs"), "utf8");
  const policy = fs.readFileSync(path.join(__dirname, "admin-magpie-flow.cjs"), "utf8");
  assert.ok(main.includes("needsAdminMagpieChoice"), "main must use the conflict decision policy");
  assert.ok(main.includes("-InspectOnly"), "the running Magpie state must be checked read-only");
  assert.ok(main.includes("resolveAdminMagpieChoice"), "the specified user choice must control this launch");
  assert.ok(main.includes("buildAdminMagpieConflictDialog"), "the conflict dialog must use the specified button policy");
  assert.ok(policy.includes("重启 Magpie 并启动"), "the conflict policy must expose the restart choice");
  const inspectAt = main.indexOf("-InspectOnly");
  const launchAt = main.indexOf("launchAdminGameWithMagpie(");
  assert.ok(inspectAt >= 0 && launchAt > inspectAt, "Magpie preflight must happen before the fused launch");
});

test("fused launch reports UAC cancellation without starting a session or retrying elevation", () => {
  const main = fs.readFileSync(path.join(__dirname, "..", "main.cjs"), "utf8");
  assert.ok(main.includes("launchAdminGameWithMagpie("));
  assert.ok(/nativeCode\s*===?\s*1223/.test(main), "UAC cancellation must be mapped to a cancelled launch");
  assert.ok(/reason:\s*["']uac-cancelled["']/.test(main), "cancellation must end this attempt without session tracking");
  assert.ok(/!fusedAdminMagpie[\s\S]*shouldTriggerMagpieAfterLaunch/.test(main), "the fused path must not ask the unelevated process to trigger Magpie again");
  const renderer = fs.readFileSync(path.join(__dirname, "..", "..", "src", "useLibrary.ts"), "utf8");
  assert.match(renderer, /reason\s*===\s*["']uac-cancelled["'][\s\S]*已取消管理员授权，游戏未启动/);
});
