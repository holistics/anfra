import { describe, expect, it } from 'vitest';
import type { ElicitationSchema } from '@agentclientprotocol/sdk';
import { answersTo, answerText, questionsOf } from './questions';

// As Claude Code sends its two questions, one with several answers.
const colour = { const: 'blue', title: 'Blue', description: 'Calm' };
const form: ElicitationSchema = {
  type: 'object',
  properties: {
    question_0: { type: 'string', title: 'Accent', description: 'Which colour?', oneOf: [colour, { const: 'red', title: 'Red' }] },
    question_0_custom: { type: 'string', title: 'Other' },
    question_1: { type: 'array', title: 'Sections', description: 'Which sections?', items: { anyOf: [{ const: 'top', title: 'Top' }, { const: 'end', title: 'End' }] } },
    question_1_custom: { type: 'string', title: 'Other' },
  },
};
const given = (answers: Record<string, string[]>) => (name: string) => answers[name] ?? [];

describe('questionsOf', () => {
  it("has one question for each of Claude Code's, which takes an answer in the user's own words", () => {
    expect(questionsOf(form, 'Please answer')).toMatchObject([
      { name: 'question_0', text: 'Which colour?', multiple: false, ownAnswer: 'question_0_custom', choices: [{ value: 'blue', label: 'Blue', description: 'Calm' }, { value: 'red' }] },
      { name: 'question_1', text: 'Which sections?', multiple: true, ownAnswer: 'question_1_custom' },
    ]);
  });

  it('takes the message for the question when there is only one', () => {
    expect(questionsOf({ properties: { question_0: { type: 'string', title: 'Accent' }, question_0_custom: { type: 'string' } } }, 'Which colour?'))
      .toMatchObject([{ text: 'Which colour?' }]);
  });
});

describe('answersTo', () => {
  it('tells a choice from an answer in the user\'s own words', () => {
    const questions = questionsOf(form, '');
    expect(answersTo(questions, given({ question_0: ['red'], question_1: ['top', 'end', ' the map '] })))
      .toEqual({ question_0: 'red', question_1: ['top', 'end'], question_1_custom: 'the map' });
    expect(answersTo(questions, given({ question_0: ['green'] }))).toEqual({ question_0_custom: 'green' });
  });

  it("gives the values the form's types ask for", () => {
    const questions = questionsOf({ properties: { count: { type: 'integer' }, sure: { type: 'boolean' }, name: { type: 'string' } } }, '');
    expect(answersTo(questions, given({ count: ['3'], sure: ['false'], name: ['x'] }))).toEqual({ count: 3, sure: false, name: 'x' });
  });
});

describe('answerText', () => {
  it('has the labels of the choices, then the own words, or nothing for a skipped question', () => {
    const [first, second] = questionsOf(form, '');
    expect(answerText(second, { question_1: ['top'], question_1_custom: 'the map' })).toBe('Top, the map');
    expect(answerText(first, {})).toBeUndefined();
  });
});
