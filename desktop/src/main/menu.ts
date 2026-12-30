// The app's menu: Electron's usual one, with projects and Data Apps.
import { BrowserWindow, Menu, type MenuItemConstructorOptions } from 'electron';
import { ProjectWindow } from './projectWindow';
import type { Windows } from './windows';

const isMac = process.platform === 'darwin';

export function setMenu (windows: Windows): void {
  const focused = () => BrowserWindow.getFocusedWindow();
  // macOS keeps the menu when no window is open.
  const focusedOrStart = () => focused() ?? windows.showStart().window;
  const closeProject = () => {
    const window = ProjectWindow.of(focused());
    if (window) void windows.closeProject(window);
  };
  const file: MenuItemConstructorOptions[] = [
    { label: 'New project…', accelerator: 'CmdOrCtrl+Shift+N', click: () => { void windows.newProject('blank', focusedOrStart()); } },
    { label: 'New sample project…', click: () => { void windows.newProject('sample', focusedOrStart()); } },
    { label: 'Open project…', accelerator: 'CmdOrCtrl+O', click: () => { void windows.chooseProject(focusedOrStart()); } },
    { label: 'Close project', click: closeProject },
    { type: 'separator' },
    { label: 'New Data App', accelerator: 'CmdOrCtrl+N', click: () => { void ProjectWindow.of(focused())?.newDataApp(); } },
    { label: 'Command palette…', accelerator: 'CmdOrCtrl+K', click: () => { ProjectWindow.of(focused())?.togglePalette(); } },
    { label: 'Settings', accelerator: 'CmdOrCtrl+,', click: () => { ProjectWindow.of(focused())?.showSettings(); } },
    { type: 'separator' },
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
