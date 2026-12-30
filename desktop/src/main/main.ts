// The desktop app's main process.
import path from 'node:path';
import {
  app, net, protocol, session,
} from 'electron';
import { loginShellEnv, withAnfra } from './agentEnv';
import { AgentInstall } from './agentInstall';
import { anfraAt, anfraBinary } from './anfra';
import { APP_SCHEME, appPageResponse } from './appPage';
import { claudeCodeRelease } from './claudeCode';
import { setMenu } from './menu';
import { Projects } from './projects';
import { ProjectWindow } from './projectWindow';
import { answerRequests } from './requests';
import { Windows } from './windows';

protocol.registerSchemesAsPrivileged([
  { scheme: APP_SCHEME, privileges: { standard: true, secure: true, supportFetchAPI: true } },
]);

// One app at a time, so two never write the same files: opening it again shows this one's start window.
if (app.requestSingleInstanceLock()) void app.whenReady().then(start);
else app.quit();

function start (): void {
  const page = path.join(__dirname, 'page');
  protocol.handle(APP_SCHEME, (request) => appPageResponse(page, request.url));
  // No page of the app needs the camera, the location and the like.
  session.defaultSession.setPermissionRequestHandler((_contents, _permission, decide) => decide(false));

  const projects = new Projects(app.getPath('userData'));
  const binary = anfraBinary(app.getAppPath());
  const anfra = anfraAt(binary);

  const claudeCode = new AgentInstall(
    claudeCodeRelease(),
    path.join(app.getPath('userData'), 'agents'),
    (url, init) => net.fetch(url, init),
    (state) => ProjectWindow.tellAll('agent.state', state),
  );
  let agentEnv: Promise<NodeJS.ProcessEnv> | undefined; // read once, when the first agent starts
  const claudeCodeIn = async (dir: string) => {
    agentEnv ??= loginShellEnv();
    return { program: claudeCode.program, cwd: dir, env: withAnfra(await agentEnv, binary) };
  };
  const windows = new Windows(
    projects,
    anfra,
    (project) => new ProjectWindow(project, projects, anfra, claudeCodeIn, app.getPath('userData')),
  );

  answerRequests(windows, anfra, claudeCode);
  setMenu(windows);
  windows.openLastProject();
  app.on('second-instance', () => { windows.showStart(); });
  app.on('activate', (_event, hasVisibleWindows) => { if (!hasVisibleWindows) windows.showStart(); });
}

app.on('window-all-closed', () => { if (process.platform !== 'darwin') app.quit(); });

// Asked before any window closes, so that one no keeps them all.
app.on('before-quit', (event) => {
  const mayQuit = ProjectWindow.mayQuit();
  if (!mayQuit) return;
  event.preventDefault();
  void mayQuit.then((may) => { if (may) app.quit(); });
});

// The windows are closed by now, and the servers and agents the app started are stopping.
app.on('will-quit', (event) => {
  const stopped = ProjectWindow.allStopped();
  if (!stopped) return;
  event.preventDefault();
  void stopped.finally(() => app.quit());
});
