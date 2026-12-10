/**
 * `mail`'s frame half, `Anfra.mail.compose()`. It asks the host to open a draft, because the
 * frame's sandbox can't open a `mailto:` link. It does so only on a reader's click, so an app can't
 * open the reader's mail app on load by mistake. The host checks the draft.
 */
import { activated } from '../../app/activation';
import type { FrameKernel } from '../../app/kernel';
import type { MailDraft } from '../../common/types';

export default function setup (kernel: FrameKernel): void {
  const { invalidRequest } = kernel.errors;
  kernel.provide({
    /**
     * `Anfra.mail.compose()`: open a draft in the reader's own mail app, filled in, for them to
     * edit and send. Call it from a click handler. Resolves once the host has opened the draft's
     * `mailto:` link. The page can't tell whether a mail app opened. Rejects with an
     * `invalid_request` error naming what to fix.
     */
    compose (draft: MailDraft): Promise<void> {
      // Checked before any await: a click's activation lasts only a moment.
      if (!activated(kernel.window)) {
        return Promise.reject(invalidRequest("Anfra.mail.compose() opens a draft only on a reader's click. Call it from a click handler, such as a button's."));
      }
      return kernel.call('mail.compose', draft ?? {}).then(() => undefined);
    },
  });
}
