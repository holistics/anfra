// A chat with the agent: everything that happened in it, in order, which is all the page draws.
import type { SessionUpdate } from '@agentclientprotocol/sdk';
import type { ChatEvent, FormAnswers } from '../bridge';
import { AgentError, AgentSession, type AgentCommand } from './agentSession';
import type { CdpCommand } from './dataAppDebugger';

export interface ChatListener {
  onEvent (event: ChatEvent, at: number): void;
  /** The chat goes on in this session with the agent. */
  onSession (sessionId: string): void;
  /** The agent gave the chat a title. */
  onTitle (title: string): void;
  /** The agent runs a CDP command in the chat's Data App, which this answers with its result. */
  onCdpCommand (command: CdpCommand): Promise<object>;
}

/** A chat from before: what happened in it, and its session with the agent, if it got one. */
export interface EarlierChat { events: ChatEvent[], sessionId?: string }

/** The updates a chat shows. The others tell of its title, and the agent's commands and cost. */
const SHOWN = new Set<SessionUpdate['sessionUpdate']>(['agent_message_chunk', 'agent_thought_chunk', 'tool_call', 'tool_call_update', 'plan']);

/** How long after a turn a file can still be its work: the server tells of one a moment after it is written. */
const JUST_WORKED_MS = 3_000;

export class Chat {
  readonly events: ChatEvent[];
  private sessionId: string | undefined;
  /** The file the agent was last told the user looks at. */
  private toldFile: string | undefined;
  private turnEndedAt = -Infinity;
  private session: AgentSession | undefined;
  private inTurn = false;
  private stopAsked = false;
  private closed = false;
  /** What the agent asked and the user hasn't answered, by id: each takes the answer, or none when it is too late for one. */
  private readonly permissions = new Map<string, (optionId?: string) => void>();
  private readonly questions = new Map<string, (answers?: FormAnswers) => void>();

  /** `agentCommand` is asked for at the first message, which starts the agent. */
  constructor (
    private readonly agentCommand: () => Promise<AgentCommand>,
    private readonly listener: ChatListener,
    earlier: EarlierChat = { events: [] },
  ) {
    this.events = earlier.events;
    this.sessionId = earlier.sessionId;
    for (const event of endOfCutTurn(this.events)) this.add(event);
  }

  /** Whether the agent hasn't finished with the last message. It may be waiting for the user's answer. */
  get working (): boolean { return this.inTurn; }

  /** Whether the agent is working, or was a moment ago. */
  get justWorked (): boolean { return this.inTurn || Date.now() - this.turnEndedAt < JUST_WORKED_MS; }

  /**
   * Sends the user's message, and resolves once the agent is done with it. One at a time. `file` is what the
   * user looks at beside the chat, which the agent is told once.
   */
  async send (text: string, file?: string): Promise<void> {
    if (this.inTurn || this.closed) return;
    this.inTurn = true;
    this.stopAsked = false;
    this.add({ type: 'message', text });
    try {
      const session = await this.openSession();
      if (this.stopAsked) {
        this.add({ type: 'turnEnded', stopReason: 'cancelled' });
        return;
      }
      const turn = session.prompt(text, file === this.toldFile ? undefined : file);
      this.toldFile = file;
      this.add({ type: 'turnEnded', stopReason: await turn });
    } catch (err) {
      // An agent that is still there keeps the conversation: the next message goes on with it.
      if (this.session?.stopped) this.session = undefined;
      this.add({ type: 'turnFailed', problem: (err as Error).message, log: err instanceof AgentError ? err.log : '' });
    } finally {
      this.cancelRequests();
      this.inTurn = false;
      this.turnEndedAt = Date.now();
    }
  }

  /** Stops the agent's work on the last message. */
  async stop (): Promise<void> {
    if (!this.inTurn) return;
    this.stopAsked = true;
    this.cancelRequests();
    await this.session?.cancel().catch(() => {}); // not open yet, or stopped: send() ends the turn
  }

  /** Answers a permission request with one of its options. */
  answerPermission (id: string, optionId: string): void { this.permissions.get(id)?.(optionId); }

  /** Answers the agent's questions. One that is left out is skipped. */
  answerQuestions (id: string, answers: FormAnswers): void { this.questions.get(id)?.(answers); }

  /** Ends the chat, and its agent. */
  async close (): Promise<void> {
    this.closed = true;
    this.cancelRequests();
    await this.session?.stop();
  }

  private async openSession (): Promise<AgentSession> {
    if (this.session) return this.session;
    const command = await this.agentCommand();
    if (this.closed) throw new AgentError('The chat is closed');
    const session = new AgentSession(command, {
      onUpdate: (update) => {
        if (SHOWN.has(update.sessionUpdate)) this.add({ type: 'update', update: withoutUnshown(update) });
        else if (update.sessionUpdate === 'session_info_update' && update.title && !this.closed) this.listener.onTitle(update.title);
      },
      onModel: (model) => { if (model !== this.model) this.add({ type: 'modelUsed', model }); },
      onPermission: ({ toolCall, options }) => new Promise((resolve) => {
        const id = String(this.events.length);
        this.permissions.set(id, (optionId) => {
          this.permissions.delete(id);
          this.add({ type: 'permissionAnswered', id, optionId });
          resolve(optionId === undefined ? { outcome: 'cancelled' } : { outcome: 'selected', optionId });
        });
        this.add({ type: 'permissionAsked', id, toolCall, options });
      }),
      onQuestions: ({ message, requestedSchema, ...scope }) => new Promise((resolve) => {
        const id = String(this.events.length);
        this.questions.set(id, (answers) => {
          this.questions.delete(id);
          this.add({ type: 'questionsAnswered', id, answers });
          resolve(answers ? { action: 'accept', content: answers } : { action: 'cancel' });
        });
        const toolCallId = 'toolCallId' in scope ? scope.toolCallId ?? undefined : undefined;
        this.add({ type: 'questionsAsked', id, message, form: requestedSchema, toolCallId });
      }),
      onCdpCommand: (command) => this.listener.onCdpCommand(command),
    });
    this.session = session;
    try {
      const sessionId = await session.open(this.sessionId);
      if (this.sessionId && sessionId !== this.sessionId) this.add({ type: 'sessionLost' });
      this.sessionId = sessionId;
      this.toldFile = undefined;
      if (!this.closed) this.listener.onSession(sessionId);
    } catch (err) {
      await session.stop();
      throw err;
    }
    return session;
  }

  /** The model the agent last worked with. */
  private get model (): string | undefined {
    const used = this.events.findLast(({ type }) => type === 'modelUsed');
    return used?.type === 'modelUsed' ? used.model : undefined;
  }

  private cancelRequests (): void {
    for (const giveUp of [...this.permissions.values(), ...this.questions.values()]) giveUp();
  }

  private add (event: ChatEvent): void {
    if (this.closed) return;
    const timed = event.type === 'update' ? event : { ...event, time: Date.now() };
    this.events.push(timed);
    this.listener.onEvent(timed, this.events.length - 1);
  }
}

/** The update without what a tool call tells that the chat never shows: pictures, and copies of the result. They can take megabytes. */
function withoutUnshown (update: SessionUpdate): SessionUpdate {
  if (update.sessionUpdate !== 'tool_call' && update.sessionUpdate !== 'tool_call_update') return update;
  const { rawOutput: _copy, ...shown } = update;
  if (shown.content) shown.content = shown.content.filter((part) => part.type !== 'content' || part.content.type !== 'image');
  const claudeCode = shown._meta?.claudeCode as { toolResponse?: unknown } | undefined;
  if (claudeCode?.toolResponse !== undefined) shown._meta = { ...shown._meta, claudeCode: { ...claudeCode, toolResponse: undefined } };
  return shown;
}

/** What ends a turn that the chat, or the whole app, closed in the middle of. */
function endOfCutTurn (events: ChatEvent[]): ChatEvent[] {
  const turn = events.slice(Math.max(0, events.findLastIndex(({ type }) => type === 'message')));
  if (!turn.length || turn.some(({ type }) => type === 'turnEnded' || type === 'turnFailed')) return [];
  const answered = new Set(turn.flatMap((event) => (event.type === 'permissionAnswered' || event.type === 'questionsAnswered' ? [event.id] : [])));
  return [
    ...turn.flatMap((event): ChatEvent[] => {
      if (event.type === 'permissionAsked' && !answered.has(event.id)) return [{ type: 'permissionAnswered', id: event.id }];
      if (event.type === 'questionsAsked' && !answered.has(event.id)) return [{ type: 'questionsAnswered', id: event.id }];
      return [];
    }),
    { type: 'turnFailed', problem: 'This chat was closed while Claude Code was working. Send a message to go on.', log: '' },
  ];
}
