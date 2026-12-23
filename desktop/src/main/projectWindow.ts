// A window and the project in it: what it shows, and the project's server while it is open.
import path from 'node:path';
import { BrowserWindow, dialog, shell } from 'electron';
import {
  channelOf, type EventName, type Events, type Project, type WindowState,
} from '../bridge';
import type { Anfra } from './anfra';
import { APP_URL } from './appPage';
import { findProject, type Projects } from './projects';
import { openProjectServer, ServerStartError, type ProjectServer } from './projectServer';

export class ProjectWindow {
  private static readonly all = new Set<ProjectWindow>();
  /** Servers that are stopping, which the app waits for before it quits. */
  private static readonly stopping = new Set<Promise<void>>();

  readonly window: BrowserWindow;
  private current: WindowState;
  /** The project's opening and its server. Each project opened gets its own; closing it aborts it. */
  private session: { abort: AbortController, server?: ProjectServer } | undefined;

  constructor (private readonly projects: Projects, private readonly anfra: Anfra) {
    this.current = { view: 'start', recent: projects.recent() };
    this.window = openAppWindow();
    ProjectWindow.all.add(this);
    this.window.on('closed', () => {
      ProjectWindow.all.delete(this);
      this.endSession();
    });
  }

  static of (window: BrowserWindow | null): ProjectWindow | undefined {
    return [...ProjectWindow.all].find((candidate) => candidate.window === window);
  }

  /** Resolves once every server that is stopping has stopped, or undefined when none is. */
  static serversStopped (): Promise<unknown> | undefined {
    return ProjectWindow.stopping.size ? Promise.all(ProjectWindow.stopping) : undefined;
  }

  get state (): WindowState { return this.current; }

  async choose (): Promise<void> {
    const { canceled, filePaths } = await dialog.showOpenDialog(this.window, {
      title: 'Open an anfra project', buttonLabel: 'Open', properties: ['openDirectory'],
    });
    if (!canceled) this.openProject(filePaths[0]);
  }

  openProject (dir: string): void {
    let project: Project;
    try {
      project = findProject(dir);
    } catch (err) {
      this.endSession();
      this.show({ view: 'start', recent: this.projects.recent(), problem: (err as Error).message });
      return;
    }
    const other = [...ProjectWindow.all].find((window) => window !== this && window.project?.dir === project.dir);
    if (other) {
      other.window.focus();
      return;
    }
    this.endSession();
    if (this.projects.isTrusted(project)) void this.start(project);
    else this.show({ view: 'trust', project });
  }

  trustProject (): void {
    if (this.current.view !== 'trust') return;
    this.projects.trust(this.current.project);
    void this.start(this.current.project);
  }

  retry (): void {
    if (this.current.view === 'failed') void this.start(this.current.project);
  }

  closeProject (): void {
    this.endSession();
    this.show({ view: 'start', recent: this.projects.recent() });
  }

  private get project (): Project | undefined {
    return this.current.view === 'start' ? undefined : this.current.project;
  }

  private async start (project: Project): Promise<void> {
    this.endSession();
    const abort = new AbortController();
    const session: NonNullable<typeof this.session> = { abort };
    this.session = session;
    this.projects.opened(project);
    this.show({ view: 'starting', project });
    // The project may have just been closed: its server still answers while it stops.
    const opening = Promise.resolve(ProjectWindow.serversStopped())
      .then(() => openProjectServer(this.anfra, project.dir, { signal: abort.signal }));
    // Quitting while it opens waits for the server it may have started to stop.
    abort.signal.addEventListener('abort', () => ProjectWindow.waitFor(opening.then((server) => server.stop(), () => {})));
    try {
      const server = await opening;
      if (abort.signal.aborted) return;
      session.server = server;
      this.show({ view: 'project', project, server: server.info });
      void server.crashed.then((log) => {
        if (!abort.signal.aborted) this.show({ view: 'failed', project, problem: "The project's server stopped", log });
      });
    } catch (err) {
      if (abort.signal.aborted) return;
      this.show({ view: 'failed', project, problem: (err as Error).message, log: err instanceof ServerStartError ? err.log : '' });
    }
  }

  private endSession (): void {
    this.session?.abort.abort();
    this.session = undefined;
  }

  private static waitFor (stopped: Promise<void>): void {
    ProjectWindow.stopping.add(stopped);
    void stopped.finally(() => ProjectWindow.stopping.delete(stopped));
  }

  private show (state: WindowState): void {
    this.current = state;
    if (this.window.isDestroyed()) return;
    this.window.setTitle('project' in state ? state.project.name : 'anfra');
    this.tell('window.state', state);
  }

  private tell<Name extends EventName> (name: Name, event: Events[Name]): void {
    this.window.webContents.send(channelOf(name), event);
  }
}

/** Opens a window on the app's page, which has the bridge. */
function openAppWindow (): BrowserWindow {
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
  window.once('ready-to-show', () => window.show());
  // The project's name, not the page's title.
  window.on('page-title-updated', (event) => event.preventDefault());
  // The app's page never goes elsewhere: a web link opens in the browser instead.
  window.webContents.setWindowOpenHandler(({ url }) => {
    if (/^https?:/.test(url)) void shell.openExternal(url);
    return { action: 'deny' };
  });
  window.webContents.on('will-navigate', (event) => event.preventDefault());
  void window.loadURL(APP_URL);
  return window;
}
