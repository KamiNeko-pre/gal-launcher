const { randomUUID } = require("node:crypto");

function text(value) { return String(value || "").trim(); }
function stableTitleCompare(left, right) {
  return text(left.title).localeCompare(text(right.title), "zh-Hans-CN", { numeric: true, sensitivity: "base" }) || String(left.id).localeCompare(String(right.id));
}
function validShelfIds(ids, shelves) {
  const known = new Set(shelves.map(shelf => shelf.id));
  return Array.from(new Set(Array.isArray(ids) ? ids.map(String).filter(known.has.bind(known)) : []));
}
function normalizeShelf(shelf, index) {
  const name = text(shelf?.name);
  if (!name) return null;
  return { id: text(shelf.id) || `shelf-${index}`, name, createdAt: text(shelf.createdAt) || new Date(0).toISOString() };
}
// Plan T02: v3 adds persistent per-collection browsing preferences. Older
// documents (bare arrays and v2 objects) stay readable and are upgraded here.
const CURRENT_VERSION = 3;
const COLLECTION_SORTS = new Set(["manual", "lastPlayed", "title", "added", "playTime", "releaseDate", "rating"]);
const COLLECTION_DIRECTIONS = new Set(["asc", "desc"]);
const ALL_KEY = "all";
const UNFILED_KEY = "unfiled";
function collectionKey(scope, bookshelfId) {
  if (scope === "shelf") return `shelf:${text(bookshelfId)}`;
  return scope === "unfiled" ? UNFILED_KEY : ALL_KEY;
}
function normalizePreference(value, knownIds) {
  const sort = COLLECTION_SORTS.has(value?.sort) ? value.sort : "lastPlayed";
  const direction = COLLECTION_DIRECTIONS.has(value?.direction) ? value.direction
    : (sort === "title" ? "asc" : "desc");
  const seen = new Set();
  const gameOrderIds = (Array.isArray(value?.gameOrderIds) ? value.gameOrderIds : [])
    .map(String)
    // Drop ids that are not in the collection, and drop duplicates: a stale or
    // repeated id would otherwise make reordering ambiguous.
    .filter(id => !knownIds || knownIds.has(id))
    .filter(id => (seen.has(id) ? false : (seen.add(id), true)));
  return { sort, direction, gameOrderIds };
}
function normalizeCollectionPreferences(source, games, bookshelves) {
  const shelfIds = new Set(bookshelves.map(shelf => shelf.id));
  const gameIds = new Set(games.map(game => String(game.id)));
  const allIds = new Set();
  for (const game of games) {
    if (!game.bookshelfIds.length) allIds.add(String(game.id));
    for (const id of game.bookshelfIds) allIds.add(String(game.id));
  }
  const source_ = source.collectionPreferences && typeof source.collectionPreferences === "object"
    ? source.collectionPreferences
    : {};
  const out = {};
  for (const key of [ALL_KEY, UNFILED_KEY, ...[...shelfIds].map(id => `shelf:${id}`)]) {
    const known = key === ALL_KEY
      ? allIds
      : key === UNFILED_KEY
        ? new Set(games.filter(game => !game.bookshelfIds.length).map(game => String(game.id)))
        : new Set(games.filter(game => game.bookshelfIds.includes(key.slice(6))).map(game => String(game.id)));
    out[key] = normalizePreference(source_[key], known);
  }
  // Preserve preferences for shelves that are still present; drop unknown keys so
  // deleting a shelf does not leave a dangling order.
  for (const key of Object.keys(source_)) {
    if (key !== ALL_KEY && key !== UNFILED_KEY) {
      const shelfId = String(key).startsWith("shelf:") ? String(key).slice(6) : "";
      if (shelfIds.has(shelfId)) continue;
    }
    if (key !== ALL_KEY && key !== UNFILED_KEY) delete out[key];
  }
  return out;
}
function normalizeLibraryDocument(value) {
  const source = Array.isArray(value) ? { games: value } : value && typeof value === "object" ? value : {};
  const usedNames = new Set();
  const bookshelves = (Array.isArray(source.bookshelves) ? source.bookshelves : [])
    .map(normalizeShelf).filter(Boolean).filter(shelf => {
      const key = shelf.name.toLocaleLowerCase();
      if (usedNames.has(key)) return false;
      usedNames.add(key); return true;
    });
  const games = (Array.isArray(source.games) ? source.games : []).map(game => ({ ...game, bookshelfIds: validShelfIds(game?.bookshelfIds, bookshelves) }));
  return {
    version: CURRENT_VERSION,
    revision: Number.isFinite(source.revision) && source.revision >= 0 ? Math.floor(source.revision) : 0,
    games,
    bookshelves,
    collectionPreferences: normalizeCollectionPreferences(source, games, bookshelves)
  };
}
function shelfNameConflict(document, name, exceptId = "") {
  return document.bookshelves.some(shelf => shelf.id !== exceptId && shelf.name.toLocaleLowerCase() === name.toLocaleLowerCase());
}
function createBookshelf(value, inputName, now = new Date().toISOString()) {
  const document = normalizeLibraryDocument(value);
  const name = text(inputName);
  if (!name) throw new Error("书架名称不能为空");
  if (shelfNameConflict(document, name)) throw new Error("已有同名书架");
  const bookshelf = { id: randomUUID(), name, createdAt: now };
  return { document: { ...document, bookshelves: [...document.bookshelves, bookshelf] }, bookshelf };
}
function renameBookshelf(value, bookshelfId, inputName) {
  const document = normalizeLibraryDocument(value);
  const name = text(inputName);
  if (!name) throw new Error("书架名称不能为空");
  if (!document.bookshelves.some(shelf => shelf.id === bookshelfId)) throw new Error("找不到书架");
  if (shelfNameConflict(document, name, bookshelfId)) throw new Error("已有同名书架");
  return { ...document, bookshelves: document.bookshelves.map(shelf => shelf.id === bookshelfId ? { ...shelf, name } : shelf) };
}
function setGameBookshelves(value, gameId, ids) {
  const document = normalizeLibraryDocument(value);
  if (!document.games.some(game => game.id === gameId)) throw new Error("找不到游戏");
  const bookshelfIds = validShelfIds(ids, document.bookshelves);
  return { ...document, games: document.games.map(game => game.id === gameId ? { ...game, bookshelfIds } : game) };
}
function deleteBookshelf(value, bookshelfId) {
  const document = normalizeLibraryDocument(value);
  const bookshelf = document.bookshelves.find(shelf => shelf.id === bookshelfId);
  if (!bookshelf) throw new Error("找不到书架");
  // Re-normalize so the deleted shelf's browsing preference is dropped with it.
  return {
    document: normalizeLibraryDocument({
      version: document.version,
      revision: document.revision,
      games: document.games.map(game => ({ ...game, bookshelfIds: game.bookshelfIds.filter(id => id !== bookshelfId) })),
      bookshelves: document.bookshelves.filter(shelf => shelf.id !== bookshelfId),
      collectionPreferences: document.collectionPreferences
    }),
    bookshelf
  };
}
function gameMatches(game, options) {
  const needle = text(options.query).toLocaleLowerCase();
  if (options.status && options.status !== "全部" && game.status !== options.status) return false;
  if (options.tag && !(game.tags || []).includes(options.tag)) return false;
  if (!needle) return true;
  return [game.title, game.originalTitle, game.developer, ...(game.tags || [])].some(value => text(value).toLocaleLowerCase().includes(needle));
}
function dateValue(value) { const numeric = Date.parse(value || ""); return Number.isFinite(numeric) ? numeric : null; }
function compareGames(sort) {
  return (left, right) => {
    const leftMissing = value => value === null || value === undefined || value === 0;
    let result = 0;
    if (sort === "lastPlayed") result = (dateValue(right.lastPlayedAt) || -Infinity) - (dateValue(left.lastPlayedAt) || -Infinity);
    else if (sort === "added") result = (dateValue(right.createdAt) || -Infinity) - (dateValue(left.createdAt) || -Infinity);
    else if (sort === "playTime") result = Number(right.totalPlaySeconds || 0) - Number(left.totalPlaySeconds || 0);
    else if (sort === "releaseDate") result = (dateValue(right.releaseDate) || -Infinity) - (dateValue(left.releaseDate) || -Infinity);
    else if (sort === "rating") result = Number(right.rating || 0) - Number(left.rating || 0);
    if (sort !== "title" && leftMissing(sort === "lastPlayed" ? dateValue(left.lastPlayedAt) : sort === "added" ? dateValue(left.createdAt) : sort === "releaseDate" ? dateValue(left.releaseDate) : sort === "playTime" ? left.totalPlaySeconds : left.rating) !== leftMissing(sort === "lastPlayed" ? dateValue(right.lastPlayedAt) : sort === "added" ? dateValue(right.createdAt) : sort === "releaseDate" ? dateValue(right.releaseDate) : sort === "playTime" ? right.totalPlaySeconds : right.rating)) return leftMissing(sort === "lastPlayed" ? dateValue(left.lastPlayedAt) : sort === "added" ? dateValue(left.createdAt) : sort === "releaseDate" ? dateValue(left.releaseDate) : sort === "playTime" ? left.totalPlaySeconds : left.rating) ? 1 : -1;
    return result || stableTitleCompare(left, right);
  };
}
function queryBookshelfGames(value, options = {}) {
  const document = normalizeLibraryDocument(value);
  const scope = options.scope || "all";
  return document.games.filter(game => {
    if (scope === "shelf" && !game.bookshelfIds.includes(options.bookshelfId)) return false;
    if (scope === "unfiled" && game.bookshelfIds.length) return false;
    return gameMatches(game, options);
  }).slice().sort(compareGames(options.sort || "lastPlayed"));
}

// Plan T02 / ORD-04: a new member joins the end of its collection, a removed
// member drops only that collection's slot, and a deleted shelf drops its
// preference without touching the games.
function applyCollectionOrder(document, key, orderedIds) {
  const preferences = document.collectionPreferences || {};
  const current = preferences[key] || { sort: "lastPlayed", direction: "desc", gameOrderIds: [] };
  const known = new Set(orderedIds.map(String));
  const gameOrderIds = current.gameOrderIds.filter(id => known.has(String(id)));
  for (const id of orderedIds) {
    if (!gameOrderIds.includes(String(id))) gameOrderIds.push(String(id));
  }
  return { ...document, collectionPreferences: { ...preferences, [key]: { ...current, gameOrderIds } } };
}

module.exports = {
  normalizeLibraryDocument,
  createBookshelf,
  renameBookshelf,
  setGameBookshelves,
  deleteBookshelf,
  queryBookshelfGames,
  collectionKey,
  applyCollectionOrder,
  CURRENT_VERSION,
  COLLECTION_SORTS
};
