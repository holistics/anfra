import type { ChangeKind, Reading, Release, ReleaseChange } from './server';

// Breaking first: it is what a reader has to act on before updating.
export const KINDS: ChangeKind[] = ['breaking', 'new', 'improved', 'fixed', 'security', 'other'];

export const KIND_LABEL: Record<ChangeKind, string> = {
  breaking: 'Breaking',
  new: 'New',
  improved: 'Improved',
  fixed: 'Fixed',
  security: 'Security',
  other: 'Other',
};

export const CHANGELOG_URL = 'https://github.com/holistics/anfra/releases';

/** A release's version as the reader sees it: v0.24.0. A local build's ("dev") reads as itself. */
export const versionLabel = (version: string): string => (/^\d/.test(version) ? `v${version}` : version);

/** `pre` holds a prerelease's dot-separated identifiers, none for a release. */
function parts (version: string): { core: number[], pre: string[] } | undefined {
  const m = /^v?(\d+)\.(\d+)\.(\d+)(?:-([^+]*))?(?:\+.*)?$/.exec(version);
  if (!m) return undefined;
  return { core: [Number(m[1]), Number(m[2]), Number(m[3])], pre: m[4] === undefined ? [] : m[4].split('.') };
}

const NUMERIC = /^\d+$/;

// Semver's order, as the server's: numbers by value and before words, words by ASCII, and a list
// after its own prefix.
function comparePrereleases (a: string[], b: string[]): number {
  if (!a.length || !b.length) return b.length - a.length;
  for (let i = 0; i < Math.min(a.length, b.length); i++) {
    if (a[i] === b[i]) continue;
    const an = NUMERIC.test(a[i]);
    const bn = NUMERIC.test(b[i]);
    if (an && bn) return Number(a[i]) - Number(b[i]);
    if (an !== bn) return an ? -1 : 1;
    return a[i] < b[i] ? -1 : 1;
  }
  return a.length - b.length;
}

/**
 * Orders two versions: below 0, a is older. A prerelease comes before its release, and a build's
 * metadata counts for nothing; a version that doesn't parse is older than any that does.
 */
export function compareVersions (a: string, b: string): number {
  const pa = parts(a);
  const pb = parts(b);
  if (!pa || !pb) return (pa ? 1 : 0) - (pb ? 1 : 0);
  for (let i = 0; i < 3; i++) if (pa.core[i] !== pb.core[i]) return pa.core[i] - pb.core[i];
  return comparePrereleases(pa.pre, pb.pre);
}

/** Whether a version is a release's, never a prerelease's or a build from source's. */
export const isRelease = (version: string): boolean => {
  const p = parts(version);
  return !!p && !p.pre.length && !version.includes('+');
};

/** The releases after one version, up to and including another. */
export interface Range { after: string, through: string }

export const inRange = (version: string, range: Range): boolean =>
  compareVersions(version, range.after) > 0 && compareVersions(version, range.through) <= 0;

/**
 * What is new to the reader: while behind, the releases the update would bring; after an update,
 * those newer than the version serve ran before. Nothing, otherwise. A prerelease or a build from
 * source was never updated to, whatever another anfra on this install ran before.
 */
export function newRange (running: string, latest: string | undefined, previous: string | undefined): Range | undefined {
  if (latest && compareVersions(latest, running) > 0) return { after: running, through: latest };
  if (previous && isRelease(running) && compareVersions(previous, running) < 0) return { after: previous, through: running };
  return undefined;
}

/**
 * The versions a range holds: from the history when it has loaded, else the one version the range
 * names, so the card can still decide before GitHub answers, or when it can't.
 */
export function versionsIn (range: Range, history: Release[]): string[] {
  const listed = history.filter((r) => inRange(r.version, range)).map((r) => r.version);
  return listed.length ? listed : [range.through];
}

/** The newest release at or before the version running: what a reader with nothing new runs. */
export const runningRelease = (running: string, history: Release[]): Release | undefined =>
  history.find((r) => compareVersions(r.version, running) <= 0);

export type Card =
  | { kind: 'update', from: string, to: string }
  | { kind: 'updated', version: string };

/**
 * The one card over the sidebar's foot. Behind, it stays while there is an update to run, read or
 * not. After an update, it stays until the version now running is read: the notes open on it, so
 * reading them takes the card away, while the older releases the update brought keep their dots.
 */
export function cardFor (running: string, latest: string | undefined, reading: Reading): Card | undefined {
  const range = newRange(running, latest, reading.previous);
  if (!range) return undefined;
  if (range.after === running) return { kind: 'update', from: running, to: range.through };
  return reading.read.includes(running) ? undefined : { kind: 'updated', version: running };
}

/** What a dismissed card is remembered by for the session: a new one, for a newer version, shows. */
export const cardKey = (card: Card): string => (card.kind === 'update' ? `update:${card.to}` : `updated:${card.version}`);

export function changesByKind (release: Release): { kind: ChangeKind, changes: ReleaseChange[] }[] {
  return KINDS
    .map((kind) => ({ kind, changes: release.changes.filter((c) => c.kind === kind) }))
    .filter((group) => group.changes.length > 0);
}

export function timeline (releases: Release[]): { date: string, releases: Release[] }[] {
  const days: { date: string, releases: Release[] }[] = [];
  for (const release of releases) {
    const date = release.date ?? '';
    const day = days.find((d) => d.date === date);
    if (day) day.releases.push(release);
    else days.push({ date, releases: [release] });
  }
  return days.sort((a, b) => b.date.localeCompare(a.date));
}

// In UTC: an ISO date is a calendar day, and a local time zone would move it.
export const formatDate = (iso: string): string => (iso
  ? new Date(`${iso}T00:00:00Z`).toLocaleDateString('en-US', {
    month: 'short', day: 'numeric', year: 'numeric', timeZone: 'UTC',
  })
  : '');

export type Span = { kind: 'text', text: string } | { kind: 'code', text: string } | { kind: 'link', text: string, href: string };

/**
 * A change's text as spans: its inline code and links apart, everything else as text. Rendered as
 * nodes rather than HTML, since the notes come from GitHub; a link that isn't https stays text.
 */
export function spansOf (text: string): Span[] {
  const spans: Span[] = [];
  const pattern = /`([^`]+)`|\[([^\]]+)\]\(([^)\s]+)\)/g;
  let at = 0;
  for (const m of text.matchAll(pattern)) {
    if (m.index > at) spans.push({ kind: 'text', text: text.slice(at, m.index) });
    if (m[1] !== undefined) spans.push({ kind: 'code', text: m[1] });
    else if (m[3].startsWith('https://')) spans.push({ kind: 'link', text: m[2], href: m[3] });
    else spans.push({ kind: 'text', text: m[2] });
    at = m.index + m[0].length;
  }
  if (at < text.length) spans.push({ kind: 'text', text: text.slice(at) });
  return spans;
}
