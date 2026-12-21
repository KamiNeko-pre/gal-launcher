import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import ts from "typescript";
import { fileURLToPath } from "node:url";
import { createRequire } from "node:module";

// Plan T14 acceptance: PROVIDER-01..03. Sources are per-capability, and
// turning one off must not silently take the others with it.

function load() {
  const source = fs.readFileSync(fileURLToPath(new URL("./provider-settings.ts", import.meta.url)), "utf8");
  const js = ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 }
  }).outputText;
  const module = { exports: {} };
  new Function("exports", "module", "require", js)(module.exports, module, createRequire(fileURLToPath(new URL("./provider-settings.ts", import.meta.url))));
  return module.exports;
}

const withSources = (overrides = {}) => {
  const { DEFAULT_PROVIDERS, defaultProviderSettings } = load();
  const providers = DEFAULT_PROVIDERS.map((p) => ({ ...p, ...(overrides[p.id] || {}) }));
  return { settings: defaultProviderSettings(), providers };
};

// PROVIDER-01: a disabled source is skipped, the rest keep working.
test("disabling one source leaves the others searching", () => {
  const { activeProvidersFor } = load();
  const { settings, providers } = withSources();
  assert.equal(activeProvidersFor(settings, providers).length, 4);
  settings.disabled = ["bangumi"];
  const active = activeProvidersFor(settings, providers).map(p => p.id);
  assert.ok(!active.includes("bangumi"));
  assert.ok(active.includes("vndb") && active.includes("steam"));
});

// PROVIDER-01: "无重复请求" -- a source appears once, never twice.
test("the active list has no duplicates and keeps a stable order", () => {
  const { activeProvidersFor } = load();
  const { settings, providers } = withSources();
  settings.disabled = ["steam", "steam", "community"];
  const first = activeProvidersFor(settings, providers).map(p => p.id);
  const second = activeProvidersFor(settings, providers).map(p => p.id);
  assert.deepEqual(first, second, "repeated calls must not reshuffle");
  assert.equal(new Set(first).size, first.length, "no source may appear twice");
});

// PROVIDER-02: capabilities are independent. This is the exact case the plan
// calls out -- turning off the rating source must not kill basic search.
test("turning off ratings on one source does not disable its basic metadata", () => {
  const { canProviderServe } = load();
  const { settings, providers } = withSources();
  const bangumi = providers.find(p => p.id === "bangumi");
  settings.capabilityOff.bangumi = ["rating"];
  assert.equal(canProviderServe(settings, bangumi, "rating"), false);
  assert.equal(canProviderServe(settings, bangumi, "basic"), true);
  assert.equal(canProviderServe(settings, bangumi, "image"), true);
});

test("a source that cannot do a capability never claims it", () => {
  const { canProviderServe } = load();
  const { settings, providers } = withSources();
  const steam = providers.find(p => p.id === "steam");
  // Steam has no rating capability, so asking is simply false rather than an
  // error, and the queue must not be sent there for ratings.
  assert.equal(canProviderServe(settings, steam, "rating"), false);
  assert.equal(canProviderServe(settings, steam, "basic"), false);
});

test("disabling the whole source still wins over a capability switch", () => {
  const { canProviderServe } = load();
  const { settings, providers } = withSources();
  const vndb = providers.find(p => p.id === "vndb");
  settings.disabled = ["vndb"];
  for (const capability of ["basic", "translation", "image"]) {
    assert.equal(canProviderServe(settings, vndb, capability), false, capability);
  }
});

// PROVIDER-01: with everything off, the plan requires a clear blocked state
// rather than an empty result that reads as "no match".
test("turning every source off reports a blocked reason instead of empty results", () => {
  const { providerSearchPlan } = load();
  const { settings, providers } = withSources();
  assert.equal(providerSearchPlan(settings, providers).blocked, false);
  settings.disabled = providers.map(p => p.id);
  const plan = providerSearchPlan(settings, providers);
  assert.equal(plan.blocked, true);
  assert.match(plan.reason, /所有资料源都已关闭/);
  assert.match(plan.reason, /基础资料/, "the reason must name the capability");
});

// Turning off only the rating capability on every source blocks ratings but
// leaves basic search working.
test("closing ratings everywhere blocks ratings without blocking basic search", () => {
  const { providerSearchPlan } = load();
  const { settings, providers } = withSources();
  for (const provider of providers) {
    if (provider.capabilities.includes("rating")) settings.capabilityOff[provider.id] = ["rating"];
  }
  assert.equal(providerSearchPlan(settings, providers, "rating").blocked, true);
  assert.equal(providerSearchPlan(settings, providers, "basic").blocked, false);
});

test("priority orders the sources and defaults to the built-in order", () => {
  const { activeProvidersFor } = load();
  const { settings, providers } = withSources();
  assert.deepEqual(activeProvidersFor(settings, providers).map(p => p.id), ["vndb", "community", "bangumi", "steam"]);
  settings.priority.community = -1;
  assert.equal(activeProvidersFor(settings, providers)[0].id, "community");
  // A tie must not depend on object key order.
  settings.priority = { steam: 0, vndb: 0 };
  const tied = activeProvidersFor(settings, providers).map(p => p.id);
  assert.deepEqual(tied.slice(0, 2), ["steam", "vndb"]);
});

// Settings come off disk, so anything unreadable has to degrade safely.
test("unreadable settings fall back to every source enabled", () => {
  const { normalizeProviderSettings } = load();
  assert.deepEqual(normalizeProviderSettings(null).disabled, []);
  assert.deepEqual(normalizeProviderSettings("nonsense").disabled, []);
  assert.deepEqual(normalizeProviderSettings(42).priority, {});
});

test("unknown providers and capabilities are dropped on load", () => {
  const { normalizeProviderSettings } = load();
  const settings = normalizeProviderSettings({
    disabled: ["vndb", "not-a-real-source", 7],
    priority: { vndb: "first", nope: 1 },
    capabilityOff: { vndb: ["rating", "not-a-capability"], nope: ["basic"] }
  });
  assert.deepEqual(settings.disabled, ["vndb"]);
  assert.deepEqual(settings.priority, {}, "a non-numeric rank is discarded");
  assert.deepEqual(settings.capabilityOff.vndb, ["rating"]);
  assert.equal(settings.capabilityOff.nope, undefined);
});

// PROVIDER-02/03 wiring. Settings that exist but are never consulted, or a UI
// that offers a checkbox nothing reads, are the same dead end as a missing
// feature.
test("the controller exposes per-source and per-capability controls", () => {
  const library = fs.readFileSync(fileURLToPath(new URL("../useLibrary.ts", import.meta.url)), "utf8");
  assert.ok(library.includes("toggleProvider"), "a source must be switchable");
  assert.ok(library.includes("toggleProviderCapability"), "a single capability must be switchable");
  assert.ok(library.includes("canProviderServe"), "the UI must be able to ask about one capability");
  // PROVIDER-01: the source list must be filtered before a request goes out.
  assert.ok(library.includes("activeProvidersFor(providerSettings, DEFAULT_PROVIDERS, capability)"));
  // PROVIDER-01: nothing enabled has to be a visible blocked state.
  assert.ok(library.includes("providerSearchPlan"));
  // Machine preference, so it must not be written into the library document.
  assert.ok(library.includes("getProviderSettings"), "provider preferences load from the main process");
  assert.ok(library.includes("setProviderSettings"), "provider preferences save through the main process");
});

test("the settings dialog shows every source with its capabilities", () => {
  const main = fs.readFileSync(fileURLToPath(new URL("../main.tsx", import.meta.url)), "utf8");
  assert.ok(main.includes("lib.metadataProviders.map"), "every source must be listed");
  assert.ok(main.includes("lib.toggleProvider"), "the source switch must be wired");
  assert.ok(main.includes("lib.toggleProviderCapability"), "the capability switch must be wired");
  assert.ok(main.includes("lib.setProviderPriority"), "provider priority must be editable");
  assert.ok(main.includes("lib.canProviderServe"), "capability state must be read from the shared rule");
  // PROVIDER-01: with nothing enabled the user has to be told, not left with
  // a spinner.
  assert.ok(main.includes("lib.providerSearchPlan().blocked"), "the blocked state must be surfaced");
  assert.ok(main.includes("所有基础资料源都已关闭"), "the message must say what to do");
  // PROVIDER-02: a capability the source cannot do must not look clickable.
  assert.ok(main.includes("unavailable"), "an unavailable capability must be marked");
});

test("closing the rating capability on every source still leaves basic search", () => {
  const { providerSearchPlan } = load();
  const { settings, providers } = withSources();
  for (const provider of providers) {
    if (provider.capabilities.includes("rating")) settings.capabilityOff[provider.id] = ["rating"];
  }
  const ratings = providerSearchPlan(settings, providers, "rating");
  const basic = providerSearchPlan(settings, providers, "basic");
  assert.equal(ratings.blocked, true);
  assert.match(ratings.reason, /评分/);
  assert.equal(basic.blocked, false);
  assert.ok(basic.providers.length >= 2, "several sources still supply basic metadata");
});

test("no provider list at all is reported rather than crashing", () => {
  const { providerSearchPlan } = load();
  const { settings } = withSources();
  const plan = providerSearchPlan(settings, []);
  assert.equal(plan.blocked, true);
  assert.match(plan.reason, /没有可用的资料源/);
});
