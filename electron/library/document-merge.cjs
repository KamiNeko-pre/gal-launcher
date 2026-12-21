const { normalizeLibraryDocument } = require("./bookshelves.cjs");

function timestamp(value) {
  const parsed = Date.parse(value || "");
  return Number.isFinite(parsed) ? parsed : null;
}

function chooseLatestGame(incoming, persisted, mergePlayState) {
  const incomingAt = timestamp(incoming?.updatedAt);
  const persistedAt = timestamp(persisted?.updatedAt);
  const chosen = persistedAt !== null && (incomingAt === null || incomingAt < persistedAt)
    ? persisted
    : incoming;
  const merged = typeof mergePlayState === "function"
    ? mergePlayState([chosen], [persisted])[0]
    : {
      ...persisted,
      ...chosen,
      playCount: persisted.playCount ?? chosen.playCount,
      totalPlaySeconds: persisted.totalPlaySeconds ?? chosen.totalPlaySeconds,
      currentSessionId: persisted.currentSessionId ?? null,
      currentSessionStartedAt: persisted.currentSessionStartedAt ?? null,
      sessions: Array.isArray(persisted.sessions) ? persisted.sessions : (Array.isArray(chosen.sessions) ? chosen.sessions : []),
      lastPlayedAt: persisted.lastPlayedAt ?? chosen.lastPlayedAt ?? null
    };
  return merged;
}

/**
 * Merge a renderer snapshot into the current main-process document.
 *
 * Renderer saves are debounced and may arrive after another main-process
 * writer (metadata enrichment, removal, or restore). Newer per-game records
 * win, missing persisted records are retained, and tombstoned IDs cannot be
 * resurrected by an old snapshot.
 */
function mergeLibraryDocumentForSave(incomingValue, persistedValue, { tombstonedIds = [], mergePlayState } = {}) {
  const persisted = normalizeLibraryDocument(persistedValue);
  const incoming = normalizeLibraryDocument({
    ...incomingValue,
    collectionPreferences: Object.hasOwn(incomingValue || {}, 'collectionPreferences')
      ? incomingValue.collectionPreferences : persisted.collectionPreferences
  });
  const tombstones = new Set([...tombstonedIds].map(value => String(value)));
  const incomingById = new Map(incoming.games.filter(game => game?.id).map(game => [String(game.id), game]));
  const persistedById = new Map(persisted.games.filter(game => game?.id).map(game => [String(game.id), game]));
  const games = [];
  const seen = new Set();

  for (const game of persisted.games) {
    const id = String(game?.id || "");
    if (!id || seen.has(id)) continue;
    seen.add(id);
    const candidate = incomingById.get(id);
    games.push(candidate ? chooseLatestGame(candidate, game, mergePlayState) : game);
  }

  for (const game of incoming.games) {
    const id = String(game?.id || "");
    if (!id || seen.has(id) || tombstones.has(id)) continue;
    seen.add(id);
    games.push(game);
  }

  return { ...incoming, games };
}

module.exports = { mergeLibraryDocumentForSave };
