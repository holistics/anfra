// What the app remembers of a project between runs: the chat that was open, and its chats with the Data
// Apps they are linked to. Each project has a folder in the app's data folder, with project.json and a file for each
// chat. None of it is in the repo, because a chat's session with the agent exists only on this machine.
import { createHash } from 'node:crypto';
import {
  appendFileSync, mkdirSync, readFileSync, statSync,
} from 'node:fs';
import path from 'node:path';
import type { ChatEvent, OpenChat, Project } from '../bridge';
import { writeJson } from './jsonFile';

/** A chat that has begun. `sessionId` is its last session with the agent. */
export interface ChatLink extends OpenChat { sessionId?: string }

/** `chats` has the chat used last at its end. */
interface Remembered { dir: string, openChat?: OpenChat, chats: ChatLink[] }

export class ProjectMemory {
  private readonly folder: string;
  private remembered: Remembered;

  constructor (dataDir: string, { dir }: Project) {
    this.folder = path.join(dataDir, 'projects', createHash('sha256').update(dir).digest('hex').slice(0, 16));
    this.remembered = this.read(dir);
  }

  /** The chat that showed when the project was last open. */
  get openChat (): OpenChat | undefined { return this.remembered.openChat; }

  /** The chats that have begun, the last used first. */
  get chats (): OpenChat[] {
    return this.remembered.chats.map(({ id, path: dataAppPath, title }) => ({ id, path: dataAppPath, title })).reverse();
  }

  /** When something last happened in the chat, in milliseconds. */
  lastEventAt (chatId: string): number | undefined {
    return statSync(this.fileOf(chatId), { throwIfNoEntry: false })?.mtimeMs;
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

  /** Remembers the chat that shows, with its Data App and title. The other chats of a Data App it renamed follow. */
  keepOpenChat (openChat?: OpenChat): void {
    const before = this.remembered.chats.find(({ id }) => id === openChat?.id)?.path;
    const chats = this.remembered.chats.map((chat) => {
      if (chat.id === openChat?.id) return { ...chat, ...openChat };
      return before && chat.path === before ? { ...chat, path: openChat?.path } : chat;
    });
    this.keep({ ...this.remembered, openChat, chats });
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

  private keep (remembered: Remembered): void {
    if (JSON.stringify(remembered) === JSON.stringify(this.remembered)) return;
    this.remembered = remembered;
    orWarn(() => writeJson(this.file, remembered));
  }

  private get file (): string { return path.join(this.folder, 'project.json'); }

  private fileOf (chatId: string): string { return path.join(this.folder, `${chatId}.jsonl`); }

  private read (dir: string): Remembered {
    try {
      const { openChat, chats } = JSON.parse(readFileSync(this.file, 'utf8')) as Remembered;
      if (Array.isArray(chats)) return { dir, openChat, chats };
    } catch { /* none yet, or unreadable: start afresh */ }
    return { dir, chats: [] };
  }
}

// A full disk must not end a chat that is going on: only its copy suffers.
function orWarn (write: () => void): void {
  try {
    write();
  } catch (err) {
    console.error(`Couldn't remember the project's chats: ${(err as Error).message}`);
  }
}
