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
  /** `openDataApp` is the path of the Data App that shows, under the project's apps/. Without one, the user hasn't picked one yet. */
  | { view: 'project', project: Project, dataApps: CatalogEntry[], openDataApp?: string };

/**
 * The chat the window shows, beside its Data App. `path` is the Data App's file's, under the project's
 * apps/. Without one, the chat hasn't made its Data App yet. Without a `title`, no message was sent.
 */
export interface OpenChat { id: string, path?: string, title?: string }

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
  /** Shows the Data App instead of the one that shows. */
  'dataApp.open': { input: { path: string }, answer: void };
  /** Opens the file if it is a Data App, else shows it in its folder. `path` is under the project's folder. */
  'file.show': { input: { path: string }, answer: void };
  /** Where the page leaves room for the Data App, which the main process draws over it. */
  'dataApp.place': { input: { area?: Area }, answer: void };
  /** The commands of the Data App that shows, for the command palette. */
  'dataApp.commands': { input: void, answer: DataAppCommand[] };
  'dataApp.run': { input: { command: string }, answer: void };
  /** Hides the sidebar of the window's page, or shows it. */
  'sidebar.toggle': { input: void, answer: void };
  'palette.close': { input: void, answer: void };
  /** The theme of the whole app, its Data Apps' pages included. */
  'theme.set': { input: { choice: ThemeChoice }, answer: void };
}

/** What the main process tells the page as it happens. */
export interface Events {
  'window.state': WindowState;
  'sidebar.toggle': void;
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
