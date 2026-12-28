import { expect, it } from 'vitest';
import { fileDiff, linesChanged } from './fileDiff';

it('has the changed lines with a few around them, and nothing of the rest', () => {
  const lines = Array.from({ length: 30 }, (_, at) => `line ${at}`);
  const changed = lines.with(10, 'new').filter((line) => line !== 'line 25');
  expect(fileDiff(lines.join('\n'), changed.join('\n'))?.map((part) => part.map(({ change, text }) => `${change} ${text}`))).toEqual([
    ['same line 7', 'same line 8', 'same line 9', 'removed line 10', 'added new', 'same line 11', 'same line 12', 'same line 13'],
    ['same line 22', 'same line 23', 'same line 24', 'removed line 25', 'same line 26', 'same line 27', 'same line 28'],
  ]);
});

it('counts the lines of every change', () => {
  expect(linesChanged([
    { oldText: 'a\nb\n', newText: 'a\nc\nd\n' },
    { oldText: null, newText: 'x\n' },
  ])).toEqual({ added: 3, removed: 1 });
});
