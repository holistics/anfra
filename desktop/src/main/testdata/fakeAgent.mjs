#!/usr/bin/env node
// Stands in for an ACP agent in tests. What the user says is what it does.
import { appendFileSync } from 'node:fs';
import { Readable, Writable } from 'node:stream';
import { agent, McpOverAcpCaller, methods, ndJsonStream, RequestError } from '@agentclientprotocol/sdk/unstable';

const turns = new Map(); // the prompt being worked on, by session: ends it as cancelled
let sessions = 0;
let canAsk = false;
let mcpServers = [];
const mcp = new McpOverAcpCaller();
const modelOptions = (currentValue) => [{
  id: 'model', name: 'Model', category: 'model', type: 'select', currentValue,
  options: [{ value: 'default', name: 'Default (recommended)', description: 'Opus 5.6' }, { value: 'haiku', name: 'Haiku 5.5' }],
}];

appendFileSync('starts', 'started\n');
process.on('SIGTERM', () => { appendFileSync('stops', 'stopped\n'); process.exit(0); });

const app = agent({ name: 'fake' })
  .onRequest(methods.agent.initialize, ({ params }) => {
    canAsk = Boolean(params.clientCapabilities.elicitation?.form);
    return { protocolVersion: params.protocolVersion, agentCapabilities: { mcpCapabilities: { acp: true } } };
  })
  .onRequest(methods.agent.session.new, ({ params }) => {
    mcpServers = params.mcpServers;
    if (process.env.FAKE_AGENT === 'signed out') throw RequestError.authRequired();
    if (process.env.FAKE_AGENT === 'forgetful') return { sessionId: 'new-session' };
    sessions += 1;
    return { sessionId: `session-${sessions}`, configOptions: process.env.FAKE_AGENT === 'with models' ? modelOptions('default') : undefined };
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
    if (text.startsWith('cdp ')) {
      const [, name, method] = text.split(' ');
      const { serverId } = mcpServers.find((server) => server.name === name);
      const { result } = await mcp.request(client, serverId, 'tools/call', { name: 'cdp', arguments: { method } });
      await say(JSON.stringify([result.isError ?? false, ...result.content]));
      return { stopReason: 'end_turn' };
    }
    if (text === 'picture') {
      const content = [{ type: 'content', content: { type: 'image', data: 'cGljdHVyZQ==', mimeType: 'image/png' } }, { type: 'content', content: { type: 'text', text: 'taken' } }];
      await client.notify(methods.client.session.update, {
        sessionId, update: { sessionUpdate: 'tool_call', toolCallId: 'call-3', title: 'See', content, rawOutput: content, _meta: { claudeCode: { toolName: 'see', toolResponse: content } } },
      });
      return { stopReason: 'end_turn' };
    }
    if (text === 'model') {
      await client.notify(methods.client.session.update, { sessionId, update: { sessionUpdate: 'config_option_update', configOptions: modelOptions('haiku') } });
      return { stopReason: 'end_turn' };
    }
    if (text === 'title') {
      await client.notify(methods.client.session.update, { sessionId, update: { sessionUpdate: 'session_info_update', title: 'Sales by month' } });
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
