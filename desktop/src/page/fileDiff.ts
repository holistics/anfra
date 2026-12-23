// The lines a change adds to a file and takes out of it.
import { structuredPatch } from 'diff';

export interface DiffLine { change: 'added' | 'removed' | 'same', text: string }

const CHANGES: Record<string, DiffLine['change']> = { '+': 'added', '-': 'removed', ' ': 'same' };
/** Lines kept around a change. */
const CONTEXT = 3;
/** Finding the shortest diff of two long texts that share little can take minutes. */
const TIMEOUT_MS = 500;

/** The parts of the file that change, each with a few lines around it, or undefined when that takes too long to find. */
export function fileDiff (oldText: string, newText: string): DiffLine[][] | undefined {
  const patch = structuredPatch('', '', oldText, newText, '', '', { context: CONTEXT, timeout: TIMEOUT_MS });
  return patch?.hunks.map(({ lines }) => lines
    .filter((line) => line[0] in CHANGES) // not the note on a missing last newline
    .map((line) => ({ change: CHANGES[line[0]], text: line.slice(1) })));
}
