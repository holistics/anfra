// What the app's page may ask the main process, and nothing else: the page has no Node. Both sides
// and the preload between them import these types.

/** Each request the page can make: what it sends, and what it gets back. */
export interface Requests {
  'app.versions': { input: void, answer: Versions };
}

export interface Versions { app: string, electron: string }

export type RequestName = keyof Requests;

/** The bridge the preload puts on the page's window, as `anfraDesktop`. */
export interface Bridge {
  request<Name extends RequestName> (name: Name, input: Requests[Name]['input']): Promise<Requests[Name]['answer']>;
}

/** The IPC channel of a request. The prefix keeps the page to the requests the app answers. */
export const requestChannel = (name: string): string => `anfra:${name}`;

declare global {
  interface Window { anfraDesktop: Bridge }
}
