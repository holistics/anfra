// The start window, where the user picks a project. It is smaller than a project's, and keeps its size.
import type { BrowserWindow } from 'electron';
import { channelOf, type WindowState } from '../bridge';
import { bringToFront, openAppWindow } from './appWindow';
import type { Projects } from './projects';

export class StartWindow {
  readonly window: BrowserWindow;
  private problem: string | undefined;
  /** The sample project's download, while it runs. */
  private download: AbortController | undefined;

  constructor (private readonly projects: Projects) {
    this.window = openAppWindow({
      width: 980, height: 640, resizable: false, maximizable: false, fullscreenable: false, title: 'anfra',
    }, () => {});
    this.window.on('closed', () => this.download?.abort());
  }

  get state (): WindowState {
    return {
      view: 'start', recent: this.projects.recent(), downloadingSample: this.downloading, problem: this.problem,
    };
  }

  get downloading (): boolean { return this.download !== undefined; }

  /** Brings the window to the front, with the projects as they are now. `problem` is why one didn't open, if it didn't. */
  show (problem?: string): void {
    this.problem = problem;
    this.tellState();
    bringToFront(this.window);
  }

  /** Shows that the sample project downloads while `download` runs. Closing the window aborts it. */
  async whileDownloading (download: (signal: AbortSignal) => Promise<void>): Promise<void> {
    this.download = new AbortController();
    this.tellState();
    try {
      await download(this.download.signal);
    } finally {
      this.download = undefined;
      this.tellState();
    }
  }

  private tellState (): void {
    if (!this.window.isDestroyed()) this.window.webContents.send(channelOf('window.state'), this.state);
  }
}
