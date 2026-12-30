import type {
  ChangeKind, Release, ReleaseChange, ReleaseStatus,
} from './server';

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

export type Card =
  | { kind: 'update', from: string, to: string, changelogUrl: string }
  | { kind: 'updated', version: string };

/**
 * The one card over the sidebar's foot. An update to run comes first: its card links to the
 * changelog, since no release shows its notes before it's installed. After an update, the card stays
 * until its notes are read.
 */
export function cardOf (status: ReleaseStatus): Card | undefined {
  if (status.latest) return { kind: 'update', from: status.running, to: status.latest.version, changelogUrl: status.changelogUrl };
  if (status.updated) return { kind: 'updated', version: status.updated.to };
  return undefined;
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
