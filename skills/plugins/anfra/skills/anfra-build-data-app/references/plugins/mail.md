# Plugin: mail

`Anfra.mail.compose()`, from the `mail` plugin. It is there only where the host installed the
plugin: check `Anfra.plugins.has('mail')` before offering it, and leave the button out when it is
missing (see [api.md](../api.md#plugins)).

`Anfra.mail.compose()` opens a draft email in the reader's own mail app, with the recipients,
subject and body the app fills in. The reader edits it and sends it, or doesn't. Nothing is sent
for them. The call resolves once the host has opened the draft's `mailto:` link, and the app can't
tell whether a mail app opened.

```js
shareButton.addEventListener('click', async () => {
  const { rows } = byRegion.result;
  const lines = rows.map((row) => `${row.region}: ${row.revenue}`);
  try {
    await Anfra.mail.compose({
      to: Anfra.user.email,                      // or a list: ['ana@acme.com', 'bo@acme.com']
      subject: 'Revenue by region, March',
      body: ['Revenue by region:', '', ...lines].join('\n'),
    });
  } catch (err) {
    showMessage(err.message);                    // e.g. the draft is too long
  }
});
```

- Fields, all optional: `to`, `cc`, `bcc` (one address or a list), `subject` (one line), `body`.
- **Call it from a click handler**, directly. Without a reader's click it rejects, and nothing opens.
  Don't await a query between the click and the call, because a click counts only for a moment.
  Build the body from the result already shown.
- **The body is plain text.** HTML shows as its tags, and a draft has no attachments. Use line
  breaks (`\n`), and format numbers as words the reader would write.
- **Keep it short.** A draft whose link passes 2,000 characters is refused, and text that isn't
  ASCII (accents, Vietnamese, CJK) takes 6 to 12 characters a letter. Summarise the top rows, and
  point to the app for the rest, rather than listing every row.
- An address is plain, `ana@acme.com`, one per item, with no display name (`Ana <ana@acme.com>`)
  and no character a reader can't see, such as a zero-width space pasted from elsewhere.
- Rejects with an `invalid_request` error that says what to fix: an address that isn't one, a
  subject over one line, a draft too long, or more than 3 drafts in 10 seconds. Show its `message`.
- A reader with no mail app set up (some webmail users) sees nothing happen. Label the button for
  what it does ("Email this summary") so a reader knows to look for their mail app.
