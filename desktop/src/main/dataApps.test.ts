import { createServer, type Server, type ServerResponse } from 'node:http';
import type { AddressInfo } from 'node:net';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import type { CatalogEntry } from '@/lib/catalog';
import { followDataApps } from './dataApps';

// A server with appserve's routes. `streams` are its open event streams, or undefined with live reload off.
let server: Server;
let url: string;
let names: string[];
let streams: ServerResponse[] | undefined;
let abort: AbortController;

beforeEach(async () => {
  names = ['a'];
  streams = [];
  abort = new AbortController();
  server = createServer((request, response) => {
    if (request.url === '/appserve/apps') response.end(JSON.stringify(names.map((label) => ({ kind: 'app', path: `${label}.html`, label }))));
    else if (request.url === '/appserve/events' && streams) {
      response.write(': connected\n\n');
      streams.push(response);
    } else response.writeHead(request.url === '/health' ? 200 : 404).end();
  });
  await new Promise<void>((resolve) => { server.listen(0, '127.0.0.1', resolve); });
  url = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
});
afterEach(() => { abort.abort(); stop(); });

function stop (): void {
  server.close();
  server.closeAllConnections();
}

function follow () {
  const seen: string[] = [];
  const onChange = (dataApps: CatalogEntry[]) => { seen.push(dataApps.map((entry) => entry.path).join()); };
  return { seen, gone: followDataApps(url, { signal: abort.signal, onChange, pollMs: 20 }) };
}

it('tells the Data Apps, and again when they change, even with an event cut in two', async () => {
  const { seen } = follow();
  await vi.waitFor(() => expect(seen).toEqual(['a.html']));
  names = ['a', 'b'];
  streams![0].write('data: {"type":"aml"}\n\ndata: {"type":"ap');
  await new Promise((resolve) => { setTimeout(resolve, 50); });
  expect(seen).toHaveLength(1);
  streams![0].write('ps","paths":["b.html"]}\n\n');
  await vi.waitFor(() => expect(seen).toEqual(['a.html', 'a.html,b.html']));
});

it('goes on after its stream breaks, and catches up', async () => {
  const { seen } = follow();
  await vi.waitFor(() => expect(streams).toHaveLength(1));
  names = ['b'];
  streams![0].destroy();
  await vi.waitFor(() => expect(seen.at(-1)).toBe('b.html'));
});

it('looks again by itself when live reload is off', async () => {
  streams = undefined;
  const { seen } = follow();
  await vi.waitFor(() => expect(seen).toContain('a.html'));
  names = ['b'];
  await vi.waitFor(() => expect(seen.at(-1)).toBe('b.html'));
});

it('ends once the server is gone', async () => {
  const { seen, gone } = follow();
  await vi.waitFor(() => expect(seen).toHaveLength(1));
  stop();
  await gone;
});
