// The Data Apps' web views: one for each tab, drawn over the page where it leaves room. A web view
// shows `anfra serve`'s page, and has no preload, so a Data App can't reach the app's bridge.
import {
  session, shell, WebContentsView, type BrowserWindow, type Session,
} from 'electron';
import { urlFor } from '@/lib/catalog';
import type { Area, OpenTabs } from '../bridge';

export class DataAppViews {
  private readonly views = new Map<string, { path: string, view: WebContentsView }>();
  private area: Area | undefined;
  private active: string | undefined;

  constructor (private readonly window: BrowserWindow, private readonly serverUrl: string) {}

  /** Shows the active tab's Data App, if it has one, and closes those that no tab has any more. */
  show ({ tabs, activeTab }: OpenTabs): void {
    for (const [id, { path }] of this.views) if (!tabs.some((tab) => tab.id === id && tab.path === path)) this.close(id);
    const active = tabs.find((tab) => tab.id === activeTab);
    if (active?.path && !this.views.has(active.id)) this.views.set(active.id, { path: active.path, view: this.open(active.path) });
    this.active = active?.id;
    this.layOut();
  }

  /** Puts the views at `area` of the page, or hides them when it has no room for them. */
  place (area: Area | undefined): void {
    this.area = area;
    this.layOut();
  }

  closeAll (): void {
    for (const id of this.views.keys()) this.close(id);
  }

  private open (path: string): WebContentsView {
    const view = new WebContentsView({
      webPreferences: {
        session: dataAppSession(), contextIsolation: true, sandbox: true, nodeIntegration: false,
      },
    });
    view.setBackgroundColor('#00000000'); // the page's own colour shows until the Data App's page paints
    const url = new URL(`${urlFor(path)}?sidebar=none`, this.serverUrl).href;
    view.webContents.setWindowOpenHandler((opened) => {
      openInBrowser(opened.url);
      return { action: 'deny' };
    });
    view.webContents.on('will-navigate', (event) => {
      if (event.url === url) return; // a reload
      event.preventDefault();
      openInBrowser(event.url);
    });
    this.window.contentView.addChildView(view);
    void view.webContents.loadURL(url).catch(() => {}); // the window says so when the server is gone
    return view;
  }

  private close (id: string): void {
    const view = this.views.get(id)?.view;
    this.views.delete(id);
    if (!view) return;
    if (!this.window.isDestroyed()) this.window.contentView.removeChildView(view);
    view.webContents.close(); // Electron keeps the page running until it is closed
  }

  private layOut (): void {
    // The page's pixels are the window's, but for the page's zoom.
    const zoom = this.window.webContents.getZoomFactor();
    for (const [id, { view }] of this.views) {
      const visible = id === this.active && this.area !== undefined;
      if (visible) {
        const { x, y, width, height } = this.area!;
        view.setBounds({
          x: Math.round(x * zoom), y: Math.round(y * zoom), width: Math.round(width * zoom), height: Math.round(height * zoom),
        });
      }
      view.setVisible(visible);
    }
  }
}

function openInBrowser (url: string): void {
  if (/^https?:/.test(url)) void shell.openExternal(url);
}

/** The Data Apps' own session: they share no storage with the app's page. They may copy text, and no more. */
function dataAppSession (): Session {
  const dataApps = session.fromPartition('persist:data-apps');
  dataApps.setPermissionRequestHandler((_contents, permission, decide) => decide(permission === 'clipboard-sanitized-write'));
  dataApps.setPermissionCheckHandler((_contents, permission) => permission === 'clipboard-sanitized-write');
  return dataApps;
}
