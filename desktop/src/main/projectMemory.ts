// What the app remembers of a project between runs: its open tabs, and its chats with the Data Apps they
// are linked to. Each project has a folder in the app's data folder, with project.json and a file for each
// chat. None of it is in the repo, because a chat's session with the agent exists only on this machine.
import { createHash } from 'node:crypto';
import {
  appendFileSync, mkdirSync, readFileSync, rmSync,
} from 'node:fs';
import path from 'node:path';
import type { ChatEvent, OpenTabs, Project } from '../bridge';
import { writeJson } from './jsonFile';

/** A chat, by the id of its tab. `path` is its Data App's, and `sessionId` its last session with the agent. */
export interface ChatLink { id: string, path?: string, sessionId?: string }

interface Remembered { dir: string, open: OpenTabs, chats: ChatLink[] }

export class ProjectMemory {
  private readonly folder: string;
  private remembered: Remembered;

  constructor (dataDir: string, { dir }: Project) {
    this.folder = path.join(dataDir, 'projects', createHash('sha256').update(dir).digest('hex').slice(0, 16));
    this.remembered = this.read(dir);
  }

  /** The tabs as they were when the project was last open. */
  get openTabs (): OpenTabs { return this.remembered.open; }

  /** The chat last linked to the Data App, if it has one. */
  chatOf (dataAppPath: string): string | undefined {
    return this.remembered.chats.findLast((chat) => chat.path === dataAppPath)?.id;
  }

  sessionOf (chatId: string): string | undefined {
    return this.remembered.chats.find(({ id }) => id === chatId)?.sessionId;
  }

  /** What happened in the chat. Empty when there was none. */
  eventsOf (chatId: string): ChatEvent[] {
    let text: string;
    try {
      text = readFileSync(this.fileOf(chatId), 'utf8');
    } catch {
      return [];
    }
    return text.split('\n').flatMap((line) => {
      try {
        return [JSON.parse(line) as ChatEvent];
      } catch {
        return []; // the empty last line, or one that a crash cut short
      }
    });
  }

  /** Remembers the tabs, and that each one's chat goes with the Data App it shows. */
  keepTabs (open: OpenTabs): void {
    const chats = this.remembered.chats.map((chat) => {
      const tab = open.tabs.find(({ id }) => id === chat.id);
      return tab ? { ...chat, path: tab.path } : chat;
    });
    this.keep({ ...this.remembered, open: { tabs: open.tabs, activeTab: open.activeTab }, chats });
  }

  keepChat (chat: ChatLink): void {
    const others = this.remembered.chats.filter(({ id }) => id !== chat.id);
    this.keep({ ...this.remembered, chats: [...others, chat] });
  }

  /** Adds what happened next in the chat. Each event starts on a new line, so one cut short spoils no other. */
  addEvent (chatId: string, event: ChatEvent): void {
    orWarn(() => {
      mkdirSync(this.folder, { recursive: true, mode: 0o700 });
      appendFileSync(this.fileOf(chatId), `\n${JSON.stringify(event)}`, { mode: 0o600 });
    });
  }

  forgetChat (chatId: string): void {
    orWarn(() => rmSync(this.fileOf(chatId), { force: true }));
    this.keep({ ...this.remembered, chats: this.remembered.chats.filter(({ id }) => id !== chatId) });
  }

  private keep (remembered: Remembered): void {
    if (JSON.stringify(remembered) === JSON.stringify(this.remembered)) return;
    this.remembered = remembered;
    orWarn(() => writeJson(this.file, remembered));
  }

  private get file (): string { return path.join(this.folder, 'project.json'); }

  private fileOf (chatId: string): string { return path.join(this.folder, `${chatId}.jsonl`); }

  private read (dir: string): Remembered {
    try {
      const { open, chats } = JSON.parse(readFileSync(this.file, 'utf8')) as Remembered;
      if (Array.isArray(open.tabs) && Array.isArray(chats)) return { dir, open, chats };
    } catch { /* none yet, or unreadable: start afresh */ }
    return { dir, open: { tabs: [] }, chats: [] };
  }
}

// A full disk must not end a chat that is going on: only its copy suffers.
function orWarn (write: () => void): void {
  try {
    write();
  } catch (err) {
    console.error(`Couldn't remember the project's tabs and chats: ${(err as Error).message}`);
  }
}
