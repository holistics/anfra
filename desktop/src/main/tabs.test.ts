import { describe, expect, it } from 'vitest';
import type { OpenTabs } from '../bridge';
import {
  withDataApp, withLabels, withoutTab, withTabAt,
} from './tabs';

const tab = (id: string) => ({ id, path: `${id}.html`, label: id });
const open = (activeTab?: string): OpenTabs => ({ tabs: [tab('a'), tab('b'), tab('c')], activeTab });

describe('the tabs', () => {
  it('open a Data App once, and go to its tab after that', () => {
    const opened = withDataApp({ tabs: [] }, { path: 'a.html', label: 'a' }, 'a');
    expect(opened).toEqual({ tabs: [tab('a')], activeTab: 'a' });
    expect(withDataApp(open('c'), { path: 'a.html', label: 'a' }, 'new')).toEqual(open('a'));
  });

  it('show the next tab when the active one closes, or the one before it at the end', () => {
    expect(withoutTab(open('b'), 'b').activeTab).toBe('c');
    expect(withoutTab(open('c'), 'c').activeTab).toBe('b');
    expect(withoutTab(open('c'), 'a').activeTab).toBe('c');
    expect(withoutTab({ tabs: [tab('a')], activeTab: 'a' }, 'a')).toEqual({ tabs: [], activeTab: undefined });
  });

  it('go round the ends', () => {
    expect(withTabAt(open('c'), 1).activeTab).toBe('a');
    expect(withTabAt(open('a'), -1).activeTab).toBe('c');
    expect(withTabAt({ tabs: [] }, 1).activeTab).toBeUndefined();
  });

  it('take a Data App\'s new name, and keep the name of one that is gone', () => {
    const { tabs } = withLabels(open('a'), [{ kind: 'app', path: 'a.html', label: 'Sales' }]);
    expect(tabs.map(({ label }) => label)).toEqual(['Sales', 'b', 'c']);
  });
});
