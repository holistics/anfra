// The desktop app's main process.
import path from 'node:path';
import {
  app, BrowserWindow, protocol, session,
} from 'electron';
import { APP_SCHEME, appPageResponse } from './appPage';
import { onRequest } from './requests';
import { openWindow } from './windows';

protocol.registerSchemesAsPrivileged([
  { scheme: APP_SCHEME, privileges: { standard: true, secure: true, supportFetchAPI: true } },
]);

// One app at a time, so two never write the same files: opening it again opens a window here.
if (app.requestSingleInstanceLock()) {
  app.on('second-instance', () => { openWindow(); });
  void app.whenReady().then(start);
} else {
  app.quit();
}

function start (): void {
  const page = path.join(__dirname, 'page');
  protocol.handle(APP_SCHEME, (request) => appPageResponse(page, request.url));
  // No page of the app needs the camera, the location and the like.
  session.defaultSession.setPermissionRequestHandler((_contents, _permission, decide) => decide(false));

  onRequest('app.versions', () => ({ app: app.getVersion(), electron: process.versions.electron }));

  openWindow();
  app.on('activate', () => { if (!BrowserWindow.getAllWindows().length) openWindow(); });
}

app.on('window-all-closed', () => { if (process.platform !== 'darwin') app.quit(); });
