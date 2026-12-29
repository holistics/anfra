import { describe, expect, it } from 'vitest';
import type { ToolCall } from './transcript';
import { callText, callsText } from './toolCallText';

const call = (told: Partial<ToolCall>): ToolCall => ({
  kind: 'tool', id: '1', title: 'A tool', action: 'other', status: 'done', paths: [], content: [], calls: [], ...told,
});

describe('callText', () => {
  it("says a command in the agent's own words, or else as it is", () => {
    expect(callText(call({ action: 'execute', title: 'wc -l apps/*', command: 'wc -l apps/*', description: 'Count the lines' }))).toBe('Count the lines');
    expect(callText(call({ action: 'execute', title: 'ls', command: 'ls' }))).toBe('Ran ls');
    expect(callText(call({ action: 'execute', title: 'Terminal', status: 'running' }))).toBe('Running a command');
  });

  it('names the files, in the tense of how far the call is', () => {
    const edit = { action: 'edit', title: 'Edit /p/a.html', paths: ['/p/a.html'] } as const;
    expect(callText(call({ ...edit, paths: ['/p/a.html'], status: 'running' }))).toBe('Editing a.html');
    expect(callText(call({ ...edit, paths: ['/p/a.html'] }))).toBe('Edited a.html');
    expect(callText(call({ ...edit, paths: ['/p/a.html'], status: 'failed' }))).toBe('Edit a.html');
    expect(callText(call({ ...edit, paths: ['C:\\p\\a.html', '/p/b.html'] }))).toBe('Edited 2 files');
  });

  it('says exactly what the user is asked to allow', () => {
    const permission = { id: '1', options: [], open: true };
    expect(callText(call({ action: 'read', title: 'Read /etc/passwd', paths: ['/etc/passwd'], permission }))).toBe('Read /etc/passwd');
    expect(callText(call({ action: 'execute', title: 'rm -r x', command: 'rm -r x', description: 'Tidy up', permission }))).toBe('rm -r x');
  });

  it('leaves the rest to the title', () => {
    expect(callText(call({ title: 'Take a picture of the Data App' }))).toBe('Take a picture of the Data App');
  });
});

describe('callsText', () => {
  it('counts what the calls did, the changes first, and how many failed', () => {
    expect(callsText([
      call({ action: 'read', paths: ['/a.html'] }),
      call({ action: 'execute' }), call({ action: 'execute', status: 'failed' }),
      call({ action: 'edit', paths: ['/a.html'] }), call({ action: 'edit', paths: ['/a.html'] }), call({ action: 'delete', paths: ['/b.html'] }),
      call({ code: '' }), call({ code: 'document.title' }),
      call({ action: 'search' }), call({ action: 'fetch' }), call({ action: 'think' }), call({}),
    ])).toBe('Edited 2 files · ran 2 commands · checked the Data App · read 1 file · searched once · used 3 tools · 1 failed');
  });

  it("doesn't count a call the user denied as failed", () => {
    const permission = { id: '1', options: [], open: false, answer: { optionId: 'no', name: 'No', kind: 'reject_once' as const } };
    expect(callsText([call({ action: 'execute' }), call({ action: 'execute', status: 'failed', permission })])).toBe('Ran 1 command · 1 denied');
  });
});
