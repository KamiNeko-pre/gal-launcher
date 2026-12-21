/**
 * Plan T02 / 5.1: the document carries a monotonic `revision` so a stale render
 * snapshot cannot silently roll back a newer write. Every main-process commit
 * bumps it, and a save that arrives with an older revision is merged rather than
 * applied wholesale.
 *
 * This is deliberately a pure function: the repository owns the file, this owns
 * the rule.
 */

function normalizeRevision(value) {
  return Number.isFinite(value) && value >= 0 ? Math.floor(value) : 0;
}

/**
 * Stamps the next revision onto a document that is about to be written.
 */
function withNextRevision(document) {
  const base = document && typeof document === "object" ? document : {};
  return { ...base, revision: normalizeRevision(base.revision) + 1 };
}

/**
 * Folds a new main-process state into an incoming renderer snapshot.
 *
 * The renderer owns display state (cover choices, shelf membership, notes); the
 * main process owns authoritative play state. Rather than rejecting a stale
 * document outright -- which would lose the user's edits -- play state is taken
 * from the stored document and everything else from the incoming one.
 */
function mergeIntoRevision(incoming, stored) {
  // The revision continues from what is on disk, not from whatever the renderer
  // happens to be holding, so a stale save can never move it backwards.
  const base = incoming && typeof incoming === "object" ? incoming : {};
  const next = {
    ...base,
    revision: Math.max(
      normalizeRevision(base.revision),
      normalizeRevision(stored?.revision)
    ) + 1
  };
  const storedGames = Array.isArray(stored?.games) ? stored.games : [];
  const storedById = new Map(storedGames.filter(game => game?.id).map(game => [game.id, game]));

  next.games = (Array.isArray(next.games) ? next.games : []).map(game => {
    const authoritative = storedById.get(game?.id);
    if (!authoritative) return game;
    return {
      ...authoritative,
      ...game,
      // Never let a stale render snapshot resurrect or extend play state.
      playCount: authoritative.playCount ?? 0,
      totalPlaySeconds: authoritative.totalPlaySeconds ?? 0,
      sessions: Array.isArray(authoritative.sessions) ? authoritative.sessions : [],
      lastPlayedAt: authoritative.lastPlayedAt ?? null,
      currentSessionId: authoritative.currentSessionId ?? null,
      currentSessionStartedAt: authoritative.currentSessionStartedAt ?? null,
      playTimeAdjustmentSeconds: authoritative.playTimeAdjustmentSeconds ?? 0,
      playTimeAdjustmentUpdatedAt: authoritative.playTimeAdjustmentUpdatedAt
    };
  });
  return next;
}

/**
 * Collection preferences are main-process data. A renderer save that does not
 * carry them must not wipe what is already stored.
 */
function preserveCollectionPreferences(next, stored) {
  const storedPreferences = stored?.collectionPreferences;
  if (!storedPreferences || typeof storedPreferences !== "object") return next;
  if (next.collectionPreferences && Object.keys(next.collectionPreferences).length) return next;
  return { ...next, collectionPreferences: storedPreferences };
}

module.exports = {
  mergeIntoRevision,
  normalizeRevision,
  preserveCollectionPreferences,
  withNextRevision
};
