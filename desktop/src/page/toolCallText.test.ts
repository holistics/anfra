import { describe, expect, it } from 'vitest';
import type { ToolCall } from './transcript';
import { callText } from './toolCallText';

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
