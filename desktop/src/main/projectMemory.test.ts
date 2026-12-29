import { appendFileSync, globSync, mkdtempSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { beforeEach, expect, it } from 'vitest';
import type { ChatEvent } from '../bridge';
import { ProjectMemory } from './projectMemory';

let dataDir: string;
beforeEach(() => { dataDir = mkdtempSync(path.join(tmpdir(), 'anfra-desktop-')); });
const memoryOf = (dir: string) => new ProjectMemory(dataDir, { name: 'sales', dir });
const said = (text: string): ChatEvent => ({ type: 'message', text });

it('brings back the open chat, and the chats that have begun, of that project only', () => {
  const memory = memoryOf('/work/sales');
  memory.keepChat({ id: 'chat-1' });
  memory.keepChat({ id: 'chat-1', sessionId: 'session-1' });
  memory.addEvent('chat-1', said('hello'));
  memory.keepOpenChat({ id: 'chat-1', path: 'a.html', title: 'Sales' });

  const again = memoryOf('/work/sales');
  expect(again.openChat).toEqual({ id: 'chat-1', path: 'a.html', title: 'Sales' });
  again.keepOpenChat({ id: 'chat-2' });
  expect(memoryOf('/work/sales').chats).toEqual([{ id: 'chat-1', path: 'a.html', title: 'Sales' }]);
  expect(again.sessionOf('chat-1')).toBe('session-1');
  expect(again.eventsOf('chat-1')).toEqual([said('hello')]);
  expect(memoryOf('/other/sales').chats).toEqual([]);
});

it('has the chat used last first', () => {
  const memory = memoryOf('/work/sales');
  for (const id of ['chat-1', 'chat-2', 'chat-1']) memory.keepChat({ id });
  expect(memory.chats.map(({ id }) => id)).toEqual(['chat-1', 'chat-2']);
});

it('keeps every chat of a Data App with it when one of them renames it', () => {
  const memory = memoryOf('/work/sales');
  memory.keepChat({ id: 'chat-1', path: 'a.html' });
  memory.keepChat({ id: 'chat-2', path: 'other.html' });
  memory.keepChat({ id: 'chat-3', path: 'a.html' });
  memory.keepOpenChat({ id: 'chat-3', path: 'b.html' });
  expect(memory.chats.map(({ path: linked }) => linked)).toEqual(['b.html', 'other.html', 'b.html']);
});

it('loses only the event that a crash cut short', () => {
  const memory = memoryOf('/work/sales');
  memory.addEvent('chat-1', said('hello'));
  appendFileSync(path.join(dataDir, globSync('projects/*/chat-1.jsonl', { cwd: dataDir })[0]), '\n{"type":"mess');
  memoryOf('/work/sales').addEvent('chat-1', said('again'));
  expect(memory.eventsOf('chat-1')).toEqual([said('hello'), said('again')]);
});
