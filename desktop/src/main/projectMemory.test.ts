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

it('brings back the open chat, and each Data App\'s chat, of that project only', () => {
  const memory = memoryOf('/work/sales');
  memory.keepChat({ id: 'chat-1' });
  memory.keepChat({ id: 'chat-1', sessionId: 'session-1' });
  memory.addEvent('chat-1', said('hello'));
  memory.keepOpenChat({ id: 'chat-1', path: 'a.html' });

  const again = memoryOf('/work/sales');
  expect(again.openChat).toEqual({ id: 'chat-1', path: 'a.html' });
  again.keepOpenChat({ id: 'chat-2' });
  expect(memoryOf('/work/sales').chatOf('a.html')).toBe('chat-1');
  expect(again.sessionOf('chat-1')).toBe('session-1');
  expect(again.eventsOf('chat-1')).toEqual([said('hello')]);
  expect(memoryOf('/other/sales').chatOf('a.html')).toBeUndefined();
});

it('loses only the event that a crash cut short', () => {
  const memory = memoryOf('/work/sales');
  memory.addEvent('chat-1', said('hello'));
  appendFileSync(path.join(dataDir, globSync('projects/*/chat-1.jsonl', { cwd: dataDir })[0]), '\n{"type":"mess');
  memoryOf('/work/sales').addEvent('chat-1', said('again'));
  expect(memory.eventsOf('chat-1')).toEqual([said('hello'), said('again')]);
});
