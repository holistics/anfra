import { describe, expect, it } from 'vitest';
import type { AppErrorEvent } from '@holistics/anfra-sdk/common';
import { declarationProblem } from './appProblem';

const event = (over: Partial<AppErrorEvent>): AppErrorEvent => ({
  kind: 'app.uncaught', code: 'declaration_invalid', message: 'Give each app its own.', at: '2026-12-25T00:00:00.000Z', mount: 1, ...over,
});

describe('declarationProblem', () => {
  it.each(['app.uncaught', 'app.markup'] as const)('says the fix that the SDK gives for a declaration mistake (%s)', (kind) => {
    expect(declarationProblem(event({ kind }))).toMatchObject({ fix: ['Give each app its own.'] });
  });

  it('leaves other errors to the panel', () => {
    expect(declarationProblem(event({ code: 'query_failed', kind: 'call.query' }))).toBeUndefined();
    expect(declarationProblem(event({ code: undefined }))).toBeUndefined();
    expect(declarationProblem(event({ kind: 'app.listener' }))).toBeUndefined();
  });
});
