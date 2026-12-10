/**
 * `mail`: a draft email in the reader's own mail app, its recipients, subject and plain-text body
 * filled in by the Data App (`Anfra.mail.compose()`), for the reader to edit and send. Nothing is
 * sent from here. The host page opens a `mailto:` link, because the frame's sandbox can't.
 */
import { invalidRequest } from '../../common/errors';
import type { MailDraft } from '../../common/types';
import { definePlugin, type MountContext, type Plugin } from '../../host/plugin';
import { PLUGIN_VERSION } from '../version';
import setup from 'anfra-sdk:setup/mail';

/**
 * The longest `mailto:` link opened by default. Some mail apps and systems cut off or drop a
 * longer one, and the page can't tell when they do, so a longer draft is refused instead.
 */
const MAX_LINK_LENGTH = 2000;

/** Drafts a frame may open: this many in this window, so an app can't flood the reader with them. */
const DRAFTS_PER_WINDOW = 3;
const DRAFT_WINDOW_MS = 10_000;

/**
 * One plain address: a name and a domain around one `@`, with nothing that would end the address
 * or start another field in a `mailto:` link (`,`, `?`, `&`, `%`), and no display name or comment.
 */
const ADDRESS = /^[^\s@<>()[\]\\,;:"%?&]+@[^\s@<>()[\]\\,;:"%?&]+$/u;

/**
 * A character a reader can't see (a control, a zero-width space, a bidi override, a blank filler),
 * which would make the mail app show the reader another address than the one the draft goes to.
 * Combining marks stay allowed, since addresses in many scripts need them.
 */
const INVISIBLE = /[\p{Cc}\p{Cf}\p{Default_Ignorable_Code_Point}\u2028\u2029\u2800]/u;
const MAX_ADDRESS_LENGTH = 254;

const RECIPIENTS = ['to', 'cc', 'bcc'] as const;

/** `text`, a draft's `field`, percent-encoded as a `mailto:` link's part, keeping `@` readable. */
function encoded (text: string, field: keyof MailDraft): string {
  try {
    return encodeURIComponent(text).replace(/%40/g, '@');
  } catch {
    // A lone surrogate, which no mail app could show either.
    throw invalidRequest(`The draft's '${field}' has half of a character, often from cutting text in the middle of an emoji. `
      + 'Cut it between characters, or remove the half.');
  }
}

/** The addresses in one recipient field, each checked and encoded for a `mailto:` link, or none. */
function encodedAddresses (value: unknown, field: typeof RECIPIENTS[number]): string[] {
  if (value === undefined) return [];
  const list = typeof value === 'string' ? [value] : value;
  if (!Array.isArray(list) || !list.every((item) => typeof item === 'string')) {
    throw invalidRequest(`The draft's '${field}' must be an email address, or a list of them.`);
  }
  return list.map((item: string) => {
    const address = item.trim();
    const shown = address.length > 80 ? `${address.slice(0, 80)}…` : address;
    const invisible = INVISIBLE.exec(address)?.[0];
    if (invisible) {
      const codePoint = `U+${invisible.codePointAt(0)!.toString(16).toUpperCase().padStart(4, '0')}`;
      throw invalidRequest(`'${shown}' in the draft's '${field}' has a character a reader can't see (${codePoint}). Remove it from the address.`);
    }
    if (address.length > MAX_ADDRESS_LENGTH || !ADDRESS.test(address)) {
      throw invalidRequest(`'${shown}' in the draft's '${field}' isn't an email address. Write it as name@domain, without a display name.`);
    }
    return encoded(address, field);
  });
}

/**
 * The `mailto:` link that opens `draft` in a mail app (RFC 6068), refused when a field isn't what
 * `MailDraft` says or the link would be longer than `maxLength`. The addresses are checked and
 * encoded here, so a draft can't add a field of its own (a hidden `bcc`) through one; the subject
 * is one line for the same reason. The body's line breaks become CRLF, as the RFC asks.
 */
export function mailtoLink (draft: unknown, maxLength = MAX_LINK_LENGTH): string {
  if (typeof draft !== 'object' || draft === null || Array.isArray(draft)) {
    throw invalidRequest('A draft must be an object with any of to, cc, bcc, subject, and body.');
  }
  const { subject, body } = draft as MailDraft;
  const [to, cc, bcc] = RECIPIENTS.map((field) => encodedAddresses((draft as MailDraft)[field], field));
  if (subject !== undefined && typeof subject !== 'string') throw invalidRequest("The draft's 'subject' must be text.");
  if (subject && /[\p{Cc}\u2028\u2029]/u.test(subject)) {
    throw invalidRequest("The draft's 'subject' must be one line, without line breaks or tabs.");
  }
  if (body !== undefined && typeof body !== 'string') throw invalidRequest("The draft's 'body' must be text.");

  const fields: string[] = [];
  if (cc.length) fields.push(`cc=${cc.join(',')}`);
  if (bcc.length) fields.push(`bcc=${bcc.join(',')}`);
  if (subject) fields.push(`subject=${encoded(subject, 'subject')}`);
  // Every kind of line break, the Unicode ones too, as the CRLF the RFC asks for.
  if (body) fields.push(`body=${encoded(body.replace(/\r\n|[\r\n\u0085\u2028\u2029]/g, '\r\n'), 'body')}`);
  const link = `mailto:${to.join(',')}${fields.length ? `?${fields.join('&')}` : ''}`;
  if (link.length > maxLength) {
    throw invalidRequest(`The draft is too long to open in a mail app. Its link is ${link.length.toLocaleString('en-US')} characters, `
      + `and this host opens links of at most ${maxLength.toLocaleString('en-US')}. Shorten the body or the subject, or send it to fewer recipients.`);
  }
  return link;
}

/**
 * Open `link` from the host's page, by clicking a hidden link to it, in a new tab. A reader whose
 * browser hands `mailto:` links to a webmail site gets it in that tab, and keeps the Data App in
 * this one. Where a mail app on the computer takes the link, the browser may show the new tab for
 * a moment.
 */
function openMailApp (doc: Document, link: string): void {
  const a = doc.createElement('a');
  a.href = link;
  a.target = '_blank';
  a.rel = 'noopener';
  a.style.display = 'none';
  doc.body.appendChild(a);
  a.click();
  a.remove();
}

export interface MailPluginOptions {
  /**
   * The longest `mailto:` link the plugin opens, in characters: a positive whole number, 2000
   * unless set. Raise it on a host whose readers' mail apps take longer links.
   */
  maxLinkLength?: number;
}

/**
 * Installing it is the host's opt-in to drafts: a Data App opens one in the reader's mail app on
 * their click, filled in as the app chooses. The reader still sends it, or doesn't.
 */
export function mailPlugin (options: MailPluginOptions = {}): Plugin {
  const maxLength = options.maxLinkLength ?? MAX_LINK_LENGTH;
  if (!Number.isInteger(maxLength) || maxLength <= 0) {
    throw new RangeError(`mailPlugin's maxLinkLength must be a positive whole number of characters, not ${String(maxLength)}.`);
  }
  // When each frame opened its recent drafts, for the limit.
  const openedAt = new WeakMap<MountContext, number[]>();
  return definePlugin({
    name: 'mail',
    version: PLUGIN_VERSION,
    host: {
      mount (mount) {
        openedAt.set(mount, []);
      },
      calls: {
        /** Open the frame's draft in the reader's mail app: only so many in a window. */
        compose: {
          frame: true,
          handler (draft: unknown, { mount }) {
            const times = mount && openedAt.get(mount);
            if (!mount || !times) throw invalidRequest("mail.compose opens a Data App's draft, so only a Data App's frame can call it.");
            const link = mailtoLink(draft, maxLength);
            const now = Date.now();
            while (times.length && now - times[0] >= DRAFT_WINDOW_MS) times.shift();
            if (times.length >= DRAFTS_PER_WINDOW) {
              throw invalidRequest(`A Data App can open at most ${DRAFTS_PER_WINDOW} drafts in ${DRAFT_WINDOW_MS / 1000} seconds. Try again in a few seconds.`);
            }
            times.push(now);
            openMailApp(mount.document, link);
            return null;
          },
        },
      },
    },
    frame: { setup },
  });
}
