// What the app's page may ask the main process, and what the main process tells it: the page has no
// Node. Both sides and the preload between them import these types.
import type {
  ElicitationContentValue, ElicitationSchema, PermissionOption, SessionUpdate, StopReason, ToolCallUpdate,
} from '@agentclientprotocol/sdk';
import type { CatalogEntry } from '@/lib/catalog';
import type { ThemeChoice } from '@/lib/theme';

/** A folder with an anfra project in it. */
export interface Project { name: string, dir: string }

/** What a window shows. */
export type WindowState =
  | { view: 'start', recent: Project[], problem?: string }
  /** The user hasn't said yet whether they trust the project. */
  | { view: 'trust', project: Project }
  | { view: 'starting', project: Project }
  /** The project's server didn't start, for the reason `problem`, or stopped. `log` is the end of what it wrote. */
  | { view: 'failed', project: Project, title: string, problem?: string, log: string }
  | { view: 'project', project: Project, dataApps: CatalogEntry[], unclaimed: UnclaimedDataApp[] } & OpenTabs;

/**
 * A chat open in the window, beside its Data App. `path` is the Data App's file's, under the project's
 * apps/. Without one, the chat hasn't made its Data App yet.
 */
export interface Tab { id: string, path?: string, label: string }

/** A new Data App that one of several chats made. The user is asked which, in each of their `tabs`. */
export interface UnclaimedDataApp { path: string, label: string, tabs: string[] }

/** The window's tabs, in the tab bar's order. `activeTab` is the id of the one showing. */
export interface OpenTabs { tabs: Tab[], activeTab?: string }

/** Whether the app has its own copy of the agent. `bytes` is the size of the download. */
export type AgentInstallState =
  | { state: 'missing', bytes: number }
  | { state: 'downloading', received: number, bytes: number }
  | { state: 'unpacking' }
  | { state: 'failed', problem: string, bytes: number }
  | { state: 'installed' };

/** The user's answers to the agent's questions, by the name of the form's field. */
export type FormAnswers = Record<string, ElicitationContentValue>;

/** Something that happened in a chat. A chat is the list of them, and is only ever added to. */
export type ChatEvent =
  /** The user sent a message, and the agent's turn began. */
  | { type: 'message', text: string }
  /** The agent no longer has the chat's session. It began a new one, which knows nothing of what came before. */
  | { type: 'sessionLost' }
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
  | { type: 'turnFailed', problem: string, log: string };

/** An area of the page, in CSS pixels. */
export interface Area { x: number, y: number, width: number, height: number }

/** Each request the page can make: what it sends, and what it gets back. */
export interface Requests {
  'window.state': { input: void, answer: WindowState };
  /** Asks the user for a folder, and opens the project in it. */
  'project.choose': { input: void, answer: void };
  'project.open': { input: { dir: string }, answer: void };
  /** The user trusts the project the window asks about. */
  'project.trust': { input: void, answer: void };
  'project.retry': { input: void, answer: void };
  /** Back to the start screen. */
  'project.close': { input: void, answer: void };
  /** Goes to the Data App's tab, opening one if it has none. */
  'dataApp.open': { input: { path: string }, answer: void };
  /** Goes to the file's tab if it is a Data App, else shows it in its folder. `path` is under the project's folder. */
  'file.show': { input: { path: string }, answer: void };
  /** Where the page leaves room for the active tab's Data App, which the main process draws over it. */
  'dataApp.place': { input: { area?: Area }, answer: void };
  /** Opens a tab with only a chat, for a new Data App. */
  'tab.new': { input: void, answer: void };
  'tab.show': { input: { id: string }, answer: void };
  'tab.close': { input: { id: string }, answer: void };
  'agent.state': { input: void, answer: AgentInstallState };
  /** Downloads and installs the agent. `agent.state` events tell how it goes. */
  'agent.install': { input: void, answer: void };
  /** What has happened so far in a tab's chat. */
  'chat.events': { input: { tab: string }, answer: ChatEvent[] };
  'chat.send': { input: { tab: string, text: string }, answer: void };
  /** Stops the agent's work on the last message. */
  'chat.stop': { input: { tab: string }, answer: void };
  /** Answers the chat's permission request `id`. */
  'chat.answerPermission': { input: { tab: string, id: string, optionId: string }, answer: void };
  /** Answers the agent's questions `id`. One that is left out is skipped. */
  'chat.answerQuestions': { input: { tab: string, id: string, answers: FormAnswers }, answer: void };
  /** Whether the tab's chat made the unclaimed Data App at `path`, which the user was asked. */
  'chat.answerUnclaimed': { input: { tab: string, path: string, made: boolean }, answer: void };
  /** The theme of the whole app, its Data Apps' pages included. */
  'theme.set': { input: { choice: ThemeChoice }, answer: void };
}

/** What the main process tells the page as it happens. */
export interface Events {
  'window.state': WindowState;
  'agent.state': AgentInstallState;
  /** `at` is the event's place in the chat. */
  'chat.event': { tab: string, at: number, event: ChatEvent };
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
