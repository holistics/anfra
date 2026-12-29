import { describe, expect, it } from 'vitest';
import type { AppProblem } from './appProblem';
import { listProblem } from './datasetList';

const known = ['ecommerce.orders', 'hr.staff', 'finance.invoices'];
const say = (problem: AppProblem | undefined) => problem && [
  ...[problem.cause, problem.fix].map((line) => line.map((s) => (typeof s === 'string' ? s : `\`${s.code}\``)).join('')),
  ...(problem.agentHint ? [problem.agentHint] : []),
];

describe('listProblem', () => {
  it('tells a Data App with no list to give one, without naming datasets it can not know', () => {
    expect(say(listProblem(undefined, known))).toEqual([
      "This app doesn't list the datasets it uses, so all its queries fail.",
      'List each one\'s full name in its `<head>`: `<meta name="anfra-datasets" content="…">`',
      'You may ask your agent to "Fix missing anfra-datasets in data apps".',
    ]);
  });

  it('has nothing to say of a list naming only datasets of the repo, or none', () => {
    expect(listProblem(['hr.staff'], known)).toBeUndefined();
    expect(listProblem([], known)).toBeUndefined();
  });

  it('checks no name while the repo\'s datasets can not be told', () => {
    expect(listProblem(['nope'], undefined)).toBeUndefined();
  });

  it('suggests the dataset a misspelt name meant', () => {
    expect(say(listProblem(['ecommerce.oders'], known))).toEqual([
      'This app lists "ecommerce.oders", which isn\'t a dataset in this repo, so queries on it fail.',
      'Did you mean "ecommerce.orders"? Fix the name in its `<meta name="anfra-datasets">`.',
    ]);
  });

  it('says to fix or remove a name close to no dataset', () => {
    expect(say(listProblem(['marketing'], known))).toEqual([
      'This app lists "marketing", which isn\'t a dataset in this repo, so queries on it fail.',
      'Fix the name, or remove it from its `<meta name="anfra-datasets">`.',
    ]);
  });

  it('names several, each with what it may have meant', () => {
    expect(say(listProblem(['ecommerce.oders', 'hr.staf', 'hr.staff'], known))).toEqual([
      'This app lists "ecommerce.oders" and "hr.staf", which aren\'t datasets in this repo, so queries on them fail.',
      'Did you mean "ecommerce.orders" for "ecommerce.oders" and "hr.staff" for "hr.staf"? Fix the names in its `<meta name="anfra-datasets">`.',
    ]);
  });
});
