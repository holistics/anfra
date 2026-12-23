// The app's menu: Electron's usual one, with projects under File.
import { BrowserWindow, Menu } from 'electron';
import { ProjectWindow } from './projectWindow';

export function setMenu (openWindow: () => ProjectWindow): void {
  const openProject = () => {
    const focused = ProjectWindow.of(BrowserWindow.getFocusedWindow());
    // One project per window: a window that has one keeps it.
    void (focused?.state.view === 'start' ? focused : openWindow()).choose();
  };
  Menu.setApplicationMenu(Menu.buildFromTemplate([
    ...(process.platform === 'darwin' ? [{ role: 'appMenu' as const }] : []),
    {
      label: 'File',
      submenu: [
        { label: 'New window', accelerator: 'CmdOrCtrl+Shift+N', click: () => { openWindow(); } },
        { label: 'Open project…', accelerator: 'CmdOrCtrl+O', click: openProject },
        { type: 'separator' },
        process.platform === 'darwin' ? { role: 'close' } : { role: 'quit' },
      ],
    },
    { role: 'editMenu' },
    { role: 'viewMenu' },
    { role: 'windowMenu' },
  ]));
}
