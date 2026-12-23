// The desktop app's main process.
import path from 'node:path';
import { app, protocol, session } from 'electron';
import { anfraAt, anfraBinary } from './anfra';
import { APP_SCHEME, appPageResponse } from './appPage';
import { setMenu } from './menu';
import { Projects } from './projects';
import { ProjectWindow } from './projectWindow';
import { answerRequests } from './requests';

protocol.registerSchemesAsPrivileged([
  { scheme: APP_SCHEME, privileges: { standard: true, secure: true, supportFetchAPI: true } },
]);

// One app at a time, so two never write the same files: opening it again opens a window here.
if (app.requestSingleInstanceLock()) void app.whenReady().then(start);
else app.quit();

function start (): void {
  const page = path.join(__dirname, 'page');
  protocol.handle(APP_SCHEME, (request) => appPageResponse(page, request.url));
  // No page of the app needs the camera, the location and the like.
  session.defaultSession.setPermissionRequestHandler((_contents, _permission, decide) => decide(false));

  const projects = new Projects(app.getPath('userData'));
  const anfra = anfraAt(anfraBinary(app.getAppPath()));
  const openWindow = () => new ProjectWindow(projects, anfra);

  answerRequests();
  setMenu(openWindow);
  openWindow();
  app.on('second-instance', openWindow);
  app.on('activate', (_event, hasVisibleWindows) => { if (!hasVisibleWindows) openWindow(); });
}

app.on('window-all-closed', () => { if (process.platform !== 'darwin') app.quit(); });

// The windows are closed by now, and the servers the app started are stopping.
app.on('will-quit', (event) => {
  const stopped = ProjectWindow.serversStopped();
  if (!stopped) return;
  event.preventDefault();
  void stopped.finally(() => app.quit());
});
