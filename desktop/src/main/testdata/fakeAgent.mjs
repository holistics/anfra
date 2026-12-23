#!/usr/bin/env node
// Stands in for an ACP agent in tests. What the user says is what it does.
import { appendFileSync } from 'node:fs';
import { Readable, Writable } from 'node:stream';
import { agent, methods, ndJsonStream, RequestError } from '@agentclientprotocol/sdk';

const turns = new Map(); // the prompt being worked on, by session: ends it as cancelled
let sessions = 0;
let canAsk = false;

appendFileSync('starts', 'started\n');
process.on('SIGTERM', () => { appendFileSync('stops', 'stopped\n'); process.exit(0); });

const app = agent({ name: 'fake' })
  .onRequest(methods.agent.initialize, ({ params }) => {
    canAsk = Boolean(params.clientCapabilities.elicitation?.form);
    return { protocolVersion: params.protocolVersion, agentCapabilities: {} };
  })
  .onRequest(methods.agent.session.new, () => {
    if (process.env.FAKE_AGENT === 'signed out') throw RequestError.authRequired();
    if (process.env.FAKE_AGENT === 'forgetful') return { sessionId: 'new-session' };
    sessions += 1;
    return { sessionId: `session-${sessions}` };
  })
  .onRequest(methods.agent.session.resume, () => {
    if (process.env.FAKE_AGENT === 'forgetful') throw RequestError.resourceNotFound();
    return {};
  })
  .onNotification(methods.agent.session.cancel, ({ params }) => turns.get(params.sessionId)?.())
  .onRequest(methods.agent.session.prompt, async ({ params: { sessionId, prompt }, client }) => {
    const say = (text) => client.notify(methods.client.session.update, {
      sessionId, update: { sessionUpdate: 'agent_message_chunk', content: { type: 'text', text } },
    });
    const [{ text }, file] = prompt;
    if (text === 'look') {
      await say(file?.uri ?? 'nothing');
      return { stopReason: 'end_turn' };
    }
    if (text === 'crash') { console.error('out of memory'); process.exit(2); }
    if (text === 'refuse') throw RequestError.internalError(undefined, 'usage limit reached');
    if (text === 'ask') {
      const { outcome } = await client.request(methods.client.session.requestPermission, {
        sessionId,
        toolCall: { toolCallId: 'call-1', title: 'rm -r build' },
        options: [{ optionId: 'yes', name: 'Allow', kind: 'allow_once' }, { optionId: 'no', name: 'Reject', kind: 'reject_once' }],
      });
      if (outcome.outcome === 'cancelled') return { stopReason: 'cancelled' };
      await say(`you chose ${outcome.optionId}`);
      return { stopReason: 'end_turn' };
    }
    if (text === 'question' && canAsk) {
      const answer = await client.request(methods.client.elicitation.create, {
        sessionId, toolCallId: 'call-2', mode: 'form', message: 'Which colour?', requestedSchema: { type: 'object', properties: { colour: { type: 'string' } } },
      });
      if (answer.action === 'cancel') return { stopReason: 'cancelled' };
      await say(`you like ${answer.content.colour}`);
      return { stopReason: 'end_turn' };
    }
    if (text === 'work') {
      await say('working');
      return new Promise((resolve) => { turns.set(sessionId, () => resolve({ stopReason: 'cancelled' })); });
    }
    await say(`${sessionId}: ${text}`);
    return { stopReason: 'end_turn' };
  });

await app.connect(ndJsonStream(Writable.toWeb(process.stdout), Readable.toWeb(process.stdin))).closed;
