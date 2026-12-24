// The agent's questions to the user, from the form ACP sends, and the user's answers to them.
import type { ElicitationSchema, EnumOption } from '@agentclientprotocol/sdk';
import type { FormAnswers } from '../bridge';

export interface Choice { value: string, label: string, description?: string }

export interface Question {
  /** The form's field that holds the answer. */
  name: string;
  text: string;
  /** What to choose from. Without any, the user writes the answer. */
  choices: Choice[];
  type: 'text' | 'number' | 'yesOrNo';
  multiple: boolean;
  required: boolean;
  /** The field for an answer in the user's own words, where the question has choices and takes one too. */
  ownAnswer?: string;
}

/** What the page reads of a field, whatever its type. */
interface Field {
  type: string;
  title?: string | null;
  description?: string | null;
  enum?: string[] | null;
  oneOf?: EnumOption[] | null;
  items?: { enum?: string[], anyOf?: EnumOption[] };
}

/** How Claude Code names the field for an answer to `question_0` in the user's own words. */
const ownAnswerTo = (name: string) => `${name}_custom`;

/** The form's questions. `message` is what it says above them, which is the question itself when there is one. */
export function questionsOf (form: ElicitationSchema, message: string): Question[] {
  const fields = Object.entries((form.properties ?? {}) as Record<string, Field>);
  const names = new Set(fields.map(([name]) => name));
  const asked = fields.filter(([name]) => !fields.some(([other]) => name === ownAnswerTo(other)));
  return asked.map(([name, field]) => ({
    name,
    text: field.description || (asked.length === 1 ? message : field.title || name),
    choices: choicesOf(field),
    type: field.type === 'boolean' ? 'yesOrNo' : field.type === 'number' || field.type === 'integer' ? 'number' : 'text',
    multiple: field.type === 'array',
    required: form.required?.includes(name) ?? false,
    ownAnswer: names.has(ownAnswerTo(name)) ? ownAnswerTo(name) : undefined,
  }));
}

function choicesOf (field: Field): Choice[] {
  if (field.type === 'boolean') return [{ value: 'true', label: 'Yes' }, { value: 'false', label: 'No' }];
  const titled = field.oneOf ?? field.items?.anyOf;
  if (titled) return titled.map(({ const: value, title, description }) => ({ value, label: title, description: description ?? undefined }));
  return (field.enum ?? field.items?.enum ?? []).map((value) => ({ value, label: value }));
}

/** The form's answers. `given` is what the user chose and wrote for a question: nothing when they skipped it. */
export function answersTo (questions: Question[], given: (name: string) => string[]): FormAnswers {
  const answers: FormAnswers = {};
  for (const question of questions) {
    const values = given(question.name).map((value) => value.trim()).filter(Boolean);
    const isChoice = (value: string) => question.choices.some((choice) => choice.value === value);
    const chosen = question.choices.length ? values.filter(isChoice) : values;
    const written = values.find((value) => !chosen.includes(value));
    if (written && question.ownAnswer) answers[question.ownAnswer] = written;
    if (!chosen.length) continue;
    if (question.multiple) answers[question.name] = chosen;
    else if (question.type === 'number') answers[question.name] = Number(chosen[0]);
    else if (question.type === 'yesOrNo') answers[question.name] = chosen[0] === 'true';
    else [answers[question.name]] = chosen;
  }
  return answers;
}

/** The answer to a question in words, or undefined when the user skipped it. */
export function answerText (question: Question, answers: FormAnswers): string | undefined {
  const labelOf = (value: unknown) => question.choices.find((choice) => choice.value === String(value))?.label ?? String(value);
  const chosen = answers[question.name];
  const written = question.ownAnswer && answers[question.ownAnswer];
  const words = [...(chosen === undefined ? [] : [chosen].flat().map(labelOf)), ...(written ? [String(written)] : [])];
  return words.length ? words.join(', ') : undefined;
}
