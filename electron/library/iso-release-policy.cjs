function isoReleaseBlockReason(leaseId, activeSessions, uncertainLeaseIds) {
  if (uncertainLeaseIds.has(leaseId)) return 'launch-unconfirmed';
  if ([...activeSessions].some(session => session.isoLeaseId === leaseId && !session.completion)) return 'game-running';
  return null;
}
module.exports = { isoReleaseBlockReason };
