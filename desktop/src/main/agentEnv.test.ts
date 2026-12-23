import { mkdtemp, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import { loginShellEnv, withAnfra } from './agentEnv';

async function shell (setup: string): Promise<string> {
  const file = path.join(await mkdtemp(path.join(tmpdir(), 'anfra-desktop-')), 'shell');
  await writeFile(file, `#!/bin/sh\n${setup}\neval "$2"\n`, { mode: 0o755 });
  return file;
}

describe('loginShellEnv', () => {
  it("reads what the user's shell sets, whatever else its setup prints", async () => {
    const env = await loginShellEnv(await shell('echo Welcome back; export MY_KEY="one\ntwo"'));
    expect(env.MY_KEY).toMatch(/^one.*two$/s);
    expect(env.ELECTRON_RUN_AS_NODE).toBeUndefined();
  });

  it("falls back on the app's own when the shell fails or hangs", async () => {
    expect(await loginShellEnv(await shell('exit 1'))).toBe(process.env);
    expect(await loginShellEnv(await shell('sleep 5'), 200)).toBe(process.env);
    expect(await loginShellEnv('/nowhere/shell')).toBe(process.env);
  });
});

describe('withAnfra', () => {
  it("puts the app's anfra after the user's own", () => {
    expect(withAnfra({ PATH: '/usr/bin' }, '/app/bin/anfra').PATH).toBe('/usr/bin:/app/bin');
    expect(withAnfra({ PATH: '/usr/bin' }, 'anfra').PATH).toBe('/usr/bin');
  });
});
