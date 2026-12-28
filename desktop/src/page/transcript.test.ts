import { describe, expect, it } from 'vitest';
import type { SessionUpdate } from '@agentclientprotocol/sdk';
import type { ChatEvent } from '../bridge';
import { addEvent, emptyTranscript, rowsOf } from './transcript';

const transcriptOf = (events: ChatEvent[]) => {
  const transcript = emptyTranscript();
  for (const event of events) addEvent(transcript, event);
  return transcript;
};
const update = (told: SessionUpdate): ChatEvent => ({ type: 'update', update: told });
const says = (text: string, messageId?: string) => update({ sessionUpdate: 'agent_message_chunk', messageId, content: { type: 'text', text } });
const thinks = (text: string) => update({ sessionUpdate: 'agent_thought_chunk', content: { type: 'text', text } });
const calls = (toolCallId: string, parentToolUseId?: string) => update({
  sessionUpdate: 'tool_call', toolCallId, title: 'Terminal', kind: 'execute', status: 'pending', _meta: { claudeCode: { parentToolUseId } },
});
const message: ChatEvent = { type: 'message', text: 'hi' };
const ended: ChatEvent = { type: 'turnEnded', stopReason: 'end_turn' };

describe('addEvent', () => {
  it('joins the pieces of a message, apart from the thinking, the calls and the messages around it', () => {
    expect(transcriptOf([
      message, thinks('Hm'), thinks('m.'), says('Let me ', 'a'), says('look.', 'a'), says('Now.', 'b'), calls('1'), says('Done.', 'b'), ended,
    ]).entries).toMatchObject([
      { kind: 'user', text: 'hi' },
      { kind: 'thinking', text: 'Hmm.' },
      { kind: 'agent', text: 'Let me look.' },
      { kind: 'agent', text: 'Now.' },
      { kind: 'tool' },
      { kind: 'agent', text: 'Done.' },
    ]);
  });

  it('keeps what a call said until the call says something else', () => {
    const diff = { type: 'diff' as const, path: '/a.html', oldText: 'a', newText: 'b' };
    expect(transcriptOf([
      calls('1'),
      update({ sessionUpdate: 'tool_call_update', toolCallId: '1', title: 'Edit a.html', kind: 'edit', content: [diff] }),
      update({ sessionUpdate: 'tool_call_update', toolCallId: '1', status: 'completed' }),
    ]).entries).toMatchObject([{ title: 'Edit a.html', action: 'edit', status: 'done', content: [diff] }]);
  });

  it('knows the command, what the agent says it does, and the files a call is about', () => {
    expect(transcriptOf([
      calls('1'),
      update({ sessionUpdate: 'tool_call_update', toolCallId: '1', title: 'ls', rawInput: { command: 'ls', description: 'List the files' } }),
      update({ sessionUpdate: 'tool_call_update', toolCallId: '1', status: 'completed' }),
      update({
        sessionUpdate: 'tool_call', toolCallId: '2', title: 'Edit a.html', kind: 'edit', locations: [{ path: '/a.html', line: 1 }, { path: '/a.html', line: 9 }],
      }),
    ]).entries).toMatchObject([{ command: 'ls', description: 'List the files' }, { paths: ['/a.html'] }]);
  });

  it("says in the user's words what a CDP command does, and keeps its code", () => {
    const _meta = { claudeCode: { toolName: 'mcp__data-app__cdp' } };
    const call = (rawInput: object) => [
      update({ sessionUpdate: 'tool_call', toolCallId: '1', title: 'data-app: cdp', kind: 'other', rawInput: {}, _meta }),
      update({ sessionUpdate: 'tool_call_update', toolCallId: '1', rawInput, _meta }),
      update({ sessionUpdate: 'tool_call_update', toolCallId: '1', status: 'completed', _meta }),
    ];
    expect(transcriptOf(call({ method: 'Runtime.evaluate', params: { expression: 'document.title' } })).entries)
      .toMatchObject([{ title: 'Run a script in the Data App', code: 'document.title', status: 'done' }]);
    expect(transcriptOf(call({ method: 'Page.captureScreenshot' })).entries)
      .toMatchObject([{ title: 'Take a picture of the Data App', code: 'Page.captureScreenshot' }]);
    expect(transcriptOf(call({ method: 'DOM.getDocument', params: { depth: 1 } })).entries)
      .toMatchObject([{ title: 'Look at the Data App', code: 'DOM.getDocument {\n  "depth": 1\n}' }]);
  });

  it("puts a subagent's calls under the call that started it", () => {
    const { entries } = transcriptOf([
      calls('agent'), calls('inner', 'agent'),
      update({ sessionUpdate: 'tool_call_update', toolCallId: 'inner', status: 'failed' }),
      calls('next'),
    ]);
    expect(entries).toMatchObject([{ id: 'agent', status: 'running', calls: [{ id: 'inner', status: 'failed' }] }, { id: 'next' }]);
  });

  it('stops the calls that were running when the turn ended', () => {
    const { entries, working } = transcriptOf([message, calls('agent'), calls('inner', 'agent'), { type: 'turnEnded', stopReason: 'cancelled' }]);
    expect(entries).toMatchObject([{}, { status: 'stopped', calls: [{ status: 'stopped' }] }, { kind: 'note', text: 'Stopped' }]);
    expect(working).toBe(false);
  });

  it('asks for a permission at its call, which it begins if there is none', () => {
    const asks = (id: string): ChatEvent => ({
      type: 'permissionAsked', id, toolCall: { toolCallId: `call-${id}`, title: 'rm x' }, options: [{ optionId: 'yes', name: 'Allow', kind: 'allow_once' }],
    });
    expect(transcriptOf([
      calls('call-1'), asks('1'), asks('2'), asks('3'),
      { type: 'permissionAnswered', id: '1', optionId: 'yes' },
      { type: 'permissionAnswered', id: '2' },
    ]).entries).toMatchObject([
      { title: 'rm x', permission: { open: false, answer: { name: 'Allow' } } },
      { title: 'rm x', permission: { open: false, answer: undefined } },
      { title: 'rm x', permission: { open: true } },
    ]);
  });

  it('shows questions in place of the call that asks them', () => {
    const asked: ChatEvent = { type: 'questionsAsked', id: '1', message: 'Which?', form: { properties: { a: { type: 'string' } } }, toolCallId: 'ask' };
    const late = update({ sessionUpdate: 'tool_call_update', toolCallId: 'ask', status: 'completed' });
    expect(transcriptOf([calls('ask'), asked]).entries).toMatchObject([{ kind: 'questions', open: true, questions: [{ name: 'a', text: 'Which?' }] }]);
    expect(transcriptOf([calls('ask'), asked, { type: 'questionsAnswered', id: '1', answers: { a: 'b' } }, late]).entries)
      .toMatchObject([{ kind: 'questions', open: false, answers: { a: 'b' } }]);
  });

  it('has the last plan, until all of it is done', () => {
    const plan = (...statuses: ('completed' | 'pending')[]) => update({
      sessionUpdate: 'plan', entries: statuses.map((status) => ({ content: 'a', priority: 'medium', status })),
    });
    expect(transcriptOf([plan('pending', 'pending'), plan('completed', 'pending')]).plan.map(({ status }) => status)).toEqual(['completed', 'pending']);
    expect(transcriptOf([plan('completed', 'pending'), plan('completed', 'completed')]).plan).toEqual([]);
  });

  it('is working from a message to the end of its turn', () => {
    expect(transcriptOf([]).working).toBe(false);
    expect(transcriptOf([message, says('a')]).working).toBe(true);
    expect(transcriptOf([message, { type: 'turnFailed', problem: 'x', log: '' }]).working).toBe(false);
    expect(transcriptOf([message, ended, message]).working).toBe(true);
  });
});

describe('the time a turn takes', () => {
  const at = (seconds: number, event: ChatEvent): ChatEvent => ({ ...event, time: 1_000_000 + seconds * 1000 });
  const asked: ChatEvent = { type: 'permissionAsked', id: 'p', toolCall: { toolCallId: '1' }, options: [] };

  it('is said once the turn ends', () => {
    expect(transcriptOf([at(0, message), says('Hi'), at(192, ended)]).entries.at(-1)).toEqual({ kind: 'note', text: 'Worked for 3m 12s' });
    expect(transcriptOf([at(0, message), at(64, { type: 'turnEnded', stopReason: 'cancelled' })]).entries.at(-1)).toEqual({ kind: 'note', text: 'Stopped after 1m 04s' });
  });

  it("leaves out the wait for the user's answers", () => {
    const { entries } = transcriptOf([
      at(0, message), at(10, asked), at(20, { ...asked, id: 'q', toolCall: { toolCallId: '2' } }),
      at(30, { type: 'permissionAnswered', id: 'p' }), at(3610, { type: 'permissionAnswered', id: 'q' }), at(3615, ended),
    ]);
    expect(entries.at(-1)).toEqual({ kind: 'note', text: 'Worked for 15s' });
  });
});

describe('rowsOf', () => {
  it('puts calls that follow each other in one row, which keeps its place as more join it', () => {
    const rows = (events: ChatEvent[]) => rowsOf(transcriptOf(events).entries).map(({ at, entry }) => [at, entry.kind === 'calls' ? entry.calls.map(({ id }) => id) : entry.kind]);
    const events = [message, calls('1'), says('Now.'), calls('2')];
    expect(rows(events)).toEqual([[0, 'user'], [1, ['1']], [2, 'agent'], [3, ['2']]]);
    expect(rows([...events, calls('3'), says('Done.')])).toEqual([[0, 'user'], [1, ['1']], [2, 'agent'], [3, ['2', '3']], [5, 'agent']]);
  });
});
