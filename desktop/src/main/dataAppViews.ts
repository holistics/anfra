// The Data Apps' web views: one for each tab, drawn over the page where it leaves room. A web view
// shows `anfra serve`'s page, and has no preload, so a Data App can't reach the app's bridge.
import {
  session, shell, WebContentsView, type BrowserWindow, type Session,
} from 'electron';
import { urlFor } from '@/lib/catalog';
import type { Area, OpenTabs, Tab } from '../bridge';
import { CdpError, DataAppDebugger, type CdpCommand } from './dataAppDebugger';

interface DataAppView {
  path: string;
  view: WebContentsView;
  debugger: DataAppDebugger;
  /** Whether the agent has run a command in it this turn. */
  debugged: boolean;
}

/** The size of a view in the background, until the page has left room for one. */
const FIRST_AREA: Area = { x: 0, y: 0, width: 960, height: 820 };

export class DataAppViews {
  private readonly views = new Map<string, DataAppView>();
  private tabs: Tab[] = [];
  private area: Area | undefined;
  private active: string | undefined;

  constructor (private readonly window: BrowserWindow, private readonly serverUrl: string) {}

  /** Shows the active tab's Data App, if it has one, and closes those that no tab has any more. */
  show ({ tabs, activeTab }: OpenTabs): void {
    for (const [id, { path }] of this.views) if (!tabs.some((tab) => tab.id === id && tab.path === path)) this.close(id);
    this.tabs = tabs;
    this.active = activeTab;
    if (activeTab) this.viewOf(activeTab);
    this.layOut();
  }

  /** Puts the views at `area` of the page, or hides them when it has no room for them. */
  place (area: Area | undefined): void {
    this.area = area;
    this.layOut();
  }

  /** Runs a CDP command in a tab's Data App, which may be in the background, and answers its result. */
  async debug (tab: string, command: CdpCommand): Promise<object> {
    const dataApp = this.viewOf(tab);
    if (!dataApp) throw new CdpError('This chat has no Data App yet. It opens here once you create its file under `apps/`.');
    dataApp.debugged = true;
    this.layOut();
    return dataApp.debugger.run(command);
  }

  /** Gives the tab's Data App back the size and theme it had before the agent debugged it. */
  endDebugging (tab: string): void {
    const dataApp = this.views.get(tab);
    if (!dataApp?.debugged) return;
    dataApp.debugger.release();
    dataApp.debugged = false;
    this.layOut();
  }

  closeAll (): void {
    this.tabs = []; // so that a late command of an agent opens none again
    for (const id of this.views.keys()) this.close(id);
  }

  /** The tab's view, opened if it isn't yet, or undefined when the tab has no Data App. */
  private viewOf (tab: string): DataAppView | undefined {
    const open = this.views.get(tab);
    const path = this.tabs.find(({ id }) => id === tab)?.path;
    if (open || !path) return open;
    const view = this.open(path);
    const opened = { path, view, debugger: new DataAppDebugger(view.webContents.debugger), debugged: false };
    this.views.set(tab, opened);
    return opened;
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
    if (this.window.isDestroyed()) return;
    // The page's pixels are the window's, but for the page's zoom.
    const zoom = this.window.webContents.getZoomFactor();
    const area = this.area ?? FIRST_AREA;
    const [x, y, width, height] = [area.x, area.y, area.width, area.height].map((length) => Math.round(length * zoom));
    const window = this.window.getContentBounds();
    const corner = { x: window.width - 1, y: window.height - 1 };
    for (const [id, { view, debugged }] of this.views) {
      const shown = id === this.active && this.area !== undefined;
      // Chromium draws and scrolls only a view that shows, so one the agent debugs in the background keeps
      // a pixel in the window's corner.
      view.setBounds({ ...(shown ? { x, y } : corner), width, height });
      view.setVisible(shown || debugged);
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
