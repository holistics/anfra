import {
  afterEach, beforeEach, describe, expect, it,
} from 'vitest';
import type { MailDraft } from '../../common/types';
import { testFrame } from '../../app/testFrame';
import { invalidRequest } from '../../common/errors';
import setupMail from './frame';

let sent: unknown[];

function setup () {
  const frame = testFrame({
    setups: [['mail', setupMail]],
    answers: {
      'mail.compose': (draft: MailDraft) => {
        if (draft.to === 'nobody') throw invalidRequest("'nobody' in the draft's 'to' isn't an email address.");
        sent.push(draft);
        return null;
      },
    },
  });
  return (draft: MailDraft) => frame.anfra.mail!.compose(draft);
}

const clicked = (isActive: boolean) => {
  Object.defineProperty(window.navigator, 'userActivation', { value: { isActive }, configurable: true });
};

beforeEach(() => {
  sent = [];
});

afterEach(() => {
  delete (window.navigator as { userActivation?: unknown }).userActivation;
});

describe('Anfra.mail.compose, in the frame', () => {
  it('has the host open the draft, as the app wrote it, and resolves with nothing', async () => {
    clicked(true);
    const compose = setup();
    const draft = { to: ['ana@acme.com'], subject: 'Revenue in March', body: 'Revenue fell 12%.\nSee the app.' };

    await expect(compose(draft)).resolves.toBeUndefined();

    expect(sent).toEqual([draft]);
  });

  it("opens nothing without a reader's click, and says to call it from one", async () => {
    clicked(false);
    const compose = setup();

    await expect(compose({ to: 'ana@acme.com' })).rejects.toMatchObject({
      code: 'invalid_request',
      message: "Anfra.mail.compose() opens a draft only on a reader's click. Call it from a click handler, such as a button's.",
    });
    expect(sent).toEqual([]);
  });

  it("rejects with the host's error when the host refuses the draft", async () => {
    clicked(true);
    const compose = setup();

    await expect(compose({ to: 'nobody' })).rejects.toMatchObject({
      code: 'invalid_request', message: "'nobody' in the draft's 'to' isn't an email address.",
    });
  });
});
