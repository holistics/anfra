// What the app's page may ask the main process: the page has no Node. Both sides and the preload between
// them import these types.
import type { ThemeChoice } from '@/lib/theme';

/** A folder with an anfra project in it. */
export interface Project { name: string, dir: string }

/** A project opened before. `openedAt` is when it last was, in milliseconds, if the app knows. */
export interface RecentProject extends Project { openedAt?: number }

/** Each request the page can make: what it sends, and what it gets back. */
export interface Requests {
  /** The theme of the whole app. */
  'theme.set': { input: { choice: ThemeChoice }, answer: void };
}

export type RequestName = keyof Requests;

/** The bridge the preload puts on the page's window, as `anfraDesktop`. */
export interface Bridge {
  request<Name extends RequestName> (name: Name, ...input: Requests[Name]['input'] extends void ? [] : [Requests[Name]['input']]): Promise<Requests[Name]['answer']>;
}

/** The IPC channel of a request. The prefix keeps the page to the app's own. */
export const channelOf = (name: string): string => `anfra:${name}`;

declare global {
  interface Window { anfraDesktop: Bridge }
}
