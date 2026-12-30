import { expect, it } from 'vitest';
import { readDataAppCommands } from './dataAppCommands';

it('takes only the text of the commands from the answer', () => {
  const inspect = { id: 'inspect.toggle', title: 'Inspect', icon: 'inspect', shortcut: 'Alt+Shift+I', disabled: undefined, pressed: true };
  expect(readDataAppCommands([
    { ...inspect, run: 'rm -rf', group: 'Project' }, { id: 'no-title' }, { id: {}, title: 'No id' }, { id: 'long', title: 'x'.repeat(201) }, null,
  ])).toEqual([inspect]);
  expect(readDataAppCommands({ length: 1, 0: inspect })).toEqual([]);
  expect(readDataAppCommands(Array.from({ length: 1000 }, () => inspect))).toHaveLength(100);
});
