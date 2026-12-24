import { describe, expect, it } from 'vitest';
import type { CatalogEntry } from '@/lib/catalog';
import type { Tab } from '../bridge';
import {
  withDataApps, withLink, withoutLink, type Links, type Maker,
} from './linking';

const app = (label: string): CatalogEntry => ({ kind: 'app', path: `${label}.html`, label });
const on = (id: string, label: string): Tab => ({ id, path: `${label}.html`, label });
const chat = (id: string): Tab => ({ id, label: 'New Data App' });
const links = (tabs: Tab[], ...dataApps: CatalogEntry[]): Links => ({ tabs, activeTab: tabs[0].id, dataApps, unclaimed: [] });
const maker = (tab: string, { working = true, wrote = '' } = {}): Maker => ({ tab, working, wrote: (path) => path === wrote });

describe('withDataApps', () => {
  it('links a chat to the new Data App it told it wrote, with others at work too', () => {
    const next = withDataApps(links([chat('1'), chat('2')], app('a')), [app('a'), app('b')], [maker('1'), maker('2', { wrote: 'b.html' })]);
    expect(next.tabs).toEqual([chat('1'), on('2', 'b')]);
    expect(next.unclaimed).toEqual([]);
  });

  it('links the only chat at work that has none, when no chat told', () => {
    const before = links([chat('1'), chat('2'), on('3', 'a')], app('a'));
    const next = withDataApps(before, [app('a'), app('b')], [maker('1'), maker('2', { working: false }), maker('3')]);
    expect(next.tabs).toEqual([on('1', 'b'), chat('2'), on('3', 'a')]);
  });

  it('asks when several could have made it, until one says yes or all say no', () => {
    const next = withDataApps(links([chat('1'), chat('2')]), [app('a')], [maker('1'), maker('2')]);
    expect(next.tabs).toEqual([chat('1'), chat('2')]);
    expect(next.unclaimed).toEqual([{ path: 'a.html', label: 'a', tabs: ['1', '2'] }]);

    const claimed = withLink(next, '2', { path: 'a.html', label: 'a' });
    expect(claimed).toMatchObject({ tabs: [chat('1'), on('2', 'a')], unclaimed: [] });
    const once = withoutLink(next, '1', 'a.html');
    expect(once.unclaimed).toMatchObject([{ tabs: ['2'] }]);
    expect(withoutLink(once, '2', 'a.html').unclaimed).toEqual([]);
  });

  it('leaves alone what a chat makes besides its Data App, and what no chat made', () => {
    const before = links([on('1', 'a'), chat('2')], app('a'));
    expect(withDataApps(before, [app('a'), app('b')], [maker('1', { wrote: 'b.html' }), maker('2')]).tabs).toEqual(before.tabs);
    expect(withDataApps(before, [app('a'), app('b')], [maker('2', { working: false })]).tabs).toEqual(before.tabs);
  });

  it('follows a Data App that its chat renames, and keeps the chat of one that is deleted', () => {
    const before = links([on('1', 'a')], app('a'));
    expect(withDataApps(before, [app('b')], [maker('1')]).tabs).toEqual([on('1', 'b')]);
    expect(withDataApps(before, [], [maker('1')]).tabs).toEqual([on('1', 'a')]);
  });
});
