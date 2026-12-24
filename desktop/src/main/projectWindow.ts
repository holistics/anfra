// A window and the project in it: what it shows, and the project's server and tabs while it is open.
import { randomUUID } from 'node:crypto';
import path from 'node:path';
import { BrowserWindow, dialog, shell } from 'electron';
import { allApps, findApp, pathFromLocation } from '@/lib/catalog';
import {
  channelOf, type Area, type ChatEvent, type EventName, type Events, type FormAnswers, type Project, type WindowState,
} from '../bridge';
import type { AgentCommand } from './agentSession';
import type { Anfra } from './anfra';
import { APP_URL } from './appPage';
import { Chat, type EarlierChat } from './chat';
import { CdpError } from './dataAppDebugger';
import { followDataApps, listDataApps } from './dataApps';
import { DataAppViews } from './dataAppViews';
import { withDataApps, withLink, withoutLink, type Links, type Maker } from './linking';
import { ProjectMemory } from './projectMemory';
import { findProject, type Projects } from './projects';
import { openProjectServer, ServerStartError, type ProjectServer } from './projectServer';
import {
  withDataApp, withLabels, withNewTab, withoutTab, withTabAt,
} from './tabs';

/** A project's time open in the window, from its opening on. Closing it aborts it. */
interface Session {
  abort: AbortController;
  memory: ProjectMemory;
  serverUrl?: string;
  views?: DataAppViews;
  /** The chats begun in the tabs open now, by their tab's id. */
  chats: Map<string, Chat>;
}

export class ProjectWindow {
  private static readonly all = new Set<ProjectWindow>();
  /** Servers and agents that are stopping, which the app waits for before it quits. */
  private static readonly stopping = new Set<Promise<void>>();

  readonly window: BrowserWindow;
  private current: WindowState;
  private session: Session | undefined;
  /** Where the page leaves room for a Data App. */
  private area: Area | undefined;

  /** `agentCommand` is how to run the agent in a project's folder. */
  constructor (
    private readonly projects: Projects,
    private readonly anfra: Anfra,
    private readonly agentCommand: (dir: string) => Promise<AgentCommand>,
    /** The app's data folder. */
    private readonly dataDir: string,
  ) {
    this.current = { view: 'start', recent: projects.recent() };
    this.window = openAppWindow((url) => this.openLink(url));
    ProjectWindow.all.add(this);
    this.window.on('closed', () => {
      ProjectWindow.all.delete(this);
      this.endSession();
    });
  }

  static of (window: BrowserWindow | null): ProjectWindow | undefined {
    return [...ProjectWindow.all].find((candidate) => candidate.window === window);
  }

  /** Tells every window's page. */
  static tellAll<Name extends EventName> (name: Name, event: Events[Name]): void {
    for (const window of ProjectWindow.all) window.tell(name, event);
  }

  /** Resolves once every server and agent that is stopping has stopped, or undefined when none is. */
  static allStopped (): Promise<unknown> | undefined {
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
    if (!dataApp) return;
    // A tab has the id of its chat, so the one it had before comes back with it.
    const id = this.session?.memory.chatOf(dataAppPath) ?? randomUUID();
    const unclaimed = this.current.unclaimed.filter(({ path: asked }) => asked !== dataAppPath);
    this.showTabs({ ...this.current, unclaimed, ...withDataApp(this.current, dataApp, id) });
  }

  showFile (filePath: string): void {
    if (this.current.view !== 'project') return;
    const { dir } = this.current.project;
    const file = path.resolve(dir, filePath);
    if (!file.startsWith(dir + path.sep)) return;
    const dataApp = allApps(this.current.dataApps).find((entry) => dataAppFile({ dir }, entry.path) === file);
    if (dataApp) this.openDataApp(dataApp.path);
    else shell.showItemInFolder(file); // never opened: the agent wrote the link, and opening a file can run it
  }

  /** Opens a web link in the browser, but a Data App of the project in its tab. */
  private openLink (url: string): void {
    if (!/^https?:/.test(url)) return;
    const { origin, pathname } = new URL(url.replace('//localhost:', '//127.0.0.1:'));
    const urlPath = origin === this.session?.serverUrl ? pathFromLocation(pathname) : undefined;
    const dataApp = urlPath && this.current.view === 'project' ? findApp(this.current.dataApps, urlPath) : undefined;
    if (dataApp) this.openDataApp(dataApp.path);
    else void shell.openExternal(url);
  }

  /** Opens a tab with only a chat, for a new Data App. */
  newTab (): void {
    if (this.current.view !== 'project') return;
    this.showTabs(withNewTab(this.current, randomUUID()));
    this.window.webContents.focus(); // a Data App may have the keyboard, and the user types in the chat next
  }

  /** Takes the user's answer to whether a tab's chat made a new Data App. */
  answerUnclaimed (tab: string, dataAppPath: string, made: boolean): void {
    if (this.current.view !== 'project') return;
    const asked = this.current.unclaimed.find((dataApp) => dataApp.path === dataAppPath);
    if (asked) this.showTabs(made ? withLink(this.current, tab, asked) : withoutLink(this.current, tab, dataAppPath));
  }

  showTab (id: string): void {
    if (this.current.view === 'project' && this.current.tabs.some((tab) => tab.id === id)) this.showTabs({ activeTab: id });
  }

  async closeTab (id: string): Promise<void> {
    const { session } = this;
    if (this.current.view !== 'project' || !session) return;
    const chat = session.chats.get(id);
    const isOnlyChat = () => this.current.view === 'project' && this.current.tabs.some((tab) => tab.id === id && !tab.path);
    if (chat && isOnlyChat() && !await this.mayForgetChat()) return;
    // The project may have closed, or the chat made its Data App, while the user was asked.
    if (this.session !== session || this.current.view !== 'project') return;
    if (isOnlyChat()) session.memory.forgetChat(id);
    this.showTabs(withoutTab(this.current, id));
    session.chats.delete(id);
    if (chat) ProjectWindow.waitFor(chat.close());
  }

  // Only its Data App leads back to a chat.
  private async mayForgetChat (): Promise<boolean> {
    const { response } = await dialog.showMessageBox(this.window, {
      type: 'question',
      message: 'Close this chat?',
      detail: "It has no Data App yet, so you can't open it again.",
      buttons: ['Close chat', 'Cancel'],
      defaultId: 1,
      cancelId: 1,
    });
    return response === 0;
  }

  chatEvents (tab: string): ChatEvent[] { return this.chatOf(tab)?.events ?? []; }

  /** Sends a message in a tab's chat, which begins with the first one. */
  sendMessage (tab: string, text: string): void {
    const { session } = this;
    if (!session || this.current.view !== 'project' || !this.current.tabs.some(({ id }) => id === tab)) return;
    const dataAppPath = this.dataAppPathOf(tab);
    const chat = this.chatOf(tab) ?? this.newChat(session, this.current.project, tab);
    session.memory.keepChat({ id: tab, path: dataAppPath, sessionId: session.memory.sessionOf(tab) });
    void chat.send(text, dataAppPath && dataAppFile(this.current.project, dataAppPath));
  }

  /** The chat of an open tab, with what happened in it before, or undefined when it hasn't begun. */
  private chatOf (tab: string): Chat | undefined {
    const { session } = this;
    if (!session || this.current.view !== 'project' || !this.current.tabs.some(({ id }) => id === tab)) return undefined;
    const open = session.chats.get(tab);
    if (open) return open;
    const events = session.memory.eventsOf(tab);
    return events.length ? this.newChat(session, this.current.project, tab, { events, sessionId: session.memory.sessionOf(tab) }) : undefined;
  }

  private newChat (session: Session, project: Project, tab: string, earlier?: EarlierChat): Chat {
    const chat = new Chat(async () => {
      await ProjectWindow.allStopped(); // the tab may have just been closed: its agent still has the session
      return this.agentCommand(project.dir);
    }, {
      onEvent: (event, at) => {
        session.memory.addEvent(tab, event);
        this.tell('chat.event', { tab, at, event });
        if (event.type === 'turnEnded' || event.type === 'turnFailed') session.views?.endDebugging(tab);
      },
      onSession: (sessionId) => session.memory.keepChat({ id: tab, path: this.dataAppPathOf(tab), sessionId }),
      onTitle: (title) => this.nameChat(tab, title),
      onCdpCommand: async (command) => {
        if (!session.views) throw new CdpError('The project is closed.');
        return session.views.debug(tab, command);
      },
    }, earlier);
    session.chats.set(tab, chat);
    return chat;
  }

  private dataAppPathOf (tab: string): string | undefined {
    return this.current.view === 'project' ? this.current.tabs.find(({ id }) => id === tab)?.path : undefined;
  }

  /** Names a tab after its chat, until it has a Data App to be named after. */
  private nameChat (tab: string, label: string): void {
    if (this.current.view !== 'project') return;
    this.showTabs({ tabs: this.current.tabs.map((open) => (open.id === tab && !open.path ? { ...open, label } : open)) });
  }

  stopTurn (tab: string): void { void this.session?.chats.get(tab)?.stop(); }

  answerPermission (tab: string, id: string, optionId: string): void { this.session?.chats.get(tab)?.answerPermission(id, optionId); }

  answerQuestions (tab: string, id: string, answers: FormAnswers): void { this.session?.chats.get(tab)?.answerQuestions(id, answers); }

  /** Closes the tab that shows, or the window when it has none. */
  closeActiveTab (): void {
    if (this.current.view === 'project' && this.current.activeTab) void this.closeTab(this.current.activeTab);
    else this.window.close();
  }

  showTabAt (step: 1 | -1): void {
    if (this.current.view === 'project') this.showTabs(withTabAt(this.current, step));
  }

  placeDataApp (area: Area | undefined): void {
    this.area = area;
    this.session?.views?.place(area);
  }

  private showTabs (changed: Partial<Links>): void {
    if (this.current.view !== 'project') return;
    const next = { ...this.current, ...changed };
    this.session?.views?.show(next);
    this.session?.memory.keepTabs(next);
    this.show(next);
  }

  private get project (): Project | undefined {
    return this.current.view === 'start' ? undefined : this.current.project;
  }

  private async start (project: Project): Promise<void> {
    this.endSession();
    const abort = new AbortController();
    const { signal } = abort;
    const session: Session = { abort, memory: new ProjectMemory(this.dataDir, project), chats: new Map() };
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
      session.views = new DataAppViews(this.window, server.url);
      session.views.place(this.area);
      this.current = { view: 'project', project, dataApps, unclaimed: [], tabs: [] };
      this.showTabs(withLabels(session.memory.openTabs, dataApps));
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
        this.showTabs(withDataApps(this.current, dataApps, this.makers(project)));
      },
    });
    // One the app started tells its log as it stops, just after it stops answering.
    const log = await Promise.race([server.crashed, gone.then(() => (server.startedByApp ? server.crashed : ''))]);
    if (signal.aborted) return;
    this.endSession();
    this.show({ view: 'failed', project, title: `The server of ${project.name} stopped`, log });
  }

  /** The open chats, as the makers of a Data App that is new. */
  private makers (project: Project): Maker[] {
    return [...this.session?.chats ?? []].map(([tab, chat]) => ({
      tab, working: chat.justWorked, wrote: (dataAppPath) => chat.wrote(dataAppFile(project, dataAppPath)),
    }));
  }

  private endSession (): void {
    this.session?.views?.closeAll();
    for (const chat of this.session?.chats.values() ?? []) ProjectWindow.waitFor(chat.close());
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
    if (!this.window.isDestroyed()) this.window.webContents.send(channelOf(name), event);
  }
}

const dataAppFile = ({ dir }: Pick<Project, 'dir'>, dataAppPath: string): string => path.join(dir, 'apps', dataAppPath);

/** Opens a window on the app's page, which has the bridge. `onLink` is told of a link followed there. */
function openAppWindow (onLink: (url: string) => void): BrowserWindow {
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
  // The app's page never goes elsewhere.
  window.webContents.setWindowOpenHandler(({ url }) => {
    onLink(url);
    return { action: 'deny' };
  });
  window.webContents.on('will-navigate', (event) => event.preventDefault());
  void window.loadURL(APP_URL);
  return window;
}
