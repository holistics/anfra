import { existsSync } from 'node:fs';
import { mkdtemp, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { beforeEach, describe, expect, it } from 'vitest';
import { anfraAt } from './anfra';

const anfra = anfraAt(fileURLToPath(new URL('./testdata/fakeAnfra.mjs', import.meta.url)));

let dir: string;
beforeEach(async () => { dir = await mkdtemp(path.join(tmpdir(), 'anfra-desktop-')); });

describe('init', () => {
  it('sets up a project in the folder, with the sample only when asked', async () => {
    await anfra.init(dir);
    expect(existsSync(path.join(dir, '.anfra'))).toBe(true);
    expect(existsSync(path.join(dir, 'sample'))).toBe(false);
    await anfra.init(dir, { sample: true });
    expect(existsSync(path.join(dir, 'sample'))).toBe(true);
  });

  it('fails with the message of the error that anfra writes', async () => {
    await writeFile(path.join(dir, 'behaviour'), 'fails');
    await expect(anfra.init(dir)).rejects.toThrow(/^GitHub didn't answer\.$/);
  });
});

describe('signOut', () => {
  it('says what is left to do when the server did not answer', async () => {
    await expect(anfra.signOut('https://bi.example.com/o/acme')).rejects.toThrow("Couldn't revoke the login. Revoke it at https://bi.example.com.");
  });
});
