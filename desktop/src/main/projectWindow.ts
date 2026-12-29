// The window of a project: what it shows, and the project's server while it is open.
import { type BrowserWindow, shell } from 'electron';
import {
  channelOf, type EventName, type Events, type Project, type WindowState,
} from '../bridge';
import type { Anfra } from './anfra';
import { openAppWindow } from './appWindow';
import type { Projects } from './projects';
import { openProjectServer, ServerStartError, type ProjectServer } from './projectServer';

/** A project's time open in the window, from its opening on. Closing it aborts it. */
interface Session { abort: AbortController }

export class ProjectWindow {
  private static readonly all = new Set<ProjectWindow>();
  /** Servers that are stopping, which the app waits for before it quits. */
  private static readonly stopping = new Set<Promise<void>>();

  readonly window: BrowserWindow;
  private current: Exclude<WindowState, { view: 'start' }>;
  private session: Session | undefined;

  /** Opens the project. */
  constructor (
    project: Project,
    private readonly projects: Projects,
    private readonly anfra: Anfra,
  ) {
    this.current = { view: 'starting', project };
    this.window = openAppWindow({
      width: 1440, height: 900, minWidth: 900, minHeight: 560, title: project.name,
    }, openLink);
    ProjectWindow.all.add(this);
    this.window.on('closed', () => {
      ProjectWindow.all.delete(this);
      this.endSession();
    });
    void this.start(project);
  }

  static of (window: BrowserWindow | null): ProjectWindow | undefined {
    return [...ProjectWindow.all].find((candidate) => candidate.window === window);
  }

  /** The window that has the project, if one does. */
  static with (project: Project): ProjectWindow | undefined {
    return [...ProjectWindow.all].find((candidate) => candidate.project.dir === project.dir);
  }

  /** Resolves once every server that is stopping has stopped, or undefined when none is. */
  static allStopped (): Promise<unknown> | undefined {
    return ProjectWindow.stopping.size ? Promise.all(ProjectWindow.stopping) : undefined;
  }

  get state (): WindowState { return this.current; }

  retry (): void {
    if (this.current.view === 'failed') void this.start(this.current.project);
  }

  private get project (): Project { return this.current.project; }

  private async start (project: Project): Promise<void> {
    this.endSession();
    const abort = new AbortController();
    const { signal } = abort;
    const session: Session = { abort };
    this.session = session;
    this.projects.opened(project);
    this.show({ view: 'starting', project });
    // The project may have just been closed: its server still answers while it stops.
    const opening = Promise.resolve(ProjectWindow.allStopped())
      .then(() => openProjectServer(this.anfra, project.dir, { signal }));
    // Quitting while it opens waits for the server it may have started to stop.
    signal.addEventListener('abort', () => ProjectWindow.waitFor(opening.then((server) => server.stop(), () => {})));
    try {
      const server = await opening;
      signal.throwIfAborted();
      this.show({ view: 'project', project });
      void this.follow(project, server, signal);
    } catch (err) {
      if (signal.aborted) return;
      this.endSession();
      this.show({
        view: 'failed',
        project,
        title: `Couldn't open ${project.name}`,
        problem: (err as Error).message,
        log: err instanceof ServerStartError ? err.log : '',
      });
    }
  }

  /** Waits until the project's server stops by itself, which the window then says. */
  private async follow (project: Project, server: ProjectServer, signal: AbortSignal): Promise<void> {
    const log = await server.crashed;
    if (signal.aborted) return;
    this.endSession();
    this.show({ view: 'failed', project, title: `The server of ${project.name} stopped`, log });
  }

  private endSession (): void {
    this.session?.abort.abort();
    this.session = undefined;
  }

  private static waitFor (stopped: Promise<void>): void {
    ProjectWindow.stopping.add(stopped);
    void stopped.finally(() => ProjectWindow.stopping.delete(stopped));
  }

  private show (state: ProjectWindow['current']): void {
    this.current = state;
    if (this.window.isDestroyed()) return;
    this.tell('window.state', state);
  }

  private tell<Name extends EventName> (name: Name, event: Events[Name]): void {
    if (!this.window.isDestroyed()) this.window.webContents.send(channelOf(name), event);
  }
}

/** Opens a web link in the browser. */
function openLink (url: string): void {
  if (/^https?:/.test(url)) void shell.openExternal(url);
}
