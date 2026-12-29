import { mkdir, mkdtemp, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { beforeAll, describe, expect, it } from 'vitest';
import { appPageResponse, CONTENT_POLICY, isAppPage } from './appPage';

let root: string;
beforeAll(async () => {
  const folder = await mkdtemp(path.join(tmpdir(), 'anfra-desktop-'));
  root = path.join(folder, 'page');
  await mkdir(path.join(root, 'assets'), { recursive: true });
  await writeFile(path.join(root, 'index.html'), '<title>anfra</title>');
  await writeFile(path.join(root, 'assets/page.js'), 'export {}');
  await writeFile(path.join(folder, 'secret.js'), 'secret');
});

describe('appPageResponse', () => {
  it('serves the page and its files', async () => {
    expect(await (await appPageResponse(root, 'app://anfra/')).text()).toBe('<title>anfra</title>');
    const script = await appPageResponse(root, 'app://anfra/assets/page.js');
    expect(script.headers.get('Content-Type')).toContain('text/javascript');
  });

  it('serves nothing outside the page', async () => {
    for (const url of ['app://anfra/..%2Fsecret.js', 'app://anfra/%2e%2e/secret.js', 'app://anfra/missing.js']) {
      expect((await appPageResponse(root, url)).status, url).toBe(404);
    }
  });

  it('puts the content policy on every answer', async () => {
    for (const url of ['app://anfra/', 'app://anfra/assets/page.js', 'app://anfra/missing']) {
      expect((await appPageResponse(root, url)).headers.get('Content-Security-Policy'), url).toBe(CONTENT_POLICY);
    }
  });
});

describe('CONTENT_POLICY', () => {
  it('allows no inline code and no other origin', () => {
    expect(CONTENT_POLICY).toContain("default-src 'none'");
    expect(CONTENT_POLICY).not.toMatch(/unsafe|https?:|\*/);
  });
});

describe('isAppPage', () => {
  it('takes only the app\'s own origin', () => {
    expect(isAppPage('app://anfra/')).toBe(true);
    expect(isAppPage('app://anfra.example/')).toBe(false);
    expect(isAppPage('http://127.0.0.1:7878/apps/sales')).toBe(false);
  });
});
