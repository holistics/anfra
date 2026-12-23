// The app's windows. Each shows the app's page, which has the bridge.
import path from 'node:path';
import { BrowserWindow, shell, type WebContents } from 'electron';
import { APP_URL } from './appPage';

/** Opens a window on the app's page. */
export function openWindow (): BrowserWindow {
  const window = new BrowserWindow({
    width: 1440,
    height: 900,
    minWidth: 900,
    minHeight: 560,
    title: 'anfra',
    show: false,
    webPreferences: {
      preload: path.join(__dirname, 'preload.cjs'), contextIsolation: true, sandbox: true, nodeIntegration: false,
    },
  });
  keepToOwnPage(window.webContents);
  window.once('ready-to-show', () => window.show());
  void window.loadURL(APP_URL);
  return window;
}

/** The window whose app page `contents` is, if it is one. */
export const windowOf = (contents: WebContents): BrowserWindow | undefined => (
  BrowserWindow.getAllWindows().find((window) => window.webContents === contents)
);

// The app's page never goes elsewhere: a web link opens in the browser instead.
function keepToOwnPage (contents: WebContents): void {
  contents.setWindowOpenHandler(({ url }) => {
    if (/^https?:/.test(url)) void shell.openExternal(url);
    return { action: 'deny' };
  });
  contents.on('will-navigate', (event) => event.preventDefault());
}
