// The start window, where the user picks a project. It is smaller than a project's, and keeps its size.
import type { BrowserWindow } from 'electron';
import { channelOf, type WindowState } from '../bridge';
import { bringToFront, openAppWindow } from './appWindow';
import type { Projects } from './projects';

export class StartWindow {
  readonly window: BrowserWindow;
  private problem: string | undefined;

  constructor (private readonly projects: Projects) {
    this.window = openAppWindow({
      width: 980, height: 640, resizable: false, maximizable: false, fullscreenable: false, title: 'anfra',
    }, () => {});
  }

  get state (): WindowState {
    return { view: 'start', recent: this.projects.recent(), problem: this.problem };
  }

  /** Brings the window to the front, with the projects as they are now. `problem` is why one didn't open, if it didn't. */
  show (problem?: string): void {
    this.problem = problem;
    this.tellState();
    bringToFront(this.window);
  }

  private tellState (): void {
    if (!this.window.isDestroyed()) this.window.webContents.send(channelOf('window.state'), this.state);
  }
}
