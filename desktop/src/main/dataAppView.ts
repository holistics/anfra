// The Data App's web view, drawn over the page where it leaves room. It shows `anfra serve`'s page, and has no
// preload, so a Data App can't reach the app's bridge.
import {
  session, shell, WebContentsView, type BrowserWindow, type Session,
} from 'electron';
import { urlFor } from '@/lib/catalog';
import type { Area } from '../bridge';
import { CdpError, DataAppDebugger, type CdpCommand } from './dataAppDebugger';

export class DataAppView {
  private open: { path: string, view: WebContentsView, debugger: DataAppDebugger } | undefined;
  private area: Area | undefined;
  private visible = false;

  constructor (private readonly window: BrowserWindow, private readonly serverUrl: string) {}

  /** Shows the Data App at `path` instead of the one that shows, or none without a path. */
  show (path: string | undefined): void {
    if (path === this.open?.path) return;
    this.close();
    if (!path) return;
    const view = this.load(path);
    this.open = { path, view, debugger: new DataAppDebugger(view.webContents.debugger) };
    this.layOut();
  }

  /** Puts the view at `area` of the page. A hidden one keeps its size, or the agent couldn't take pictures of it. */
  place (area: Area, visible: boolean): void {
    this.area = area;
    this.visible = visible;
    this.layOut();
  }

  /** Runs a CDP command in the Data App, and answers its result. */
  async debug (command: CdpCommand): Promise<object> {
    if (!this.open) throw new CdpError('This chat has no Data App yet. It opens here once you create its file under `apps/`.');
    return this.open.debugger.run(command);
  }

  /** Gives the Data App back the size and theme it had before the agent debugged it. */
  endDebugging (): void { this.open?.debugger.release(); }

  close (): void {
    const view = this.open?.view;
    this.open = undefined;
    if (!view) return;
    if (!this.window.isDestroyed()) this.window.contentView.removeChildView(view);
    view.webContents.close(); // Electron keeps the page running until it is closed
  }

  private load (path: string): WebContentsView {
    const view = new WebContentsView({
      webPreferences: {
        session: dataAppSession(), contextIsolation: true, sandbox: true, nodeIntegration: false,
        // The agent goes on checking the Data App while the settings hide it. A throttled page would draw nothing.
        backgroundThrottling: false,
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

  private layOut (): void {
    if (!this.open || this.window.isDestroyed()) return;
    const { view } = this.open;
    view.setVisible(this.visible);
    if (!this.area) return;
    // The page's pixels are the window's, but for the page's zoom.
    const zoom = this.window.webContents.getZoomFactor();
    const [x, y, width, height] = [this.area.x, this.area.y, this.area.width, this.area.height].map((length) => Math.round(length * zoom));
    view.setBounds({ x, y, width, height });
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
