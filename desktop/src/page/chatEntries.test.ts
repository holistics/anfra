import { describe, expect, it } from 'vitest';
import type { ChatEvent } from '../bridge';
import { chatEntries, isWorking } from './chatEntries';

const chunk = (text: string): ChatEvent => ({ type: 'update', update: { sessionUpdate: 'agent_message_chunk', content: { type: 'text', text } } });

describe('chatEntries', () => {
  it('joins the pieces of an answer, and starts another after a tool call', () => {
    expect(chatEntries([
      { type: 'message', text: 'hi' },
      chunk('Let me '), chunk('look.'),
      { type: 'update', update: { sessionUpdate: 'tool_call', toolCallId: 'a', title: 'Terminal' } },
      { type: 'update', update: { sessionUpdate: 'tool_call_update', toolCallId: 'a', title: 'ls' } },
      { type: 'update', update: { sessionUpdate: 'tool_call_update', toolCallId: 'a', status: 'failed' } },
      chunk('Done.'),
      { type: 'turnEnded', stopReason: 'end_turn' },
    ])).toEqual([
      { kind: 'user', text: 'hi' },
      { kind: 'agent', text: 'Let me look.' },
      { kind: 'tool', id: 'a', title: 'ls', failed: true },
      { kind: 'agent', text: 'Done.' },
    ]);
  });

  it('closes a permission request with the answer, or without one', () => {
    const asked = (id: string): ChatEvent => ({
      type: 'permissionAsked', id, toolCall: { toolCallId: id, title: 'rm x' }, options: [{ optionId: 'yes', name: 'Allow', kind: 'allow_once' }],
    });
    expect(chatEntries([
      asked('1'), asked('2'), asked('3'),
      { type: 'permissionAnswered', id: '1', optionId: 'yes' },
      { type: 'permissionAnswered', id: '2' },
    ])).toMatchObject([{ open: false, answer: 'Allow' }, { open: false, answer: undefined }, { open: true }]);
  });
});

describe('isWorking', () => {
  it('lasts from a message to the end of its turn', () => {
    const message: ChatEvent = { type: 'message', text: 'hi' };
    expect(isWorking([])).toBe(false);
    expect(isWorking([message, chunk('a')])).toBe(true);
    expect(isWorking([message, { type: 'turnFailed', problem: 'x', log: '' }])).toBe(false);
    expect(isWorking([message, { type: 'turnEnded', stopReason: 'end_turn' }, message])).toBe(true);
  });
});
