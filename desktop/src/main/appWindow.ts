// A window on the app's page, which has the bridge.
import path from 'node:path';
import { BrowserWindow, type BrowserWindowConstructorOptions, type WebPreferences } from 'electron';
import { APP_URL } from './appPage';

/** What the app's own page runs with, the bridge included. */
export const appPagePreferences = (): WebPreferences => ({
  preload: path.join(__dirname, 'preload.cjs'), contextIsolation: true, sandbox: true, nodeIntegration: false,
});

/** Opens the window, which shows once its page is ready. `onLink` is told of a link followed there. */
export function openAppWindow (options: BrowserWindowConstructorOptions, onLink: (url: string) => void): BrowserWindow {
  const window = new BrowserWindow({
    ...options,
    show: false,
    webPreferences: appPagePreferences(),
  });
  window.once('ready-to-show', () => window.show());
  // The title given here, not the page's.
  window.on('page-title-updated', (event) => event.preventDefault());
  // The app's page never goes elsewhere.
  window.webContents.setWindowOpenHandler(({ url }) => {
    onLink(url);
    return { action: 'deny' };
  });
  window.webContents.on('will-navigate', (event) => event.preventDefault());
  void window.loadURL(APP_URL);
  return window;
}

/** Brings an open window to the front. One that doesn't show yet comes there by itself. */
export function bringToFront (window: BrowserWindow): void {
  if (window.isMinimized()) window.restore();
  if (window.isVisible()) window.focus();
}

/** Closes `window`, without asking, once `next` shows in its place. */
export function replaceWindow (window: BrowserWindow, next: BrowserWindow): void {
  const close = () => { if (!window.isDestroyed()) window.destroy(); };
  if (next.isVisible() || next.isMinimized()) close();
  else next.once('show', close);
}
