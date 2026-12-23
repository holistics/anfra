// The tab bar's changes: each answers the tabs as they are after it.
import { allApps, type CatalogEntry } from '@/lib/catalog';
import type { OpenTabs } from '../bridge';

/** With the Data App at `path` showing, in the tab it has, or in a new one, `id`, at the end. */
export function withDataApp ({ tabs }: OpenTabs, { path, label }: { path: string, label: string }, id: string): OpenTabs {
  const open = tabs.find((tab) => tab.path === path);
  return open ? { tabs, activeTab: open.id } : { tabs: [...tabs, { id, path, label }], activeTab: id };
}

/** With a new tab, `id`, at the end, for a Data App that a chat will make. */
export function withNewTab ({ tabs }: OpenTabs, id: string): OpenTabs {
  return { tabs: [...tabs, { id, label: 'New Data App' }], activeTab: id };
}

/** Without a tab. Closing the active one shows the tab that takes its place, else the one before it. */
export function withoutTab ({ tabs, activeTab }: OpenTabs, id: string): OpenTabs {
  const at = tabs.findIndex((tab) => tab.id === id);
  if (at < 0) return { tabs, activeTab };
  const left = tabs.toSpliced(at, 1);
  return { tabs: left, activeTab: activeTab === id ? (left[at] ?? left.at(-1))?.id : activeTab };
}

/** With the tab `step` places after the active one showing, round the ends. */
export function withTabAt ({ tabs, activeTab }: OpenTabs, step: 1 | -1): OpenTabs {
  const at = tabs.findIndex((tab) => tab.id === activeTab);
  return { tabs, activeTab: tabs.at((at + step) % tabs.length)?.id };
}

/** With each tab named as its Data App now is. A Data App that is gone keeps its tab and its name. */
export function withLabels ({ tabs, activeTab }: OpenTabs, dataApps: CatalogEntry[]): OpenTabs {
  const labels = new Map(allApps(dataApps).map((app) => [app.path, app.label]));
  return { tabs: tabs.map((tab) => ({ ...tab, label: (tab.path && labels.get(tab.path)) || tab.label })), activeTab };
}
