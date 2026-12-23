// A chat with the agent: everything that happened in it, in order, which is all the page draws.
import type { RequestPermissionOutcome } from '@agentclientprotocol/sdk';
import type { ChatEvent } from '../bridge';
import { AgentError, AgentSession, type AgentCommand } from './agentSession';

export class Chat {
  readonly events: ChatEvent[] = [];
  private session: AgentSession | undefined;
  private inTurn = false;
  private stopAsked = false;
  private closed = false;
  /** The permission requests the user hasn't answered, by id. */
  private readonly unanswered = new Map<string, (outcome: RequestPermissionOutcome) => void>();

  /** `agentCommand` is asked for at the first message, which starts the agent. */
  constructor (
    private readonly agentCommand: () => Promise<AgentCommand>,
    private readonly onEvent: (event: ChatEvent, at: number) => void,
  ) {}

  /** Whether the agent hasn't finished with the last message. It may be waiting for the user's answer. */
  get working (): boolean { return this.inTurn; }

  /** Sends the user's message, and resolves once the agent is done with it. One at a time. */
  async send (text: string): Promise<void> {
    if (this.inTurn || this.closed) return;
    this.inTurn = true;
    this.stopAsked = false;
    this.add({ type: 'message', text });
    try {
      const session = await this.openSession();
      const stopReason = this.stopAsked ? 'cancelled' : await session.prompt(text);
      this.add({ type: 'turnEnded', stopReason });
    } catch (err) {
      // An agent that is still there keeps the conversation: the next message goes on with it.
      if (this.session?.stopped) this.session = undefined;
      this.add({ type: 'turnFailed', problem: (err as Error).message, log: err instanceof AgentError ? err.log : '' });
    } finally {
      this.cancelRequests();
      this.inTurn = false;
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
  answer (id: string, optionId: string): void {
    this.settle(id, { outcome: 'selected', optionId });
  }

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
      onUpdate: (update) => this.add({ type: 'update', update }),
      onPermission: ({ toolCall, options }) => new Promise((resolve) => {
        const id = String(this.events.length);
        this.unanswered.set(id, resolve);
        this.add({ type: 'permissionAsked', id, toolCall, options });
      }),
    });
    this.session = session;
    try {
      await session.open();
    } catch (err) {
      await session.stop();
      throw err;
    }
    return session;
  }

  private cancelRequests (): void {
    for (const id of [...this.unanswered.keys()]) this.settle(id, { outcome: 'cancelled' });
  }

  private settle (id: string, outcome: RequestPermissionOutcome): void {
    const resolve = this.unanswered.get(id);
    if (!resolve) return;
    this.unanswered.delete(id);
    this.add({ type: 'permissionAnswered', id, optionId: outcome.outcome === 'selected' ? outcome.optionId : undefined });
    resolve(outcome);
  }

  private add (event: ChatEvent): void {
    if (this.closed) return;
    this.events.push(event);
    this.onEvent(event, this.events.length - 1);
  }
}
