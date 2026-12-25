// A window and the project in it: what it shows, and the project's server and chat while it is open.
import { randomUUID } from 'node:crypto';
import path from 'node:path';
import { BrowserWindow, dialog, shell } from 'electron';
import {
  allApps, findApp, pathFromLocation, type CatalogEntry,
} from '@/lib/catalog';
import {
  channelOf, type Area, type ChatEvent, type EventName, type Events, type FormAnswers, type ListedChat, type OpenChat,
  type Project, type WindowState,
} from '../bridge';
import type { AgentCommand } from './agentSession';
import type { Anfra } from './anfra';
import { APP_URL } from './appPage';
import { Chat, type EarlierChat } from './chat';
import { CdpError } from './dataAppDebugger';
import { followDataApps, listDataApps } from './dataApps';
import { DataAppView } from './dataAppView';
import { withNewDataApp } from './linking';
import { ProjectMemory } from './projectMemory';
import { findProject, type Projects } from './projects';
import { openProjectServer, ServerStartError, type ProjectServer } from './projectServer';

/** A project's time open in the window, from its opening on. Closing it aborts it. */
interface Session {
  abort: AbortController;
  memory: ProjectMemory;
  serverUrl?: string;
  view?: DataAppView;
  /** The chat that shows, once it has begun. No other has an agent. */
  chat?: Chat;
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
  /** Whether a question to the user is open. */
  private asking = false;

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
    this.window.on('close', (event) => {
      if (!this.session?.chat?.working) return;
      event.preventDefault();
      void this.mayStopAgent('close').then((may) => { if (may) this.window.destroy(); });
    });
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

  /**
   * Asks about each agent that hasn't finished, and resolves to whether the app may quit. Undefined when there
   * is none to ask about.
   */
  static mayQuit (): Promise<boolean> | undefined {
    const working = [...ProjectWindow.all].filter(({ session }) => session?.chat?.working);
    if (!working.length) return undefined;
    return (async () => {
      for (const window of working) if (!await window.mayStopAgent('quit')) return false;
      for (const { window } of working) if (!window.isDestroyed()) window.destroy(); // a close would ask again
      return true;
    })();
  }

  get state (): WindowState { return this.current; }

  /** The projects opened before, the last one first, without the one in this window. */
  otherProjects (): Project[] {
    return this.projects.recent().filter(({ dir }) => dir !== this.project?.dir);
  }

  async choose (): Promise<void> {
    const { canceled, filePaths } = await dialog.showOpenDialog(this.window, {
      title: 'Open an anfra project', buttonLabel: 'Open', properties: ['openDirectory'],
    });
    if (!canceled) this.openProject(filePaths[0]);
  }

  /**
   * Opens the project in `dir`: here on the start screen, else in a new window, because a window that has a
   * project keeps it. If a window already has this one, that window comes to the front instead.
   */
  openProject (dir: string): void {
    let project: Project;
    try {
      project = findProject(dir);
    } catch (err) {
      this.windowToOpenIn().show({ view: 'start', recent: this.projects.recent(), problem: (err as Error).message });
      return;
    }
    const open = [...ProjectWindow.all].find((window) => window.project?.dir === project.dir);
    if (open) {
      if (open.window.isMinimized()) open.window.restore();
      open.window.focus();
      return;
    }
    const target = this.windowToOpenIn();
    if (this.projects.isTrusted(project)) void target.start(project);
    else target.show({ view: 'trust', project });
  }

  private windowToOpenIn (): ProjectWindow {
    return this.project ? new ProjectWindow(this.projects, this.anfra, this.agentCommand, this.dataDir) : this;
  }

  trustProject (): void {
    if (this.current.view !== 'trust') return;
    this.projects.trust(this.current.project);
    void this.start(this.current.project);
  }

  retry (): void {
    if (this.current.view === 'failed') void this.start(this.current.project);
  }

  async closeProject (): Promise<void> {
    const { session } = this;
    if (!await this.mayStopAgent('close') || this.session !== session) return;
    this.endSession();
    this.show({ view: 'start', recent: this.projects.recent() });
  }

  async openDataApp (dataAppPath: string): Promise<void> {
    const { session, openChat } = this;
    if (this.current.view !== 'project' || !session || openChat?.path === dataAppPath) return;
    if (!allApps(this.current.dataApps).some((entry) => entry.path === dataAppPath)) return;
    await this.switchTo(session.memory.chats.find((chat) => chat.path === dataAppPath) ?? { id: randomUUID(), path: dataAppPath });
  }

  /** The chats about the Data App that shows, the last used first. In a chat without one, those that have none either. */
  listChats (): ListedChat[] {
    const { session, openChat } = this;
    if (!session || !openChat) return [];
    return session.memory.chats.filter((chat) => chat.path === openChat.path)
      .map((chat) => ({ ...chat, at: session.memory.lastEventAt(chat.id) }));
  }

  /** Shows one of the project's chats, and its Data App. */
  async showChat (id: string): Promise<void> {
    const chat = this.session?.memory.chats.find((candidate) => candidate.id === id);
    if (chat && this.openChat?.id !== id) await this.switchTo(chat);
  }

  /** Shows a new chat about the same Data App, unless the one that shows is still new. */
  async startAfresh (): Promise<void> {
    const { openChat } = this;
    if (openChat && this.chatOf(openChat.id)) await this.switchTo({ id: randomUUID(), path: openChat.path });
  }

  /** Shows only a new chat, which will make its Data App. */
  async newDataApp (): Promise<void> {
    if (this.current.view !== 'project') return;
    const { openChat } = this;
    const isNew = openChat && !openChat.path && !this.chatOf(openChat.id);
    if (!isNew) await this.switchTo({ id: randomUUID() });
    this.window.webContents.focus(); // a Data App may have the keyboard, and the user types in the chat next
  }

  /** Shows the chat instead of the one that shows, whose agent stops. The user may be asked first, and stay. */
  private async switchTo (next: OpenChat): Promise<void> {
    const { session, openChat: left } = this;
    if (!session || !await this.mayStopAgent('switch')) return;
    // While the user was asked, the project may have closed, or another chat been opened.
    if (this.session !== session || this.openChat?.id !== left?.id) return;
    ProjectWindow.closeChat(session);
    this.showProject({ chat: next });
  }

  /** Asks the user before `action` stops the agent, unless it has finished. */
  private async mayStopAgent (action: 'switch' | 'close' | 'quit'): Promise<boolean> {
    if (!this.session?.chat?.working) return true;
    return this.confirm({
      message: "Claude Code hasn't finished",
      detail: `If you ${action} now, it stops, and its changes may be incomplete. You can go on with this chat later.`,
      buttons: [`Stop and ${action}`, 'Keep working'],
    });
  }

  /** Whether the user picks the first of the two buttons. While one question is open, the answer to another is no. */
  private async confirm (question: { message: string, detail: string, buttons: [string, string] }): Promise<boolean> {
    if (this.asking) return false;
    this.asking = true;
    if (this.window.isMinimized()) this.window.restore();
    try {
      const { response } = await dialog.showMessageBox(this.window, {
        type: 'question', ...question, defaultId: 1, cancelId: 1,
      });
      return response === 0;
    } finally {
      this.asking = false;
    }
  }

  showFile (filePath: string): void {
    if (this.current.view !== 'project') return;
    const { dir } = this.current.project;
    const file = path.resolve(dir, filePath);
    if (!file.startsWith(dir + path.sep)) return;
    const dataApp = allApps(this.current.dataApps).find((entry) => path.join(dir, 'apps', entry.path) === file);
    if (dataApp) void this.openDataApp(dataApp.path);
    else shell.showItemInFolder(file); // never opened: the agent wrote the link, and opening a file can run it
  }

  /** Opens a web link in the browser, but a Data App of the project in the window. */
  private openLink (url: string): void {
    if (!/^https?:/.test(url)) return;
    const { origin, pathname } = new URL(url.replace('//localhost:', '//127.0.0.1:'));
    const urlPath = origin === this.session?.serverUrl ? pathFromLocation(pathname) : undefined;
    const dataApp = urlPath && this.current.view === 'project' ? findApp(this.current.dataApps, urlPath) : undefined;
    if (dataApp) void this.openDataApp(dataApp.path);
    else void shell.openExternal(url);
  }

  private get openChat (): OpenChat | undefined { return this.current.view === 'project' ? this.current.chat : undefined; }

  chatEvents (id: string): ChatEvent[] { return this.chatOf(id)?.events ?? []; }

  /** Sends a message in the chat, which begins with the first one. */
  sendMessage (id: string, text: string): void {
    const { session } = this;
    if (!session || this.current.view !== 'project' || this.openChat?.id !== id) return;
    // The first message names the chat until the agent does.
    const openChat = { ...this.openChat, title: this.openChat.title ?? text.split('\n', 1)[0] };
    const chat = this.chatOf(id) ?? this.newChat(session, this.current.project, id);
    session.memory.keepChat({ ...openChat, sessionId: session.memory.sessionOf(id) });
    this.showProject({ chat: openChat });
    void chat.send(text, openChat.path && path.join(this.current.project.dir, 'apps', openChat.path));
  }

  /** The chat that shows, with what happened in it before. Undefined when it hasn't begun, or `id` is another's. */
  private chatOf (id: string): Chat | undefined {
    const { session } = this;
    if (!session || this.current.view !== 'project' || this.openChat?.id !== id) return undefined;
    if (session.chat) return session.chat;
    const events = session.memory.eventsOf(id);
    return events.length ? this.newChat(session, this.current.project, id, { events, sessionId: session.memory.sessionOf(id) }) : undefined;
  }

  private newChat (session: Session, project: Project, id: string, earlier?: EarlierChat): Chat {
    const chat: Chat = new Chat(async () => {
      await ProjectWindow.allStopped(); // the user may have just left this chat: its agent still has the session
      return this.agentCommand(project.dir);
    }, {
      onEvent: (event, at) => {
        session.memory.addEvent(id, event);
        this.tell('chat.event', { chat: id, at, event });
        if (event.type === 'turnEnded' || event.type === 'turnFailed') session.view?.endDebugging();
      },
      onSession: (sessionId) => session.memory.keepChat({ ...this.openChat, id, sessionId }),
      onTitle: (title) => this.showProject({ chat: { ...this.openChat, id, title } }),
      onCdpCommand: async (command) => {
        // An agent that is stopping must not reach the Data App that shows next.
        if (session.chat !== chat || !session.view) throw new CdpError('This chat is closed.');
        return session.view.debug(command);
      },
    }, earlier);
    session.chat = chat;
    return chat;
  }

  stopTurn (id: string): void { void this.chatOf(id)?.stop(); }

  answerPermission (id: string, requestId: string, optionId: string): void { this.chatOf(id)?.answerPermission(requestId, optionId); }

  answerQuestions (id: string, requestId: string, answers: FormAnswers): void { this.chatOf(id)?.answerQuestions(requestId, answers); }

  placeDataApp (area: Area | undefined): void {
    this.area = area;
    this.session?.view?.place(area);
  }

  /** Shows the project with what changed in it, and remembers the chat that shows. */
  private showProject (changed: { dataApps?: CatalogEntry[], chat?: OpenChat }): void {
    if (this.current.view !== 'project') return;
    const next = { ...this.current, ...changed };
    this.session?.view?.show(next.chat?.path);
    this.session?.memory.keepOpenChat(next.chat);
    this.show(next);
  }

  private get project (): Project | undefined {
    return this.current.view === 'start' ? undefined : this.current.project;
  }

  private async start (project: Project): Promise<void> {
    this.endSession();
    const abort = new AbortController();
    const { signal } = abort;
    const session: Session = { abort, memory: new ProjectMemory(this.dataDir, project) };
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
      this.current = { view: 'project', project, dataApps };
      this.showProject({ chat: session.memory.openChat });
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
        const { chat, dataApps: before } = this.current;
        this.showProject({ dataApps, chat: chat && this.session?.chat?.justWorked ? withNewDataApp(chat, before, dataApps) : chat });
      },
    });
    // One the app started tells its log as it stops, just after it stops answering.
    const log = await Promise.race([server.crashed, gone.then(() => (server.startedByApp ? server.crashed : ''))]);
    if (signal.aborted) return;
    this.endSession();
    this.show({ view: 'failed', project, title: `The server of ${project.name} stopped`, log });
  }

  private endSession (): void {
    const { session } = this;
    this.session = undefined;
    if (!session) return;
    session.view?.close();
    ProjectWindow.closeChat(session);
    session.abort.abort();
  }

  private static closeChat (session: Session): void {
    if (session.chat) ProjectWindow.waitFor(session.chat.close());
    session.chat = undefined;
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
