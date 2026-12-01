/**
 * The reader's picks of fields to break a change down by, by dataset, which the host half keeps in
 * the host page's storage, since a Data App's frame has none (`anomalies.picks`).
 */

/** Where the reader's picks of fields are kept, by dataset, in the host page's storage. */
const PICKS = 'anfra-anomalies-fields:';

/** The most fields a reader's picks keep. */
export const MAX_PICKS = 50;

/** The fields last picked to break down a chart of `dataset` by; none when they were never picked or can't be read. */
export function loadPicks (win: Window | null | undefined, dataset: string): string[] {
  if (!win) return [];
  try {
    const raw: unknown = JSON.parse(win.localStorage.getItem(PICKS + dataset) ?? '[]');
    return Array.isArray(raw) ? raw.filter((id): id is string => typeof id === 'string').slice(0, MAX_PICKS) : [];
  } catch {
    return [];
  }
}

/** Keep the fields picked for `dataset`, where the host can keep them. */
export function savePicks (win: Window | null | undefined, dataset: string, fields: readonly string[]): void {
  if (!win) return;
  try {
    win.localStorage.setItem(PICKS + dataset, JSON.stringify(fields));
  } catch { /* storage full or refused: the picks last this session only */ }
}
