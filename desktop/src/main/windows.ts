// The app's windows: the start window, and one for each open project. Opening a project closes the start window,
// and closing a project brings it back.
import path from 'node:path';
import { type BrowserWindow, dialog, type WebContents } from 'electron';
import type { NewProject, Project } from '../bridge';
import type { Anfra } from './anfra';
import { bringToFront, replaceWindow } from './appWindow';
import {
  findProject, isEmptyFolder, isHomeFolder, isProject, type Projects,
} from './projects';
import { ProjectWindow } from './projectWindow';
import { StartWindow } from './startWindow';

export class Windows {
  private startWindow: StartWindow | undefined;

  constructor (
    private readonly projects: Projects,
    private readonly anfra: Anfra,
    private readonly openWindowWith: (project: Project) => ProjectWindow,
  ) {}

  /** The window whose page `contents` is. */
  withPage (contents: WebContents): StartWindow | ProjectWindow | undefined {
    return this.startWindow?.window.webContents === contents ? this.startWindow : ProjectWindow.withPage(contents);
  }

  /** Brings the start window to the front, or opens it. `problem` is why a project didn't open, if one didn't. */
  showStart (problem?: string): StartWindow {
    if (!this.startWindow) {
      const start = new StartWindow(this.projects);
      start.window.on('closed', () => { this.startWindow = undefined; });
      this.startWindow = start;
    }
    this.startWindow.show(problem);
    return this.startWindow;
  }

  /** Opens the project that was opened last, or the start window without one. */
  openLastProject (): void {
    const [last] = this.projects.recent();
    if (last) this.openProject(last.dir);
    else this.showStart();
  }

  /** Opens the project in `dir` in a window of its own. If a window already has it, that one comes to the front. */
  openProject (dir: string): void {
    let project: Project;
    try {
      project = findProject(dir);
    } catch (err) {
      this.showStart((err as Error).message);
      return;
    }
    const open = ProjectWindow.with(project);
    if (open) bringToFront(open.window);
    const { window } = open ?? this.openWindowWith(project);
    // Closing it would stop the sample's download.
    if (this.startWindow && !this.startWindow.downloading) replaceWindow(this.startWindow.window, window);
  }

  /** Asks the user for a project's folder, over the window `from`, and opens it. */
  async chooseProject (from: BrowserWindow): Promise<void> {
    const dir = await askFolder(from, { title: 'Open an anfra project', buttonLabel: 'Open' });
    if (dir) this.openProject(dir);
  }

  /** Asks the user for a folder, over the window `from`, makes a project in it, and opens it. */
  async newProject (kind: NewProject, from: BrowserWindow): Promise<void> {
    if (this.startWindow?.downloading) {
      bringToFront(this.startWindow.window);
      return;
    }
    const what = kind === 'sample' ? 'the sample project' : 'a new project';
    const dir = await askFolder(from, { title: `Choose a folder for ${what}`, buttonLabel: 'Choose' });
    if (!dir) return;
    if (kind === 'blank' && isProject(dir)) {
      this.openProject(dir);
      return;
    }
    const name = path.basename(dir);
    if (isHomeFolder(dir)) {
      this.showStart("Your home folder can't be a project. Choose a folder inside it, or create one there.");
      return;
    }
    try {
      if (!isEmptyFolder(dir) && !await mayAddFiles(from, name, what)) return;
      if (kind === 'sample') {
        await this.showStart().whileDownloading((signal) => this.anfra.init(dir, { sample: true, signal }));
      } else {
        await this.anfra.init(dir);
      }
    } catch (err) {
      if ((err as Error).name === 'AbortError') return; // the user closed the start window
      const again = kind === 'sample' ? ' To try again, choose New sample project and the same folder.' : '';
      this.showStart(`Couldn't put ${what} in ${name}. ${(err as Error).message}${again}`);
      return;
    }
    this.openProject(dir);
  }

  /** Closes the project, and goes back to the start window. Asks the user first if that stops the agent. */
  async closeProject (window: ProjectWindow): Promise<void> {
    if (await window.mayClose()) replaceWindow(window.window, this.showStart().window);
  }
}

/** The folder the user chooses, which they can create there. Undefined if they cancel. */
async function askFolder (from: BrowserWindow, { title, buttonLabel }: { title: string, buttonLabel: string }): Promise<string | undefined> {
  const { canceled, filePaths } = await dialog.showOpenDialog(from, {
    title, message: title, buttonLabel, properties: ['openDirectory', 'createDirectory'], // macOS shows only the message
  });
  return canceled ? undefined : filePaths[0];
}

async function mayAddFiles (from: BrowserWindow, name: string, what: string): Promise<boolean> {
  const { response } = await dialog.showMessageBox(from, {
    type: 'question',
    message: `Put ${what} in ${name}?`,
    detail: 'This folder already has files. anfra adds its own beside them. It replaces none, but may add lines to .gitignore, AGENTS.md and CLAUDE.md.',
    buttons: ['Add files', 'Cancel'],
    defaultId: 1,
    cancelId: 1,
  });
  return response === 0;
}
