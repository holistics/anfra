import { existsSync } from 'node:fs';
import { mkdtemp, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { beforeEach, describe, expect, it } from 'vitest';
import { anfraAt } from './anfra';
import { openProjectServer, ServerStartError } from './projectServer';

const anfra = anfraAt(fileURLToPath(new URL('./testdata/fakeAnfra.mjs', import.meta.url)));
const url = 'http://127.0.0.1:1234';

let dir: string;
beforeEach(async () => { dir = await mkdtemp(path.join(tmpdir(), 'anfra-desktop-')); });

const behave = (behaviour: string) => writeFile(path.join(dir, 'behaviour'), behaviour);
const has = (name: string) => existsSync(path.join(dir, name));
const open = (options = {}) => openProjectServer(anfra, dir, { signal: new AbortController().signal, pollMs: 20, ...options });

describe('openProjectServer', () => {
  it('uses the server already running, and leaves it running', async () => {
    await writeFile(path.join(dir, 'server.json'), JSON.stringify({ state: 'degraded', url }));
    const server = await open();
    expect(server.info).toEqual({ url, startedByApp: false });
    await server.stop();
    expect(has('starts')).toBe(false);
    expect(has('server.json')).toBe(true);
  });

  it('starts a server when none runs, and stops it', async () => {
    const server = await open();
    expect(server.info).toEqual({ url, startedByApp: true });
    await server.stop();
    expect(has('stops')).toBe(true);
  });

  it('says why a server did not start', async () => {
    await behave('fails');
    const error = await open().catch((err: unknown) => err) as ServerStartError;
    expect(error).toBeInstanceOf(ServerStartError);
    expect(error.message).toBe('anfra serve stopped while it was starting, with exit code 3');
    expect(error.log).toContain('the port is taken');
  });

  it('uses the server that won the start, when another starts at the same time', async () => {
    await behave('loses the race');
    const server = await open();
    let crashed = false;
    void server.crashed.then(() => { crashed = true; });
    await new Promise((resolve) => { setTimeout(resolve, 300); });
    expect(server.info.url).toBe(url);
    expect(crashed).toBe(false);
  });

  it('stops a server that never answers', async () => {
    await behave('never answers');
    await expect(open({ timeoutMs: 1000 })).rejects.toThrow("anfra serve didn't answer within 1 seconds");
    expect(has('stops')).toBe(true);
  });

  it('stops the server it is starting when opening is given up', async () => {
    await behave('never answers');
    const abort = new AbortController();
    const opening = open({ signal: abort.signal });
    while (!has('starts')) await new Promise((resolve) => { setTimeout(resolve, 20); });
    abort.abort();
    await expect(opening).rejects.toThrow();
    expect(has('stops')).toBe(true);
  });

  it('tells when a server it started stops by itself', async () => {
    await behave('crashes');
    const server = await open();
    expect(await server.crashed).toContain('out of memory');
  });

  it('says so when there is no anfra program', async () => {
    const missing = openProjectServer(anfraAt('/nowhere/anfra'), dir, { signal: new AbortController().signal });
    await expect(missing).rejects.toThrow("Couldn't find the anfra program (/nowhere/anfra)");
  });
});
