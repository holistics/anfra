// The window of a project: what it shows, and the project's server while it is open.
import path from 'node:path';
import { type BrowserWindow, shell, type WebContents } from 'electron';
import {
  allApps, findApp, pathFromLocation, type CatalogEntry,
} from '@/lib/catalog';
import type { DataAppCommand } from '@/lib/dataAppCommands';
import {
  channelOf, type Area, type EventName, type Events, type Project, type WindowState,
} from '../bridge';
import type { Anfra } from './anfra';
import { openAppWindow } from './appWindow';
import { followDataApps, listDataApps } from './dataApps';
import { DataAppView } from './dataAppView';
import { PaletteView } from './paletteView';
import type { Projects } from './projects';
import { openProjectServer, ServerStartError, type ProjectServer } from './projectServer';

/** A project's time open in the window, from its opening on. Closing it aborts it. */
interface Session { abort: AbortController, serverUrl?: string, view?: DataAppView }

export class ProjectWindow {
  private static readonly all = new Set<ProjectWindow>();
  /** Servers that are stopping, which the app waits for before it quits. */
  private static readonly stopping = new Set<Promise<void>>();

  readonly window: BrowserWindow;
  private current: Exclude<WindowState, { view: 'start' }>;
  private session: Session | undefined;
  private readonly palette: PaletteView;
  /** Where the page leaves room for a Data App. */
  private area: Area | undefined;

  /** Opens the project. */
  constructor (
    project: Project,
    private readonly projects: Projects,
    private readonly anfra: Anfra,
  ) {
    this.current = { view: 'starting', project };
    this.window = openAppWindow({
      width: 1440, height: 900, minWidth: 900, minHeight: 560, title: project.name,
    }, (url) => this.openLink(url));
    this.palette = new PaletteView(this.window);
    ProjectWindow.all.add(this);
    this.window.on('closed', () => {
      ProjectWindow.all.delete(this);
      this.palette.close();
      this.endSession();
    });
    void this.start(project);
  }

  static of (window: BrowserWindow | null): ProjectWindow | undefined {
    return [...ProjectWindow.all].find((candidate) => candidate.window === window);
  }

  /** The window whose page, or whose command palette, `contents` is. */
  static withPage (contents: WebContents): ProjectWindow | undefined {
    return [...ProjectWindow.all].find(({ window, palette }) => (!window.isDestroyed() && window.webContents === contents) || palette.has(contents));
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

  /** The projects opened before, the last one first, without the one in this window. */
  otherProjects (): Project[] {
    return this.projects.recent().filter(({ dir }) => dir !== this.project.dir);
  }

  retry (): void {
    if (this.current.view === 'failed') void this.start(this.current.project);
  }

  /** Shows the Data App instead of the one that shows. */
  openDataApp (dataAppPath: string): void {
    if (this.current.view !== 'project') return;
    if (allApps(this.current.dataApps).some((entry) => entry.path === dataAppPath)) this.showProject({ openDataApp: dataAppPath });
  }

  /** The commands of the Data App that shows. */
  async dataAppCommands (): Promise<DataAppCommand[]> { return await this.session?.view?.commands() ?? []; }

  runDataAppCommand (command: string): void { this.session?.view?.run(command); }

  toggleSidebar (): void { this.tell('sidebar.toggle', undefined); }

  /** Opens the command palette, or closes it. Only an open project has one. */
  togglePalette (): void { if (this.current.view === 'project') this.palette.toggle(); }

  closePalette (): void { this.palette.close(); }

  showFile (filePath: string): void {
    if (this.current.view !== 'project') return;
    const { dir } = this.current.project;
    const file = path.resolve(dir, filePath);
    if (!file.startsWith(dir + path.sep)) return;
    const dataApp = allApps(this.current.dataApps).find((entry) => path.join(dir, 'apps', entry.path) === file);
    if (dataApp) this.openDataApp(dataApp.path);
    else shell.showItemInFolder(file); // never opened: the agent wrote the link, and opening a file can run it
  }

  /** Opens a web link in the browser, but a Data App of the project in the window. */
  private openLink (url: string): void {
    if (!/^https?:/.test(url)) return;
    const { origin, pathname } = new URL(url.replace('//localhost:', '//127.0.0.1:'));
    const urlPath = origin === this.session?.serverUrl ? pathFromLocation(pathname) : undefined;
    const dataApp = urlPath && this.current.view === 'project' ? findApp(this.current.dataApps, urlPath) : undefined;
    if (dataApp) this.openDataApp(dataApp.path);
    else void shell.openExternal(url);
  }

  placeDataApp (area: Area | undefined): void {
    this.area = area;
    this.session?.view?.place(area);
  }

  /** Shows the project with what changed in it. */
  private showProject (changed: { dataApps?: CatalogEntry[], openDataApp?: string }): void {
    if (this.current.view !== 'project') return;
    const next = { ...this.current, ...changed };
    this.session?.view?.show(next.openDataApp);
    this.show(next);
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
      const dataApps = await listDataApps(server.url, signal);
      signal.throwIfAborted();
      session.serverUrl = server.url;
      session.view = new DataAppView(this.window, server.url);
      session.view.place(this.area);
      this.show({ view: 'project', project, dataApps });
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
      onChange: (dataApps) => { if (!signal.aborted) this.showProject({ dataApps }); },
    });
    // One the app started tells its log as it stops, just after it stops answering.
    const log = await Promise.race([server.crashed, gone.then(() => (server.startedByApp ? server.crashed : ''))]);
    if (signal.aborted) return;
    this.endSession();
    this.show({ view: 'failed', project, title: `The server of ${project.name} stopped`, log });
  }

  private endSession (): void {
    this.session?.view?.close();
    this.session?.abort.abort();
    this.session = undefined;
  }

  private static waitFor (stopped: Promise<void>): void {
    ProjectWindow.stopping.add(stopped);
    void stopped.finally(() => ProjectWindow.stopping.delete(stopped));
  }

  private show (state: ProjectWindow['current']): void {
    this.current = state;
    if (state.view !== 'project') this.palette.close();
    if (this.window.isDestroyed()) return;
    this.tell('window.state', state);
  }

  private tell<Name extends EventName> (name: Name, event: Events[Name]): void {
    if (!this.window.isDestroyed()) this.window.webContents.send(channelOf(name), event);
  }
}
