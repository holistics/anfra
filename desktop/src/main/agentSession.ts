// A session with a coding agent: a process of its own, spoken to over the Agent Client Protocol (ACP).
import { spawn, type ChildProcess } from 'node:child_process';
import path from 'node:path';
import { Readable, Writable } from 'node:stream';
import { pathToFileURL } from 'node:url';
import type { SessionUpdate } from '@agentclientprotocol/sdk';
import {
  client, McpOverAcpProvider, methods, ndJsonStream, PROTOCOL_VERSION, RequestError,
  type ClientConnection, type ContentBlock, type CreateElicitationResponse, type ElicitationFormMode, type McpServer, type NewSessionRequest, type RequestPermissionOutcome, type RequestPermissionRequest, type SessionConfigOption, type StopReason,
} from '@agentclientprotocol/sdk/unstable'; // for MCP over ACP
import { CDP_SERVER_NAME, cdpServer } from './cdpServer';
import type { CdpCommand } from './dataAppDebugger';

export interface AgentCommand { program: string, cwd: string, env: NodeJS.ProcessEnv }

export interface AgentListener {
  onUpdate (update: SessionUpdate): void;
  /** The agent works with this model: told when the session opens, and at every change of its options. */
  onModel (name: string): void;
  onPermission (request: RequestPermissionRequest): Promise<RequestPermissionOutcome>;
  onQuestions (form: ElicitationFormMode & { message: string }): Promise<CreateElicitationResponse>;
  /** Runs a CDP command in the Data App of the chat, and answers its result. */
  onCdpCommand (command: CdpCommand): Promise<object>;
}

/** The agent couldn't answer. `log` is the end of what it wrote, when it stopped. */
export class AgentError extends Error {
  constructor (message: string, readonly log = '') { super(message); }
}

const AUTH_REQUIRED = RequestError.authRequired().code;
const NOT_FOUND = RequestError.resourceNotFound().code;
const LOG_LIMIT = 8_000;
const STOP_TIMEOUT_MS = 5_000;

export class AgentSession {
  private readonly child: ChildProcess;
  private readonly connection: ClientConnection;
  /** The app's own MCP server, as the agent is told of it. */
  private readonly cdp: McpServer;
  private readonly exit: Promise<void>;
  private ended = false;
  private log = '';
  private id: string | undefined;

  /** Starts the agent. `open` then opens the session, and `stop` ends both at any time. */
  constructor (private readonly command: AgentCommand, private readonly listener: AgentListener) {
    // Detached makes it a process group, so that a stop can reach what the agent started too.
    const child = spawn(command.program, [], {
      cwd: command.cwd, env: command.env, stdio: ['pipe', 'pipe', 'pipe'], detached: true,
    });
    this.child = child;
    const append = (text: string) => { this.log = (this.log + text).slice(-LOG_LIMIT); };
    child.stderr.on('data', (chunk: Buffer) => append(chunk.toString()));
    child.stdin.on('error', () => {}); // it stopped, which `exit` tells
    this.exit = new Promise((resolve) => {
      const end = () => { this.ended = true; resolve(); };
      child.once('error', (error) => { append(error.message); end(); });
      child.once('close', end);
    });
    const servers = new McpOverAcpProvider();
    this.connection = client({ name: 'anfra-desktop' })
      .onNotification(methods.client.session.update, ({ params: { update } }) => {
        if (update.sessionUpdate === 'config_option_update') this.tellModel(update.configOptions);
        else listener.onUpdate(update as SessionUpdate); // those only the unstable part has aren't shown
      })
      .onRequest(methods.client.session.requestPermission, async ({ params }) => ({ outcome: await listener.onPermission(params) }))
      // The app takes no other kind of question, and says so when the session opens.
      .onRequest(methods.client.elicitation.create, ({ params }) => (params.mode === 'form'
        ? listener.onQuestions(params as ElicitationFormMode & { message: string })
        : { action: 'cancel' }))
      .onRequest(methods.client.mcp.message, servers.handleRequest)
      .connect(ndJsonStream(
        Writable.toWeb(child.stdin) as WritableStream<Uint8Array>,
        Readable.toWeb(child.stdout) as ReadableStream<Uint8Array>,
      ));
    this.cdp = servers.registerServer(this.connection.agent, {
      name: CDP_SERVER_NAME, handler: cdpServer((command) => listener.onCdpCommand(command)).handler,
    }).declaration;
  }

  /** Whether the agent has stopped, so that only a new session can go on. */
  get stopped (): boolean { return this.ended; }

  /**
   * Goes on with the session `earlier`, or opens a new one if there is none, or the agent no longer has it.
   * Answers the id of the one it opened.
   */
  // No system prompt, mode or settings of ours: the agent then follows the user's own setup.
  async open (earlier?: string): Promise<string> {
    return this.asked(async ({ agent }) => {
      const { agentCapabilities } = await agent.request(methods.agent.initialize, {
        protocolVersion: PROTOCOL_VERSION,
        // Without this, the agent can't use its tool for asking the user.
        clientCapabilities: { elicitation: { form: {} } },
        clientInfo: { name: 'anfra-desktop', title: 'anfra Desktop', version: '0.0.0' },
      });
      const setup: NewSessionRequest = { cwd: this.command.cwd, mcpServers: agentCapabilities?.mcpCapabilities?.acp ? [this.cdp] : [] };
      const resumed = earlier === undefined ? undefined : await agent.request(methods.agent.session.resume, { ...setup, sessionId: earlier })
        .then(({ configOptions }) => ({ sessionId: earlier, configOptions }), (err) => {
          if (err instanceof RequestError && err.code === NOT_FOUND) return undefined;
          throw err;
        });
      const { sessionId, configOptions } = resumed ?? await agent.request(methods.agent.session.new, setup);
      this.id = sessionId;
      this.tellModel(configOptions);
      return sessionId;
    });
  }

  /** Sends a message, with a mention of `file` if there is one, and answers why the agent stopped working on it. */
  async prompt (text: string, file?: string): Promise<StopReason> {
    const mention: ContentBlock[] = file ? [{ type: 'resource_link', name: path.basename(file), uri: pathToFileURL(file).href }] : [];
    const { stopReason } = await this.asked(({ agent }) => agent.request(methods.agent.session.prompt, {
      sessionId: this.sessionId, prompt: [{ type: 'text', text }, ...mention],
    }));
    return stopReason;
  }

  /** Asks the agent to stop working on the message. `prompt` then answers `cancelled`. */
  async cancel (): Promise<void> {
    await this.connection.agent.notify(methods.agent.session.cancel, { sessionId: this.sessionId });
  }

  async stop (): Promise<void> {
    if (this.ended) return;
    this.child.kill('SIGTERM');
    const kill = setTimeout(() => this.killGroup(), STOP_TIMEOUT_MS);
    await this.exit;
    clearTimeout(kill);
  }

  private get sessionId (): string {
    if (!this.id) throw new Error('The session is not open');
    return this.id;
  }

  private tellModel (options: SessionConfigOption[] | null | undefined): void {
    const model = modelIn(options ?? []);
    if (model) this.listener.onModel(model);
  }

  private killGroup (): void {
    try {
      if (this.child.pid) process.kill(-this.child.pid, 'SIGKILL');
    } catch { /* it has just stopped */ }
  }

  // Says why a request failed: the agent stopped, wants the user to sign in, or refused it.
  private async asked<Answer> (request: (connection: ClientConnection) => Promise<Answer>): Promise<Answer> {
    try {
      return await request(this.connection);
    } catch (err) {
      if (err instanceof RequestError && err.code === AUTH_REQUIRED) {
        throw new AgentError("Claude Code isn't signed in. Run `claude` in a terminal and sign in, then send your message again.");
      }
      // The connection closes just before the process ends.
      if (this.connection.signal.aborted) {
        await Promise.race([this.exit, new Promise((resolve) => { setTimeout(resolve, 1_000); })]);
        throw new AgentError('Claude Code stopped. Your next message starts it again.', this.log);
      }
      throw new AgentError((err as Error).message);
    }
  }
}

/** The name of the model that the session's options have picked, if the agent tells. */
function modelIn (options: SessionConfigOption[]): string | undefined {
  const picked = options.find(({ category }) => category === 'model');
  if (picked?.type !== 'select') return undefined;
  const model = picked.options.flatMap((option) => ('options' in option ? option.options : option)).find(({ value }) => value === picked.currentValue);
  if (!model) return picked.currentValue;
  // Claude Code names this one "Default (recommended)", and only its description says which model that is.
  return model.value === 'default' ? model.description ?? model.name : model.name;
}
