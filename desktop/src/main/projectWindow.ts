// A window and the project in it: what it shows, and the project's server and tabs while it is open.
import { randomUUID } from 'node:crypto';
import path from 'node:path';
import { BrowserWindow, dialog, shell } from 'electron';
import { allApps } from '@/lib/catalog';
import {
  channelOf, type Area, type EventName, type Events, type OpenTabs, type Project, type WindowState,
} from '../bridge';
import type { Anfra } from './anfra';
import { APP_URL } from './appPage';
import { followDataApps, listDataApps } from './dataApps';
import { DataAppViews } from './dataAppViews';
import { findProject, type Projects } from './projects';
import { openProjectServer, ServerStartError, type ProjectServer } from './projectServer';
import {
  withDataApp, withLabels, withoutTab, withTabAt,
} from './tabs';

/** A project's time open in the window, from its opening on. Closing it aborts it. */
interface Session { abort: AbortController, views?: DataAppViews }

export class ProjectWindow {
  private static readonly all = new Set<ProjectWindow>();
  /** Servers that are stopping, which the app waits for before it quits. */
  private static readonly stopping = new Set<Promise<void>>();

  readonly window: BrowserWindow;
  private current: WindowState;
  private session: Session | undefined;
  /** Where the page leaves room for a Data App. */
  private area: Area | undefined;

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

  openDataApp (dataAppPath: string): void {
    if (this.current.view !== 'project') return;
    const dataApp = allApps(this.current.dataApps).find((entry) => entry.path === dataAppPath);
    if (dataApp) this.showTabs(withDataApp(this.current, dataApp, randomUUID()));
  }

  showTab (id: string): void {
    if (this.current.view === 'project' && this.current.tabs.some((tab) => tab.id === id)) this.showTabs({ tabs: this.current.tabs, activeTab: id });
  }

  closeTab (id: string): void {
    if (this.current.view === 'project') this.showTabs(withoutTab(this.current, id));
  }

  /** Closes the tab that shows, or the window when it has none. */
  closeActiveTab (): void {
    if (this.current.view === 'project' && this.current.activeTab) this.closeTab(this.current.activeTab);
    else this.window.close();
  }

  showTabAt (step: 1 | -1): void {
    if (this.current.view === 'project') this.showTabs(withTabAt(this.current, step));
  }

  placeDataApp (area: Area | undefined): void {
    this.area = area;
    this.session?.views?.place(area);
  }

  private showTabs (open: OpenTabs): void {
    if (this.current.view !== 'project') return;
    this.session?.views?.show(open);
    this.show({ ...this.current, ...open });
  }

  private get project (): Project | undefined {
    return this.current.view === 'start' ? undefined : this.current.project;
  }

  private async start (project: Project): Promise<void> {
    this.endSession();
    const abort = new AbortController();
    const { signal } = abort;
    const session: Session = { abort };
    this.session = session;
    this.projects.opened(project);
    this.show({ view: 'starting', project });
    // The project may have just been closed: its server still answers while it stops.
    const opening = Promise.resolve(ProjectWindow.serversStopped())
      .then(() => openProjectServer(this.anfra, project.dir, { signal }));
    // Quitting while it opens waits for the server it may have started to stop.
    signal.addEventListener('abort', () => ProjectWindow.waitFor(opening.then((server) => server.stop(), () => {})));
    try {
      const server = await opening;
      signal.throwIfAborted();
      const dataApps = await listDataApps(server.url, signal);
      signal.throwIfAborted();
      session.views = new DataAppViews(this.window, server.url);
      session.views.place(this.area);
      this.show({ view: 'project', project, dataApps, tabs: [] });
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

  /** Keeps the project's Data Apps up to date, until its server stops, which the window then says. */
  private async follow (project: Project, server: ProjectServer, signal: AbortSignal): Promise<void> {
    const gone = followDataApps(server.url, {
      signal,
      onChange: (dataApps) => {
        if (this.current.view !== 'project' || signal.aborted) return;
        this.show({ ...this.current, dataApps, ...withLabels(this.current, dataApps) });
      },
    });
    // One the app started tells its log as it stops, just after it stops answering.
    const log = await Promise.race([server.crashed, gone.then(() => (server.startedByApp ? server.crashed : ''))]);
    if (signal.aborted) return;
    this.endSession();
    this.show({ view: 'failed', project, title: `The server of ${project.name} stopped`, log });
  }

  private endSession (): void {
    this.session?.views?.closeAll();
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
