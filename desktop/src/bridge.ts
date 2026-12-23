// What the app's page may ask the main process, and what the main process tells it: the page has no
// Node. Both sides and the preload between them import these types.
import type { CatalogEntry } from '@/lib/catalog';
import type { ThemeChoice } from '@/lib/theme';

/** A folder with an anfra project in it. */
export interface Project { name: string, dir: string }

/** What a window shows. */
export type WindowState =
  | { view: 'start', recent: Project[], problem?: string }
  /** The user hasn't said yet whether they trust the project. */
  | { view: 'trust', project: Project }
  | { view: 'starting', project: Project }
  /** The project's server didn't start, for the reason `problem`, or stopped. `log` is the end of what it wrote. */
  | { view: 'failed', project: Project, title: string, problem?: string, log: string }
  | { view: 'project', project: Project, dataApps: CatalogEntry[] } & OpenTabs;

/** A Data App open in the window. `path` is its file's, under the project's apps/. */
export interface Tab { id: string, path: string, label: string }

/** The window's tabs, in the tab bar's order. `activeTab` is the id of the one showing. */
export interface OpenTabs { tabs: Tab[], activeTab?: string }

/** An area of the page, in CSS pixels. */
export interface Area { x: number, y: number, width: number, height: number }

/** Each request the page can make: what it sends, and what it gets back. */
export interface Requests {
  'window.state': { input: void, answer: WindowState };
  /** Asks the user for a folder, and opens the project in it. */
  'project.choose': { input: void, answer: void };
  'project.open': { input: { dir: string }, answer: void };
  /** The user trusts the project the window asks about. */
  'project.trust': { input: void, answer: void };
  'project.retry': { input: void, answer: void };
  /** Back to the start screen. */
  'project.close': { input: void, answer: void };
  /** Goes to the Data App's tab, opening one if it has none. */
  'dataApp.open': { input: { path: string }, answer: void };
  /** Where the page leaves room for the active tab's Data App, which the main process draws over it. */
  'dataApp.place': { input: { area?: Area }, answer: void };
  'tab.show': { input: { id: string }, answer: void };
  'tab.close': { input: { id: string }, answer: void };
  /** The theme of the whole app, its Data Apps' pages included. */
  'theme.set': { input: { choice: ThemeChoice }, answer: void };
}

/** What the main process tells the page as it happens. */
export interface Events {
  'window.state': WindowState;
}

export type RequestName = keyof Requests;
export type EventName = keyof Events;

/** The bridge the preload puts on the page's window, as `anfraDesktop`. */
export interface Bridge {
  request<Name extends RequestName> (name: Name, ...input: Requests[Name]['input'] extends void ? [] : [Requests[Name]['input']]): Promise<Requests[Name]['answer']>;
  /** Calls `listen` with each event of the name, until the function it returns is called. */
  on<Name extends EventName> (name: Name, listen: (event: Events[Name]) => void): () => void;
}

/** The IPC channel of a request or an event. The prefix keeps the page to the app's own. */
export const channelOf = (name: string): string => `anfra:${name}`;

declare global {
  interface Window { anfraDesktop: Bridge }
}
