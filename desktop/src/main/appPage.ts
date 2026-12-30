// The app's own page, served from the built files at app://anfra/ under a strict content policy: this
// page can reach the machine through the bridge, so it runs only the app's own code.
import { readFile } from 'node:fs/promises';
import path from 'node:path';

export const APP_SCHEME = 'app';
export const APP_ORIGIN = `${APP_SCHEME}://anfra`;
export const APP_URL = `${APP_ORIGIN}/`;
/** The same page, showing only the command palette (src/page/main.ts). */
export const PALETTE_URL = `${APP_URL}?view=palette`;

export const CONTENT_POLICY = [
  "default-src 'none'",
  "script-src 'self'",
  "style-src 'self'",
  "font-src 'self'",
  "img-src 'self' data:",
  "connect-src 'self'",
  "base-uri 'none'",
  "form-action 'none'",
  "frame-ancestors 'none'",
].join('; ');

const CONTENT_TYPES: Record<string, string> = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'text/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.woff2': 'font/woff2',
};

/** The answer to a request for `url`, from the built page in the folder `root`. */
export async function appPageResponse (root: string, url: string): Promise<Response> {
  const { pathname } = new URL(url);
  const file = path.join(root, pathname === '/' ? 'index.html' : decodeURIComponent(pathname));
  const type = CONTENT_TYPES[path.extname(file)];
  if (!type || !file.startsWith(root + path.sep)) return notFound();
  try {
    return new Response(await readFile(file), { headers: headers(type) });
  } catch {
    return notFound();
  }
}

const notFound = () => new Response('Not found', { status: 404, headers: headers('text/plain') });

const headers = (contentType: string) => ({
  'Content-Type': contentType,
  'Content-Security-Policy': CONTENT_POLICY,
  'X-Content-Type-Options': 'nosniff',
});

/** Whether a frame at `url` is the app's own page, the only one whose requests the app answers. */
export const isAppPage = (url: string): boolean => url.startsWith(APP_URL);
