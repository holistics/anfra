import { describe, expect, it } from 'vitest';
import type { Release } from './server';
import {
  cardFor, changesByKind, compareVersions, formatDate, isRelease, newRange, spansOf, timeline, versionsIn,
} from './releaseNotes';

const release = (version: string, date: string, changes: Release['changes'] = []): Release => ({
  version, date, url: `https://github.com/holistics/anfra/releases/tag/v${version}`, changes,
});
// Newest first, as the server answers: two releases on one day.
const HISTORY = [
  release('0.24.0', '2026-12-02'),
  release('0.23.1', '2026-12-02'),
  release('0.23.0', '2026-11-20'),
  release('0.21.0', '2026-11-04'),
];

describe('compareVersions', () => {
  it('orders by number, a prerelease before its release, and ignores a build', () => {
    expect(compareVersions('0.10.0', '0.9.1')).toBeGreaterThan(0);
    expect(compareVersions('0.25.0-rc.2', '0.25.0')).toBeLessThan(0);
    expect(compareVersions('0.24.0', '0.25.0-rc.2+f4fb358')).toBeLessThan(0);
    expect(compareVersions('0.24.0+f4fb358', '0.24.0')).toBe(0);
    expect(compareVersions('dev', '0.1.0')).toBeLessThan(0);
  });

  it('orders the prereleases of one version as semver does', () => {
    expect(compareVersions('0.25.0-rc.2', '0.25.0-rc.1')).toBeGreaterThan(0);
    expect(compareVersions('0.25.0-rc.10', '0.25.0-rc.2')).toBeGreaterThan(0);
    expect(compareVersions('0.25.0-alpha', '0.25.0-alpha.1')).toBeLessThan(0);
    expect(compareVersions('0.25.0-alpha.1', '0.25.0-alpha.beta')).toBeLessThan(0);
    expect(compareVersions('0.25.0-beta', '0.25.0-alpha.1')).toBeGreaterThan(0);
    expect(compareVersions('0.25.0-rc.1+a', '0.25.0-rc.1+b')).toBe(0);
  });

  it("tells a release from a prerelease and a build from source", () => {
    expect(isRelease('0.24.0')).toBe(true);
    expect(isRelease('0.25.0-rc.2')).toBe(false);
    expect(isRelease('0.24.0+f4fb358')).toBe(false);
    expect(isRelease('dev')).toBe(false);
  });
});

describe('what is new', () => {
  it('is what an update would bring, while behind', () => {
    expect(newRange('0.21.0', '0.24.0', undefined)).toEqual({ after: '0.21.0', through: '0.24.0' });
    // Behind again after an update: the update still to run is the news.
    expect(newRange('0.23.0', '0.24.0', '0.21.0')).toEqual({ after: '0.23.0', through: '0.24.0' });
  });

  it('is what the update brought, after one', () => {
    expect(newRange('0.24.0', undefined, '0.21.0')).toEqual({ after: '0.21.0', through: '0.24.0' });
    expect(versionsIn({ after: '0.21.0', through: '0.24.0' }, HISTORY)).toEqual(['0.24.0', '0.23.1', '0.23.0']);
  });

  it('is nothing for a build that was never updated to, or a downgrade', () => {
    expect(newRange('0.24.0', undefined, undefined)).toBeUndefined();
    expect(newRange('0.25.0-rc.2+f4fb358', undefined, '0.24.0')).toBeUndefined();
    expect(newRange('0.23.0', undefined, '0.24.0')).toBeUndefined();
  });

  it('counts the version it names when the history is out of reach', () => {
    expect(versionsIn({ after: '0.21.0', through: '0.24.0' }, [])).toEqual(['0.24.0']);
  });
});

describe('cardFor', () => {
  it('offers the update while behind, read or not', () => {
    expect(cardFor('0.21.0', '0.24.0', { read: ['0.24.0', '0.23.1', '0.23.0'] }))
      .toEqual({ kind: 'update', from: '0.21.0', to: '0.24.0' });
  });

  it('says what an update brought until the version running is read, however many it brought', () => {
    const previous = '0.21.0';
    expect(cardFor('0.24.0', undefined, { previous, read: ['0.23.1'] })).toEqual({ kind: 'updated', version: '0.24.0' });
    expect(cardFor('0.24.0', undefined, { previous, read: ['0.24.0'] })).toBeUndefined();
    expect(cardFor('0.24.0', undefined, { read: [] })).toBeUndefined();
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
