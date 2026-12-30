// What the app's page may ask the main process, and what the main process tells it: the page has no
// Node. Both sides and the preload between them import these types.
import type {
  ElicitationContentValue, ElicitationSchema, PermissionOption, SessionUpdate, StopReason, ToolCallUpdate,
} from '@agentclientprotocol/sdk';
import type { CatalogEntry } from '@/lib/catalog';
import type { DataAppCommand } from '@/lib/dataAppCommands';
import type { ThemeChoice } from '@/lib/theme';

/** A folder with an anfra project in it. */
export interface Project { name: string, dir: string }

/** A project opened before. `openedAt` is when it last was, in milliseconds, if the app knows. */
export interface RecentProject extends Project { openedAt?: number }

/** What a new project begins with: nothing of the user's yet, or anfra's sample project. */
export type NewProject = 'blank' | 'sample';

/** What a window shows. */
export type WindowState =
  /** The start window, where the user picks a project. The others are a project's window. */
  | { view: 'start', recent: RecentProject[], downloadingSample: boolean, problem?: string }
  | { view: 'starting', project: Project }
  /** The project's server didn't start, for the reason `problem`, or stopped. `log` is the end of what it wrote. */
  | { view: 'failed', project: Project, title: string, problem?: string, log: string }
  /** Without a `chat`, the user hasn't picked a Data App yet. */
  | { view: 'project', project: Project, dataApps: CatalogEntry[], chat?: OpenChat };

/**
 * The chat the window shows, beside its Data App. `path` is the Data App's file's, under the project's
 * apps/. Without one, the chat hasn't made its Data App yet. Without a `title`, no message was sent.
 */
export interface OpenChat { id: string, path?: string, title?: string }

/** A chat that has begun, as a list of them has it. `at` is when something last happened in it, in milliseconds. */
export interface ListedChat extends OpenChat { at?: number }

/** Whether the app has its own copy of the agent. `bytes` is the size of the download. */
export type AgentInstallState =
  | { state: 'missing', bytes: number }
  | { state: 'downloading', received: number, bytes: number }
  | { state: 'unpacking' }
  | { state: 'failed', problem: string, bytes: number }
  | { state: 'installed' };

/** The user's answers to the agent's questions, by the name of the form's field. */
export type FormAnswers = Record<string, ElicitationContentValue>;

/**
 * Something that happened in a chat. A chat is the list of them, and is only ever added to. `time` is when, in
 * milliseconds since 1970: an update doesn't say, nor does a chat from before the app kept it.
 */
export type ChatEvent = { time?: number } & (
  /** The user sent a message, and the agent's turn began. */
  | { type: 'message', text: string }
  /** The agent no longer has the chat's session. It began a new one, which knows nothing of what came before. */
  | { type: 'sessionLost' }
  /** The agent works with this model from now on. `model` is its name, for the user. */
  | { type: 'modelUsed', model: string }
  /** The agent told something, as ACP has it: a piece of its answer, a tool call, a plan. */
  | { type: 'update', update: SessionUpdate }
  | { type: 'permissionAsked', id: string, toolCall: ToolCallUpdate, options: PermissionOption[] }
  /** Without an option, the turn ended before the user answered. */
  | { type: 'permissionAnswered', id: string, optionId?: string }
  /** The agent asked the user to fill in a form. `toolCallId` is the tool call that asks, if one does. */
  | { type: 'questionsAsked', id: string, message: string, form: ElicitationSchema, toolCallId?: string }
  /** Without answers, the turn ended before the user gave them. */
  | { type: 'questionsAnswered', id: string, answers?: FormAnswers }
  | { type: 'turnEnded', stopReason: StopReason }
  /** `log` is the end of what the agent wrote, if it stopped. */
  | { type: 'turnFailed', problem: string, log: string }
);

/** What the app is made of, by version. */
export interface AppVersions { desktop: string, anfra: string, claudeCode: string }

/** A database the project's models query, as data_sources.yml has it: a value can refer to a variable, as in `${PG_USER}`. */
export interface DataSource {
  name: string;
  type: string;
  /** What its connection says for the type's fields, but for the secret ones. */
  connection: Record<string, string>;
  /** The secret fields that have a value, which only the main process reads. */
  secrets: string[];
  settings: Record<string, string>;
  /** Why the app can't change it, if it can't. */
  readOnly?: string;
}

/** What to write in a data source. A key that is left out stays as it is, and an empty value removes it. */
export interface DataSourceChange {
  name: string;
  type: string;
  /** Adds the data source, instead of changing the one with the name. */
  isNew: boolean;
  connection: Record<string, string>;
  settings: Record<string, string>;
}

export type SettingValue = string | boolean | string[];

/** One of the project's settings, as anfra describes it, with the value it has on this computer. */
export interface RepoSetting {
  /** Its key in .anfra/config.yml, such as `query.cache.enabled`. */
  key: string;
  label: string;
  description: string;
  /** The headings it goes under, the outer one first. */
  headings: [string, string];
  /** Without one, nothing sets it and it has no default. */
  value?: SettingValue;
  /** What gives it that value: anfra's default, the project's file, or the user's own file, which wins. */
  setBy: 'default' | 'project' | 'computer';
  /** What it takes. `options` are the only values, or the only items of a list. */
  type: 'boolean' | 'text' | 'timezone' | 'list';
  options?: string[];
}

/** An organization on anfra Cloud: one the user has signed in to on this computer, or the project's own. */
export interface CloudOrg {
  url: string;
  /** Without one, no sign-in is saved to know it from. */
  name?: string;
  /** Whether the saved sign-in can be used, as far as this computer knows. */
  signIn: 'valid' | 'invalid' | 'missing';
  /** Whether the project publishes to it. */
  isProjects: boolean;
}

/** An area of the page, in CSS pixels. */
export interface Area { x: number, y: number, width: number, height: number }

/** Each request the page can make: what it sends, and what it gets back. */
export interface Requests {
  'window.state': { input: void, answer: WindowState };
  /** The projects opened before, the last one first, without the one in this window. */
  'project.others': { input: void, answer: Project[] };
  /** Asks the user for a folder, makes a project in it, and opens it. */
  'project.new': { input: NewProject, answer: void };
  /** Asks the user for a folder, and opens the project in it, as `project.open` does. */
  'project.choose': { input: void, answer: void };
  /** Opens the project in a window of its own. If a window already has it, that window comes to the front instead. */
  'project.open': { input: { dir: string }, answer: void };
  'project.retry': { input: void, answer: void };
  /** Closes the project's window, and goes back to the start window. */
  'project.close': { input: void, answer: void };
  /** Shows the Data App and its last chat instead of those that show. Asks the user first if that stops the agent. */
  'dataApp.open': { input: { path: string }, answer: void };
  /** Opens the file if it is a Data App, else shows it in its folder. `path` is under the project's folder. */
  'file.show': { input: { path: string }, answer: void };
  /** Where the page leaves room for the Data App, which the main process draws over it. */
  'dataApp.place': { input: { area?: Area }, answer: void };
  /** Shows only a new chat, for a new Data App. Asks the user first, as `dataApp.open` does. */
  'dataApp.new': { input: void, answer: void };
  /** The commands of the Data App that shows, for the command palette. */
  'dataApp.commands': { input: void, answer: DataAppCommand[] };
  'dataApp.run': { input: { command: string }, answer: void };
  /** Hides the sidebar of the window's page, or shows it. */
  'sidebar.toggle': { input: void, answer: void };
  'palette.close': { input: void, answer: void };
  'app.versions': { input: void, answer: AppVersions };
  'agent.state': { input: void, answer: AgentInstallState };
  /** Downloads and installs the agent. `agent.state` events tell how it goes. */
  'agent.install': { input: void, answer: void };
  /** The chats about the Data App that shows, the last used first. In a chat without one, those that have none either. */
  'chat.list': { input: void, answer: ListedChat[] };
  /** Shows a chat of the list. Asks the user first, as `dataApp.open` does. */
  'chat.open': { input: { chat: string }, answer: void };
  /** Shows a new chat about the same Data App. Asks the user first, as `dataApp.open` does. */
  'chat.new': { input: void, answer: void };
  /** What has happened so far in the chat. Here and below, `chat` is its id, and only the one that shows is answered. */
  'chat.events': { input: { chat: string }, answer: ChatEvent[] };
  'chat.send': { input: { chat: string, text: string }, answer: void };
  /** Stops the agent's work on the last message. */
  'chat.stop': { input: { chat: string }, answer: void };
  /** Answers the chat's permission request `id`. */
  'chat.answerPermission': { input: { chat: string, id: string, optionId: string }, answer: void };
  /** Answers the agent's questions `id`. One that is left out is skipped. */
  'chat.answerQuestions': { input: { chat: string, id: string, answers: FormAnswers }, answer: void };
  /** The project's data sources, in the order of data_sources.yml. */
  'dataSource.list': { input: void, answer: DataSource[] };
  'dataSource.save': { input: DataSourceChange, answer: void };
  /** Connects to the database, and answers what went wrong, if anything did. */
  'dataSource.test': { input: { name: string }, answer: { problem?: string } };
  /** Asks the user first. */
  'dataSource.delete': { input: { name: string }, answer: void };
  /** Asks the user for a DuckDB file. Without an answer, they chose none. */
  'dataSource.chooseFile': { input: void, answer: string | undefined };
  'repoSetting.list': { input: void, answer: RepoSetting[] };
  /**
   * Changes a setting in the project's file, or takes it out without a value. If the server has to restart to use
   * it, the app restarts the one it started. `serverIsStale` is whether the user has to restart theirs.
   */
  'repoSetting.change': { input: { key: string, value?: SettingValue }, answer: { serverIsStale: boolean } };
  'cloud.orgs': { input: void, answer: CloudOrg[] };
  /**
   * Signs in on this computer, once the user approves it in their browser. The answer is the organization they chose
   * there, which can be another than the address names. Without one, the sign-in was cancelled.
   */
  'cloud.signIn': { input: { address: string }, answer: { url?: string } };
  'cloud.cancelSignIn': { input: void, answer: void };
  /** Signs out of an organization in every project, once the user agrees. */
  'cloud.signOut': { input: { url: string }, answer: void };
  /** The theme of the whole app, its Data Apps' pages included. */
  'theme.set': { input: { choice: ThemeChoice }, answer: void };
}

/** What the main process tells the page as it happens. */
export interface Events {
  'window.state': WindowState;
  'sidebar.toggle': void;
  'agent.state': AgentInstallState;
  /** Shows the settings, or the project again, as the user asked from the app's menu. */
  'settings.show': boolean;
  /** `at` is the event's place in the chat. */
  'chat.event': { chat: string, at: number, event: ChatEvent };
}

export type RequestName = keyof Requests;
export type EventName = keyof Events;

/** The bridge the preload puts on the page's window, as `anfraDesktop`. */
export interface Bridge {
  request<Name extends RequestName> (name: Name, ...input: Requests[Name]['input'] extends void ? [] : [Requests[Name]['input']]): Promise<Requests[Name]['answer']>;
  /** Calls `listen` with each event of the name, until the function it returns is called. */
  on<Name extends EventName> (name: Name, listen: (event: Events[Name]) => void): () => void;
}

/** The IPC channel of a request or an event. The prefix keeps the page to the app's own. */
export const channelOf = (name: string): string => `anfra:${name}`;

declare global {
  interface Window { anfraDesktop: Bridge }
}
