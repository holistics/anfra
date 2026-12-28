// The window of a project: what it shows, and the project's server and chat while it is open.
import { randomUUID } from 'node:crypto';
import path from 'node:path';
import { type BrowserWindow, dialog, shell, type WebContents } from 'electron';
import {
  allApps, findApp, pathFromLocation, type CatalogEntry,
} from '@/lib/catalog';
import type { DataAppCommand } from '@/lib/dataAppCommands';
import {
  channelOf, type Area, type ChatEvent, type EventName, type Events, type FormAnswers, type ListedChat, type OpenChat,
  type Project, type WindowState,
} from '../bridge';
import type { AgentCommand } from './agentSession';
import type { Anfra } from './anfra';
import { openAppWindow } from './appWindow';
import { Chat, type EarlierChat } from './chat';
import { CdpError } from './dataAppDebugger';
import { followDataApps, listDataApps } from './dataApps';
import { DataAppView } from './dataAppView';
import { deleteDataSource } from './dataSources';
import { withNewDataApp } from './linking';
import { PaletteView } from './paletteView';
import { ProjectMemory } from './projectMemory';
import type { Projects } from './projects';
import { openProjectServer, ServerStartError, type ProjectServer } from './projectServer';

/** A project's time open in the window, from its opening on. Closing it aborts it. */
interface Session {
  abort: AbortController;
  memory: ProjectMemory;
  server?: ProjectServer;
  /** Stops following the server, before the app stops it to start another. */
  leaveServer?: AbortController;
  view?: DataAppView;
  /** The chat that shows, once it has begun. No other has an agent. */
  chat?: Chat;
  /** Gives up the sign-in that waits for the user's browser. */
  signingIn?: AbortController;
}

export class ProjectWindow {
  private static readonly all = new Set<ProjectWindow>();
  /** Servers and agents that are stopping, which the app waits for before it quits. */
  private static readonly stopping = new Set<Promise<void>>();

  readonly window: BrowserWindow;
  private current: Exclude<WindowState, { view: 'start' }>;
  private session: Session | undefined;
  private readonly palette: PaletteView;
  /** Where the page leaves room for a Data App, or last did. */
  private area: Area | undefined;
  private hasRoom = false;
  /** Whether a question to the user is open. */
  private asking = false;

  /** Opens the project. `agentCommand` is how to run the agent in a project's folder. */
  constructor (
    project: Project,
    private readonly projects: Projects,
    private readonly anfra: Anfra,
    private readonly agentCommand: (dir: string) => Promise<AgentCommand>,
    /** The app's data folder. */
    private readonly dataDir: string,
  ) {
    this.current = { view: 'starting', project };
    this.window = openAppWindow({
      width: 1440, height: 900, minWidth: 900, minHeight: 560, title: project.name,
    }, (url) => this.openLink(url));
    this.palette = new PaletteView(this.window);
    ProjectWindow.all.add(this);
    this.window.on('close', (event) => {
      if (!this.session?.chat?.working) return;
      event.preventDefault();
      void this.mayClose().then((may) => { if (may) this.window.destroy(); });
    });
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
    return this.projects.recent().filter(({ dir }) => dir !== this.project.dir);
  }

  retry (): void {
    if (this.current.view === 'failed') void this.start(this.current.project);
  }

  /** Whether the window may close. Asks the user first if that stops the agent. */
  mayClose (): Promise<boolean> { return this.mayStopAgent('close'); }

  async openDataApp (dataAppPath: string): Promise<void> {
    const { session, openChat } = this;
    if (this.current.view !== 'project' || !session || openChat?.path === dataAppPath) return;
    if (!allApps(this.current.dataApps).some((entry) => entry.path === dataAppPath)) return;
    await this.switchTo(session.memory.chats.find((chat) => chat.path === dataAppPath) ?? { id: randomUUID(), path: dataAppPath });
    this.tell('settings.show', false); // the command palette opens Data Apps from there too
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
    this.palette.close(); // the menu's keys work over it too
    const { openChat } = this;
    const isNew = openChat && !openChat.path && !this.chatOf(openChat.id);
    if (!isNew) await this.switchTo({ id: randomUUID() });
    this.tell('settings.show', false);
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

  /** The commands of the Data App that shows. The settings hide it, and there it has none. */
  async dataAppCommands (): Promise<DataAppCommand[]> { return (this.hasRoom && await this.session?.view?.commands()) || []; }

  runDataAppCommand (command: string): void { this.session?.view?.run(command); }

  toggleSidebar (): void { this.tell('sidebar.toggle', undefined); }

  /** Opens the command palette, or closes it. Only an open project has one. */
  togglePalette (): void { if (this.current.view === 'project') this.palette.toggle(); }

  closePalette (): void { this.palette.close(); }

  /** The folder of the project that is open. */
  get projectDir (): string {
    if (this.current.view !== 'project') throw new Error('No project is open in this window.');
    return this.current.project.dir;
  }

  async deleteDataSource (name: string): Promise<void> {
    const { projectDir } = this;
    const agreed = await this.confirm({
      message: `Delete the data source ${name}?`,
      detail: 'Models that use it stop working until a data source with that name is added again. Its password is deleted with it. The database itself stays as it is.',
      buttons: ['Delete', 'Cancel'],
    });
    if (agreed) deleteDataSource(projectDir, name);
  }

  /** Signs in to an organization through the user's browser. Resolves to the one they chose there, or undefined once cancelled. */
  async signIn (address: string): Promise<string | undefined> {
    const { session } = this;
    if (!session) return undefined;
    this.cancelSignIn();
    session.signingIn = new AbortController();
    const signal = AbortSignal.any([session.signingIn.signal, session.abort.signal]);
    try {
      return await this.anfra.signIn(address, { signal });
    } catch (err) {
      if (signal.aborted) return undefined;
      throw err;
    }
  }

  cancelSignIn (): void { this.session?.signingIn?.abort(); }

  async signOut (org: string): Promise<void> {
    const agreed = await this.confirm({
      message: `Sign out of ${org}?`,
      detail: 'The sign-in is for this whole computer, so every project that publishes to this organization is signed out, and so is the anfra command line. What is published stays.',
      buttons: ['Sign out', 'Cancel'],
    });
    if (agreed) await this.anfra.signOut(org);
  }

  /** Shows the settings in place of the project, if one is open. */
  showSettings (): void {
    if (this.current.view !== 'project') return;
    this.palette.close(); // the menu's keys work over it too
    this.tell('settings.show', true);
    this.window.webContents.focus(); // a Data App may have the keyboard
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
    const urlPath = origin === this.session?.server?.url ? pathFromLocation(pathname) : undefined;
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
    this.area = area ?? this.area;
    this.hasRoom = area !== undefined;
    if (this.area) this.session?.view?.place(this.area, this.hasRoom);
  }

  /** Shows the project with what changed in it, and remembers the chat that shows. */
  private showProject (changed: { dataApps?: CatalogEntry[], chat?: OpenChat }): void {
    if (this.current.view !== 'project') return;
    const next = { ...this.current, ...changed };
    this.session?.view?.show(next.chat?.path);
    this.session?.memory.keepOpenChat(next.chat);
    this.show(next);
  }

  private get project (): Project { return this.current.project; }

  private async start (project: Project): Promise<void> {
    this.endSession();
    const session: Session = { abort: new AbortController(), memory: new ProjectMemory(this.dataDir, project) };
    this.session = session;
    this.projects.opened(project);
    this.show({ view: 'starting', project });
    await this.connect(project, session, () => session.memory.openChat);
  }

  /**
   * Restarts the server, for what it reads only as it starts. The chat and its agent stay. Resolves to false if the
   * app didn't start the server, and so leaves it alone.
   */
  async restartServer (): Promise<boolean> {
    const { session } = this;
    if (this.current.view !== 'project' || !session?.server) return true;
    if (!session.server.startedByApp) return false;
    const { project } = this.current;
    session.leaveServer?.abort();
    await session.server.stop();
    if (!session.abort.signal.aborted) await this.connect(project, session, () => this.openChat);
    return true;
  }

  /** Finds or starts the project's server, and shows the project with `chatToShow`. */
  private async connect (project: Project, session: Session, chatToShow: () => OpenChat | undefined): Promise<void> {
    const { signal } = session.abort;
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
      const chat = chatToShow(); // the user may have opened another meanwhile
      session.server = server;
      session.leaveServer = new AbortController();
      session.view?.close();
      session.view = new DataAppView(this.window, server.url);
      if (this.area) session.view.place(this.area, this.hasRoom);
      this.current = { view: 'project', project, dataApps };
      this.showProject({ chat });
      void this.follow(project, server, AbortSignal.any([signal, session.leaveServer.signal]));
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
