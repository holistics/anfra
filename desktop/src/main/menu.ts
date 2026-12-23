// The app's menu: Electron's usual one, with projects and tabs.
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
    { label: 'Close project', click: () => focused()?.closeProject() },
    { type: 'separator' },
    { label: 'New Data App', accelerator: 'CmdOrCtrl+T', click: () => focused()?.newTab() },
    { label: 'Close tab', accelerator: 'CmdOrCtrl+W', click: () => focused()?.closeActiveTab() },
    { label: 'Close window', accelerator: 'CmdOrCtrl+Shift+W', click: () => focused()?.window.close() },
    ...(isMac ? [] : [{ role: 'quit' as const }]),
  ];
  // Not the windowMenu role: its Close takes the shortcut that closes a tab.
  const window: MenuItemConstructorOptions[] = [
    { label: 'Next tab', accelerator: 'Ctrl+Tab', click: () => focused()?.showTabAt(1) },
    { label: 'Previous tab', accelerator: 'Ctrl+Shift+Tab', click: () => focused()?.showTabAt(-1) },
    { type: 'separator' },
    { role: 'minimize' },
    ...(isMac ? [{ role: 'zoom' as const }, { type: 'separator' as const }, { role: 'front' as const }] : []),
  ];
  Menu.setApplicationMenu(Menu.buildFromTemplate([
    ...(isMac ? [{ role: 'appMenu' as const }] : []),
    { label: 'File', submenu: file },
    { role: 'editMenu' },
    { role: 'viewMenu' },
    { label: 'Window', submenu: window },
  ]));
}
