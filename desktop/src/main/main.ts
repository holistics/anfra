// The desktop app's main process.
import path from 'node:path';
import { app, protocol, session } from 'electron';
import { anfraAt, anfraBinary } from './anfra';
import { APP_SCHEME, appPageResponse } from './appPage';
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
  const anfra = anfraAt(anfraBinary(app.getAppPath()));
  const windows = new Windows(projects, anfra, (project) => new ProjectWindow(project, projects, anfra));

  answerRequests(windows);
  setMenu(windows);
  windows.openLastProject();
  app.on('second-instance', () => { windows.showStart(); });
  app.on('activate', (_event, hasVisibleWindows) => { if (!hasVisibleWindows) windows.showStart(); });
}

app.on('window-all-closed', () => { if (process.platform !== 'darwin') app.quit(); });

// The windows are closed by now, and the servers the app started are stopping.
app.on('will-quit', (event) => {
  const stopped = ProjectWindow.allStopped();
  if (!stopped) return;
  event.preventDefault();
  void stopped.finally(() => app.quit());
});
