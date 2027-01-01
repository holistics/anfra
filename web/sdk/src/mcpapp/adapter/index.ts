/**
 * The adapter: what connects the Anfra SDK, which runs the Data App, to the MCP Apps SDK, which talks
 * to the chat app. Each of its parts carries one kind of message between them.
 */
import type { App } from '@modelcontextprotocol/ext-apps';
import type { MountedDataApp } from '../../host/runtime';
import { followView } from './contextUpdates';
import { toolFetch, type QueryRequestParams } from './toolCalls';

/** How long a call may take. The MCP SDK's own limit is a minute, and a warehouse can take longer. */
const CALL_TIMEOUT_MS = 10 * 60_000;

export interface Adapter {
  /** Tool calls: the `fetch` for the core API's client, which calls the server's tools through the chat app. */
  fetch: typeof fetch;
  /** Context updates: tells the model what is on screen, now and after each change, if the chat app takes it. */
  followView: (mounted: Pick<MountedDataApp, 'onSnapshot'>, path: string, title: string) => void;
}

/** The adapter over `app`, the page's connection to the chat app. */
export function createAdapter (app: Pick<App, 'callServerTool' | 'updateModelContext' | 'getHostCapabilities'>): Adapter {
  // The query behind each result on screen, by its app's name and its own.
  const shown = new Map<string, QueryRequestParams>();
  const key = (appName: string, query: string) => `${appName}/${query}`;
  return {
    fetch: toolFetch(
      async (name, args, signal) => app.callServerTool({ name, arguments: args }, { signal, timeout: CALL_TIMEOUT_MS }),
      ({ cache: _, ...query }) => {
        const from = query.call_origin?.data_app;
        if (from?.query) shown.set(key(from.app ?? '', from.query), query);
      },
    ),
    followView (mounted, path, title) {
      if (!app.getHostCapabilities()?.updateModelContext) return;
      followView(mounted, path, title, (appName, query) => shown.get(key(appName, query)), (text) => {
        app.updateModelContext({ content: [{ type: 'text', text }] }).catch((err: Error) => console.warn('anfra:', err.message));
      });
    },
  };
}
