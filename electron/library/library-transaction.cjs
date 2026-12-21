/**
 * Commit a soft-delete in the recoverable order. The tombstone is written
 * first, so a later library-write failure leaves the complete game snapshot
 * available for recovery instead of permanently deleting it.
 */
function commitSoftDelete(result, { writeTrash, writeGames } = {}) {
  if (!result || typeof writeTrash !== "function" || typeof writeGames !== "function") {
    throw new TypeError("soft-delete commit requires a result and two writers");
  }
  writeTrash(result.trash);
  if (result.removed?.length) writeGames(result.games);
  return result;
}

module.exports = { commitSoftDelete };

