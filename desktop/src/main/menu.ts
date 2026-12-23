// The app's menu: Electron's usual one, with projects and Data Apps.
import { BrowserWindow, Menu, type MenuItemConstructorOptions } from 'electron';
import { ProjectWindow } from './projectWindow';

const isMac = process.platform === 'darwin';

export function setMenu (openWindow: () => ProjectWindow): void {
  const focused = () => ProjectWindow.of(BrowserWindow.getFocusedWindow());
  const openProject = () => {
    const window = focused();
    // One project per window: a window that has one keeps it.
    void (window?.state.view === 'start' ? window : openWindow()).choose();
  };
  const file: MenuItemConstructorOptions[] = [
    { label: 'New window', accelerator: 'CmdOrCtrl+Shift+N', click: () => { openWindow(); } },
    { label: 'Open project…', accelerator: 'CmdOrCtrl+O', click: openProject },
    { label: 'Close project', click: () => { void focused()?.closeProject(); } },
    { type: 'separator' },
    { label: 'New Data App', accelerator: 'CmdOrCtrl+N', click: () => { void focused()?.newDataApp(); } },
    // Elsewhere, the Window menu has it.
    isMac ? { role: 'close' } : { role: 'quit' },
  ];
  Menu.setApplicationMenu(Menu.buildFromTemplate([
    ...(isMac ? [{ role: 'appMenu' as const }] : []),
    { label: 'File', submenu: file },
    { role: 'editMenu' },
    { role: 'viewMenu' },
    { role: 'windowMenu' },
  ]));
}
