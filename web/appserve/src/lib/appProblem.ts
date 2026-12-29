// What the author of a Data App has to fix for it to work, as the banner over the app says it.
import type { AppErrorEvent } from '@holistics/anfra-sdk/common';

/** A piece of a banner line: text, or code the reader writes, as the code it is. */
export type Segment = string | { code: string };

/** A banner: what fails and why, then how to fix it, and what to ask an agent, when it can. */
export interface AppProblem {
  cause: Segment[];
  fix: Segment[];
  agentHint?: string;
}

/**
 * The problem a runtime error is, when it's a mistake in what the app declares that nothing in it
 * caught: an app without a name of its own, a name that isn't allowed, or a mark that names an app
 * by its position. The SDK's message says how to fix it. Undefined for any other error.
 */
export function declarationProblem (event: AppErrorEvent): AppProblem | undefined {
  if (event.code !== 'declaration_invalid' || !(event.kind === 'app.uncaught' || event.kind === 'app.markup')) return undefined;
  return {
    cause: ['This app has a mistake in what it declares, so parts of it may not work.'],
    fix: [event.message],
    agentHint: 'You may ask your agent to "Fix declaration_invalid errors in data apps".',
  };
}
