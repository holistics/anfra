import { describe, expect, it } from 'vitest';
import type { Release } from './server';
import {
  cardOf, changesByKind, formatDate, spansOf, timeline,
} from './releaseNotes';

const release = (version: string, date: string, changes: Release['changes'] = []): Release => ({
  version, date, url: `https://github.com/holistics/anfra/releases/tag/v${version}`, changes, new: false, running: false,
});
// Newest first, as the server answers: two releases on one day.
const HISTORY = [
  release('0.24.0', '2026-12-02'),
  release('0.23.1', '2026-12-02'),
  release('0.23.0', '2026-11-20'),
  release('0.21.0', '2026-11-04'),
];

describe('cardOf', () => {
  const changelogUrl = 'https://github.com/holistics/anfra/releases';
  const latest = { version: '0.24.0', url: 'https://github.com/holistics/anfra/releases/tag/v0.24.0' };

  it('offers an update to run with the changelog, before what the last one brought', () => {
    expect(cardOf({ running: '0.21.0', latest, changelogUrl })).toEqual({
      kind: 'update', from: '0.21.0', to: '0.24.0', changelogUrl,
    });
    expect(cardOf({
      running: '0.23.0', latest, changelogUrl, updated: { from: '0.21.0', to: '0.23.0' },
    })?.kind).toBe('update');
  });

  it('says what an update brought while its notes are unread, and nothing otherwise', () => {
    expect(cardOf({ running: '0.24.0', changelogUrl, updated: { from: '0.21.0', to: '0.24.0' } }))
      .toEqual({ kind: 'updated', version: '0.24.0' });
    expect(cardOf({ running: '0.24.0', changelogUrl })).toBeUndefined();
  });
});

describe('timeline', () => {
  it('is days newest first, each holding its releases as rows', () => {
    expect(timeline(HISTORY).map((d) => [d.date, d.releases.map((r) => r.version)])).toEqual([
      ['2026-12-02', ['0.24.0', '0.23.1']],
      ['2026-11-20', ['0.23.0']],
      ['2026-11-04', ['0.21.0']],
    ]);
  });

  it('reads a date as the calendar day it names, in any time zone', () => {
    expect(formatDate('2026-12-02')).toBe('Dec 2, 2026');
    expect(formatDate('')).toBe('');
  });
});

describe('changesByKind', () => {
  it('groups the changes, breaking first, leaving out the kinds a release has none of', () => {
    const r = release('0.24.0', '2026-12-02', [
      { kind: 'fixed', text: 'a fix' },
      { kind: 'new', scope: 'cli', text: 'a feature' },
      { kind: 'breaking', text: 'a break' },
      { kind: 'new', text: 'another' },
    ]);
    expect(changesByKind(r).map((g) => [g.kind, g.changes.length])).toEqual([['breaking', 1], ['new', 2], ['fixed', 1]]);
  });
});

describe('spansOf', () => {
  it('sets inline code and https links apart from the text', () => {
    expect(spansOf('support `index` for [anfra show](https://anfra.ai/docs) now')).toEqual([
      { kind: 'text', text: 'support ' },
      { kind: 'code', text: 'index' },
      { kind: 'text', text: ' for ' },
      { kind: 'link', text: 'anfra show', href: 'https://anfra.ai/docs' },
      { kind: 'text', text: ' now' },
    ]);
  });

  it('keeps a link that is not https as its text, never as a link', () => {
    expect(spansOf('see [this](javascript:alert) or [that](http://example.com)')).toEqual([
      { kind: 'text', text: 'see ' },
      { kind: 'text', text: 'this' },
      { kind: 'text', text: ' or ' },
      { kind: 'text', text: 'that' },
    ]);
  });
});
