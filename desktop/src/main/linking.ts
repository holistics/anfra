// Which chat made a new Data App. A chat that has none yet is linked to the first one it makes, and one whose
// Data App was renamed to the one that took its place.
import { allApps, type CatalogEntry } from '@/lib/catalog';
import type { OpenTabs, Tab, UnclaimedDataApp } from '../bridge';
import { withLabels } from './tabs';

/** The project's Data Apps, the tabs on them, and the new ones that no chat is linked to yet. */
export interface Links extends OpenTabs { dataApps: CatalogEntry[], unclaimed: UnclaimedDataApp[] }

/** What a tab's chat tells about a new Data App. */
export interface Maker {
  tab: string;
  /** Whether its agent works, or did just before. */
  working: boolean;
  /** Whether its agent told that it wrote the Data App at `path`. */
  wrote (path: string): boolean;
}

/**
 * With the project's Data Apps as they are now. Each new one goes to the chat that told it wrote it, else to
 * the only chat without a Data App that is working. When there are several, the user is asked.
 */
export function withDataApps ({ dataApps: before, unclaimed, ...open }: Links, dataApps: CatalogEntry[], makers: Maker[]): Links {
  const known = new Set(allApps(before).map(({ path }) => path));
  const now = new Map(allApps(dataApps).map((dataApp) => [dataApp.path, dataApp]));
  let links: Links = {
    ...withLabels(open, dataApps),
    dataApps,
    unclaimed: unclaimed.flatMap((asked) => {
      const dataApp = now.get(asked.path);
      return dataApp ? [{ ...asked, label: dataApp.label }] : [];
    }),
  };
  for (const { path, label } of now.values()) {
    if (known.has(path) || links.tabs.some((tab) => tab.path === path)) continue;
    const writers = makers.filter((maker) => maker.wrote(path));
    const tabs = (writers.length ? writers : makers.filter(({ working }) => working))
      .map(({ tab }) => tab)
      .filter((id) => hasNoDataApp(links.tabs.find((tab) => tab.id === id), now));
    if (tabs.length === 1) links = withLink(links, tabs[0], { path, label });
    else if (tabs.length) links = { ...links, unclaimed: [...links.unclaimed, { path, label, tabs }] };
  }
  return links;
}

const hasNoDataApp = (tab: Tab | undefined, now: Map<string, unknown>): boolean => tab !== undefined && (!tab.path || !now.has(tab.path));

/** With the tab showing the Data App its chat made. The user isn't asked about either any more. */
export function withLink ({ tabs, unclaimed, ...rest }: Links, id: string, { path, label }: { path: string, label: string }): Links {
  return {
    ...rest,
    tabs: tabs.map((tab) => (tab.id === id ? { id, path, label } : tab)),
    unclaimed: unclaimed.filter((asked) => asked.path !== path).flatMap((asked) => withoutMaker(asked, id)),
  };
}

/** With the user's answer that the tab's chat didn't make the Data App. */
export function withoutLink (links: Links, id: string, path: string): Links {
  return { ...links, unclaimed: links.unclaimed.flatMap((asked) => (asked.path === path ? withoutMaker(asked, id) : [asked])) };
}

function withoutMaker (asked: UnclaimedDataApp, id: string): UnclaimedDataApp[] {
  const tabs = asked.tabs.filter((tab) => tab !== id);
  return tabs.length ? [{ ...asked, tabs }] : [];
}
