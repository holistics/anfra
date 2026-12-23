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

it('brings back the tabs, and each Data App\'s chat, of that project only', () => {
  const memory = memoryOf('/work/sales');
  memory.keepChat({ id: 'chat-1' });
  memory.keepChat({ id: 'chat-1', sessionId: 'session-1' });
  memory.addEvent('chat-1', said('hello'));
  memory.keepTabs({ tabs: [{ id: 'chat-1', path: 'a.html', label: 'a' }], activeTab: 'chat-1' });

  const again = memoryOf('/work/sales');
  expect(again.openTabs).toEqual({ tabs: [{ id: 'chat-1', path: 'a.html', label: 'a' }], activeTab: 'chat-1' });
  again.keepTabs({ tabs: [] });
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
