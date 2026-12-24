// Answers the page's requests (src/bridge.ts).
import { BrowserWindow, ipcMain, nativeTheme } from 'electron';
import { channelOf, type RequestName, type Requests } from '../bridge';
import type { AgentInstall } from './agentInstall';
import { isAppPage } from './appPage';
import { ProjectWindow } from './projectWindow';

type Answers = {
  [Name in RequestName]: (window: ProjectWindow, input: Requests[Name]['input']) => Requests[Name]['answer'] | Promise<Requests[Name]['answer']>;
};

const answersWith = (agentInstall: AgentInstall): Answers => ({
  'window.state': (window) => window.state,
  'project.choose': (window) => window.choose(),
  'project.open': (window, { dir }) => window.openProject(dir),
  'project.trust': (window) => window.trustProject(),
  'project.retry': (window) => window.retry(),
  'project.close': (window) => window.closeProject(),
  'dataApp.open': (window, input) => window.openDataApp(input.path),
  'file.show': (window, input) => window.showFile(input.path),
  'dataApp.place': (window, { area }) => window.placeDataApp(area),
  'tab.new': (window) => window.newTab(),
  'tab.show': (window, { id }) => window.showTab(id),
  'tab.close': (window, { id }) => window.closeTab(id),
  'agent.state': () => agentInstall.state,
  'agent.install': () => { void agentInstall.install(); },
  'chat.events': (window, { tab }) => window.chatEvents(tab),
  'chat.send': (window, { tab, text }) => window.sendMessage(tab, text),
  'chat.stop': (window, { tab }) => window.stopTurn(tab),
  'chat.answerPermission': (window, { tab, id, optionId }) => window.answerPermission(tab, id, optionId),
  'chat.answerQuestions': (window, { tab, id, answers }) => window.answerQuestions(tab, id, answers),
  'chat.answerUnclaimed': (window, { tab, path, made }) => window.answerUnclaimed(tab, path, made),
  // Every page of the app that follows the device then follows this.
  'theme.set': (_window, { choice }) => { nativeTheme.themeSource = choice; },
});

/** Answers every request. Only a window's own page is answered: any other frame is refused. */
export function answerRequests (agentInstall: AgentInstall): void {
  for (const [name, answer] of Object.entries(answersWith(agentInstall))) {
    ipcMain.handle(channelOf(name), (event, input) => {
      const window = ProjectWindow.of(BrowserWindow.fromWebContents(event.sender));
      const own = window?.window.webContents === event.sender && event.senderFrame !== null && isAppPage(event.senderFrame.url);
      if (!own) throw new Error(`${name} is only for the app's own page`);
      return answer(window, input as never);
    });
  }
}
