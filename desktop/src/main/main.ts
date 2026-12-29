// The desktop app's main process.
import path from 'node:path';
import { app, protocol, session } from 'electron';
import { APP_SCHEME, appPageResponse } from './appPage';
import { openAppWindow } from './appWindow';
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

  const openWindow = () => { openAppWindow({ width: 980, height: 640, title: 'anfra' }, () => {}); };

  answerRequests();
  openWindow();
  app.on('second-instance', openWindow);
  app.on('activate', (_event, hasVisibleWindows) => { if (!hasVisibleWindows) openWindow(); });
}

app.on('window-all-closed', () => { if (process.platform !== 'darwin') app.quit(); });
