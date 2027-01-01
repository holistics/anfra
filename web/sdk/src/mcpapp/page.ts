/**
 * The page a chat app shows a Data App in, over MCP Apps. The page is
 * trusted, and the Data App isn't: this holds the connection to the server's tools, and mounts the
 * Data App in the SDK's sandboxed frame, which reaches only what the SDK's bridge allows.
 */
import { App } from '@modelcontextprotocol/ext-apps';
import { coreApiBackend, coreClient, loadDatasets } from '@holistics/anfra-sdk/api';
import type { ApiErrorBody } from '../api/errors';
import type { User } from '@holistics/anfra-sdk/common';
import { createHost, type Host } from '@holistics/anfra-sdk/host';
import { corePlugin } from '@holistics/anfra-sdk/plugins';
import { createAdapter } from './adapter';

/** What open_data_app answers (`opened` in shared/mcpapp). */
interface Opened {
  app: string;
  title: string;
  reader: User;
  allow_origins: string[];
}

const element = (id: string) => document.getElementById(id)!;
const status = element('status');
const frame = element('frame');
const bar = element('bar');
const fullScreen = element('full-screen');

const app = new App({ name: 'anfra Data App', version: '1' }, { availableDisplayModes: ['inline', 'fullscreen'] });
const adapter = createAdapter(app);
let host: Host | undefined;

function fail (message: string) {
  document.body.classList.remove('open');
  frame.hidden = true;
  bar.hidden = true;
  status.hidden = false;
  status.setAttribute('role', 'alert');
  status.textContent = `The Data App can't be opened. ${message}`;
}

function followChatApp () {
  const context = app.getHostContext();
  const scheme = context?.theme ?? (matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light');
  document.documentElement.dataset.theme = scheme;
  host?.setTheme({ scheme });
  bar.hidden = !host || !context?.availableDisplayModes?.includes('fullscreen');
  showDisplayMode(context?.displayMode);
}

function showDisplayMode (mode: string | undefined) {
  const full = mode === 'fullscreen';
  document.body.classList.toggle('full', full);
  fullScreen.textContent = full ? 'Exit full screen' : 'Full screen';
}

async function open (dataApp: Opened) {
  const id = dataApp.app;
  // Nothing is fetched from this address: the adapter reads only the op's name from it.
  const client = coreClient('https://anfra.invalid', adapter.fetch);
  const { data, error } = await client.POST('/core.apps.get', { body: { app: id } });
  if (!data) throw new Error((error as { error: ApiErrorBody }).error.message);

  const { datasets, diagnostics } = await loadDatasets(client, undefined, { dataApp: { id } });
  for (const d of diagnostics) console.warn('anfra:', d.message);

  host = createHost({
    plugins: [corePlugin(coreApiBackend(client, { datasets, dataApp: { id } }))],
    allowOrigins: dataApp.allow_origins,
  });
  document.body.classList.add('open');
  status.hidden = true;
  frame.hidden = false;
  followChatApp();
  const mounted = host.mount({
    container: frame,
    definition: data.definition,
    datasets,
    // A server may not know the reader's time zone, but their browser does.
    user: { ...dataApp.reader, timezone: dataApp.reader.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone },
    title: dataApp.title,
  });
  adapter.followView(mounted, id, dataApp.title);
}

app.ontoolresult = (result) => {
  if (host) return;
  const { error, ...opened } = (result.structuredContent ?? {}) as Partial<Opened> & { error?: { message?: string } };
  if (result.isError || !opened.app) {
    fail(error?.message ?? 'The chat app didn\'t say which one to open.');
    return;
  }
  open(opened as Opened).catch((err: Error) => fail(err.message));
};
app.ontoolcancelled = () => fail('Opening it was cancelled.');
app.onhostcontextchanged = followChatApp;
fullScreen.addEventListener('click', () => {
  const mode = document.body.classList.contains('full') ? 'inline' : 'fullscreen';
  app.requestDisplayMode({ mode }).then((result) => showDisplayMode(result.mode), (err: Error) => console.warn('anfra:', err.message));
});

followChatApp();
app.connect().then(followChatApp, (err: Error) => fail(err.message));
