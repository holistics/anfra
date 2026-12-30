// The command palette of a project's window. It has a web view of its own over the whole window, because the
// window's page can't draw over the Data App's view. It shows the app's own page, so it has the bridge.
import {
  webContents, WebContentsView, type BrowserWindow, type WebContents,
} from 'electron';
import { PALETTE_URL } from './appPage';
import { appPagePreferences } from './appWindow';

export class PaletteView {
  private open: { view: WebContentsView, focusedBefore: WebContents | null } | undefined;

  constructor (private readonly window: BrowserWindow) {
    window.on('resize', () => this.layOut());
  }

  /** Whether `contents` is the palette's page. */
  has (contents: WebContents): boolean { return this.open?.view.webContents === contents; }

  toggle (): void {
    if (this.open) this.close();
    else this.show();
  }

  close (): void {
    if (!this.open) return;
    const { view, focusedBefore } = this.open;
    this.open = undefined;
    if (!this.window.isDestroyed()) {
      const hadFocus = webContents.getFocusedWebContents() === view.webContents;
      this.window.contentView.removeChildView(view);
      // Unless what the user chose has taken the focus.
      if (hadFocus) (focusedBefore && !focusedBefore.isDestroyed() ? focusedBefore : this.window.webContents).focus();
    }
    view.webContents.close(); // Electron keeps the page running until it is closed
  }

  private show (): void {
    const view = new WebContentsView({ webPreferences: appPagePreferences() });
    view.setBackgroundColor('#00000000'); // the window shows through
    view.webContents.setWindowOpenHandler(() => ({ action: 'deny' }));
    view.webContents.on('will-navigate', (event) => event.preventDefault());
    this.open = { view, focusedBefore: webContents.getFocusedWebContents() };
    this.layOut();
    this.window.contentView.addChildView(view);
    void view.webContents.loadURL(PALETTE_URL).catch(() => {}); // closed before it loaded
    view.webContents.focus();
  }

  private layOut (): void {
    if (!this.open || this.window.isDestroyed()) return;
    const { width, height } = this.window.getContentBounds();
    this.open.view.setBounds({ x: 0, y: 0, width, height });
  }
}
