import { mkdtemp, readFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import type { ChatEvent } from '../bridge';
import { Chat, type EarlierChat } from './chat';
import type { CdpCommand } from './dataAppDebugger';

const program = fileURLToPath(new URL('./testdata/fakeAgent.mjs', import.meta.url));

let dir: string;
let env: NodeJS.ProcessEnv;
let chat: Chat;
let heard: (event: ChatEvent) => void;
let sessions: string[];
let titles: string[];
let runCdp: (command: CdpCommand) => Promise<object>;
beforeEach(async () => {
  dir = await mkdtemp(path.join(tmpdir(), 'anfra-desktop-'));
  env = { ...process.env };
  heard = () => {};
  sessions = [];
  titles = [];
  runCdp = async () => ({});
  chat = chatWith();
});
afterEach(() => chat.close());

const chatWith = (earlier?: EarlierChat) => new Chat(async () => ({ program, cwd: dir, env }), {
  onEvent: (event) => heard(event), onSession: (id) => { sessions.push(id); }, onTitle: (title) => { titles.push(title); }, onCdpCommand: (command) => runCdp(command),
}, earlier);

const until = (type: ChatEvent['type']) => new Promise<ChatEvent>((resolve) => { heard = (event) => { if (event.type === type) resolve(event); }; });
const lines = async (name: string) => (await readFile(path.join(dir, name), 'utf8').catch(() => '')).split('\n').length - 1;
const said = () => chat.events.flatMap((event) => (event.type === 'update' && event.update.sessionUpdate === 'agent_message_chunk' && event.update.content.type === 'text' ? [event.update.content.text] : []));

describe('Chat', () => {
  it('starts the agent at the first message, and keeps its session for the next', async () => {
    expect(await lines('starts')).toBe(0);
    await chat.send('hello');
    await chat.send('again');
    expect(said()).toEqual(['session-1: hello', 'session-1: again']);
    expect(chat.events.map(({ type }) => type)).toEqual(['message', 'update', 'turnEnded', 'message', 'update', 'turnEnded']);
    expect(await lines('starts')).toBe(1);
  });

  it('keeps when a turn began and ended', async () => {
    const before = Date.now();
    await chat.send('hello');
    const [began, , ended] = chat.events;
    expect(began.time).toBeGreaterThanOrEqual(before);
    expect(ended.time).toBeGreaterThanOrEqual(began.time!);
  });

  it("gives the agent the user's answer to a permission request", async () => {
    const asked = until('permissionAsked');
    const turn = chat.send('ask');
    const event = await asked;
    expect(event).toMatchObject({ toolCall: { title: 'rm -r build' } });
    chat.answerPermission((event as { id: string }).id, 'no');
    await turn;
    expect(said()).toEqual(['you chose no']);
  });

  it("gives the agent the user's answers to its questions", async () => {
    const asked = until('questionsAsked');
    const turn = chat.send('question');
    const event = await asked;
    expect(event).toMatchObject({ message: 'Which colour?', form: { properties: { colour: { type: 'string' } } }, toolCallId: 'call-2' });
    chat.answerQuestions((event as { id: string }).id, { colour: 'green' });
    await turn;
    expect(said()).toEqual(['you like green']);
  });

  it('says which model the agent uses, when it starts and when it changes', async () => {
    env.FAKE_AGENT = 'with models';
    const models = () => chat.events.flatMap((event) => (event.type === 'modelUsed' ? [event.model] : []));
    await chat.send('hello');
    expect(models()).toEqual(['Opus 5.6']);
    await chat.send('model');
    await chat.send('model');
    expect(models()).toEqual(['Opus 5.6', 'Haiku 5.5']);
  });

  it("tells the agent's title for the chat", async () => {
    await chat.send('title');
    expect(titles).toEqual(['Sales by month']);
  });

  it("runs the agent's CDP commands in the Data App, and gives it the result", async () => {
    runCdp = async ({ method }) => {
      if (method === 'Page.navigate') throw new Error('not allowed');
      return method === 'Page.captureScreenshot' ? { data: 'cGljdHVyZQ==' } : { ran: method };
    };
    await chat.send('cdp data-app Runtime.evaluate');
    await chat.send('cdp data-app Page.captureScreenshot');
    await chat.send('cdp data-app Page.navigate');
    expect(said().map((text) => JSON.parse(text))).toEqual([
      [false, { type: 'text', text: '{"ran":"Runtime.evaluate"}' }],
      [false, { type: 'image', data: 'cGljdHVyZQ==', mimeType: 'image/png' }],
      [true, { type: 'text', text: 'not allowed' }],
    ]);
  });

  it('keeps what a tool said, but no picture, nor copies of the result', async () => {
    await chat.send('picture');
    expect(JSON.stringify(chat.events)).not.toContain('cGljdHVyZQ==');
    expect(chat.events).toMatchObject([{}, {
      update: { toolCallId: 'call-3', content: [{ content: { text: 'taken' } }], _meta: { claudeCode: { toolName: 'see' } } },
    }, {}]);
  });

  it('stops a turn, and takes back what it asked', async () => {
    const asked = until('permissionAsked');
    const turn = chat.send('ask');
    await asked;
    await chat.stop();
    await turn;
    expect(chat.events.slice(-2)).toEqual([expect.objectContaining({ type: 'permissionAnswered', optionId: undefined }), expect.objectContaining({ type: 'turnEnded', stopReason: 'cancelled' })]);

    const questions = until('questionsAsked');
    const second = chat.send('question');
    await questions;
    await chat.stop();
    await second;
    expect(chat.events.slice(-2)).toEqual([expect.objectContaining({ type: 'questionsAnswered', answers: undefined }), expect.objectContaining({ type: 'turnEnded', stopReason: 'cancelled' })]);

    const working = until('update');
    const third = chat.send('work');
    await working;
    await chat.stop();
    await third;
    expect(chat.events.at(-1)).toMatchObject({ type: 'turnEnded', stopReason: 'cancelled' });
  });

  it('stops a turn before the agent has started', async () => {
    const turn = chat.send('hello');
    await chat.stop();
    await turn;
    expect(said()).toEqual([]);
    expect(chat.events.at(-1)).toMatchObject({ type: 'turnEnded', stopReason: 'cancelled' });
  });

  it('keeps the session when the agent refuses a message', async () => {
    await chat.send('refuse');
    expect(chat.events.at(-1)).toMatchObject({ type: 'turnFailed', problem: expect.stringContaining('usage limit reached') });
    await chat.send('hello');
    expect(said()).toEqual(['session-1: hello']);
    expect(await lines('starts')).toBe(1);
  });

  it('says so when the agent stops, and starts it again for the next message', async () => {
    await chat.send('crash');
    expect(chat.events.at(-1)).toMatchObject({ type: 'turnFailed', problem: expect.stringContaining('Claude Code stopped'), log: expect.stringContaining('out of memory') });
    await chat.send('hello');
    expect(said()).toEqual(['session-1: hello']);
    expect(await lines('starts')).toBe(2);
  });

  it('tells the user to sign in, and tries again with the next message', async () => {
    env.FAKE_AGENT = 'signed out';
    await chat.send('hello');
    expect(chat.events.at(-1)).toMatchObject({ type: 'turnFailed', problem: expect.stringContaining("isn't signed in") });
    delete env.FAKE_AGENT;
    await chat.send('hello');
    expect(chat.events.at(-1)).toMatchObject({ type: 'turnEnded', stopReason: 'end_turn' });
  });

  it('goes on with an earlier chat in the same session, and says so when the agent no longer has it', async () => {
    await chat.send('hello');
    await chat.close();
    chat = chatWith({ events: chat.events, sessionId: sessions[0] });
    await chat.send('again');
    expect(said()).toEqual(['session-1: hello', 'session-1: again']);
    expect(chat.events.map(({ type }) => type)).not.toContain('sessionLost');

    await chat.close();
    env.FAKE_AGENT = 'forgetful';
    chat = chatWith({ events: chat.events, sessionId: sessions[0] });
    await chat.send('hi');
    expect(said().at(-1)).toBe('new-session: hi');
    expect(chat.events.map(({ type }) => type)).toContain('sessionLost');
    expect(sessions).toEqual(['session-1', 'session-1', 'new-session']);
  });

  it('ends a turn that it was closed in the middle of', () => {
    const cut: ChatEvent[] = [{ type: 'message', text: 'ask' }, { type: 'permissionAsked', id: '1', toolCall: { toolCallId: 'call-1' }, options: [] }];
    chat = chatWith({ events: [...cut] });
    expect(chat.events.slice(2)).toMatchObject([{ type: 'permissionAnswered', id: '1' }, { type: 'turnFailed' }]);
    expect(chatWith({ events: [...chat.events] }).events).toEqual(chat.events);
  });

  it('tells the agent once which file the user looks at', async () => {
    await chat.send('look', '/project/apps/a b.html');
    await chat.send('look', '/project/apps/a b.html');
    await chat.send('look', '/project/apps/c.html');
    expect(said()).toEqual(['file:///project/apps/a%20b.html', 'nothing', 'file:///project/apps/c.html']);
  });

  it('says so when the agent cannot start', async () => {
    chat = new Chat(async () => ({ program: '/nowhere/agent', cwd: dir, env }), { onEvent: () => {}, onSession: () => {}, onTitle: () => {}, onCdpCommand: async () => ({}) });
    await chat.send('hello');
    expect(chat.events.at(-1)).toMatchObject({ type: 'turnFailed', log: expect.stringContaining('ENOENT') });
  });

  it('stops the agent when it closes, and says nothing more', async () => {
    const working = until('update');
    const turn = chat.send('work');
    await working;
    const { length } = chat.events;
    await chat.close();
    await turn;
    expect(await lines('stops')).toBe(1);
    expect(chat.events).toHaveLength(length);
  });
});
