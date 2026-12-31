/** Error codes that say something about the snapshots themselves. Whoever asks for snapshots shows them in place, instead of having them announced. */
export const SNAPSHOT_TROUBLES = ['snapshotVersion', 'checksum'];

/**
 * What is the matter with the snapshots of a database, so that nothing can be done with them until it is put right. Null for any other error, such as one of the network.
 * error: of a request, or of a task, whose details are the task itself
 * → kind: 'newer' | 'migration' | 'unknown' (see `version` of a database) | 'access' (not allowed to read them) | 'damaged' (files are missing or damaged) ·
 *   found: the version of PostPock they are from · snapshot: { id, name, createdAt }, if it is known which one it is about ·
 *   report: what the service says about it, for whoever has to repair it. It is in English, and only meant to be copied
 */
export function snapshotTrouble(error) {
  if (!SNAPSHOT_TROUBLES.includes(error?.code)) return null;
  const details = error.details ?? {}, { version, snapshot, reason } = details.type ? details.data ?? {} : details;
  return { kind: version?.reason ?? reason ?? 'damaged', found: version?.found, snapshot, report: details.message ?? error.explanation };
}
