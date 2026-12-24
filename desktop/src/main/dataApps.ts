// The project's Data Apps, as its server lists them, and as they change.
import { setTimeout as sleep } from 'node:timers/promises';
import type { CatalogEntry } from '@/lib/catalog';
import type { RepoEvent } from '@/lib/server';

/** The Data Apps the server at `url` serves, in their folders. */
export async function listDataApps (url: string, signal: AbortSignal): Promise<CatalogEntry[]> {
  const response = await fetch(`${url}/appserve/apps`, { signal });
  if (!response.ok) throw new Error(`Couldn't list the project's Data Apps: its server answered ${response.status}`);
  return await response.json() as CatalogEntry[];
}

/**
 * Calls `onChange` with the Data Apps now, and again when they may have changed. Resolves once the
 * server no longer answers, or `signal` aborts.
 */
export async function followDataApps (
  url: string,
  { signal, onChange, pollMs = 2000 }: { signal: AbortSignal, onChange: (dataApps: CatalogEntry[]) => void, pollMs?: number },
): Promise<void> {
  const refresh = async () => { onChange(await listDataApps(url, signal)); };
  while (!signal.aborted) {
    try {
      const events = await fetch(`${url}/appserve/events`, { signal });
      await refresh(); // after the stream opens, so no change falls between the two
      if (events.ok && events.body) {
        for await (const event of repoEvents(events.body)) if (event.type === 'apps') await refresh();
      } else {
        await events.body?.cancel(); // live reload is off, so there are no events: look again instead
      }
      await sleep(pollMs, undefined, { signal });
    } catch {
      // A stream can break by itself. Only a server that doesn't answer is gone.
      if (signal.aborted || !await answers(url, signal)) return;
    }
  }
}

const answers = (url: string, signal: AbortSignal): Promise<boolean> => (
  fetch(`${url}/health`, { signal }).then((response) => response.ok, () => false)
);

/** The events in a server-sent event stream. Each is one `data:` line, as appserve writes them. */
async function* repoEvents (stream: ReadableStream<Uint8Array>): AsyncGenerator<RepoEvent> {
  const decoder = new TextDecoder();
  let rest = '';
  for await (const chunk of stream) {
    const lines = (rest + decoder.decode(chunk, { stream: true })).split('\n');
    rest = lines.pop() ?? '';
    for (const line of lines) if (line.startsWith('data: ')) yield JSON.parse(line.slice('data: '.length)) as RepoEvent;
  }
}
