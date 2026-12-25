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
  'project.others': (window) => window.otherProjects(),
  'project.choose': (window) => window.choose(),
  'project.open': (window, { dir }) => window.openProject(dir),
  'project.trust': (window) => window.trustProject(),
  'project.retry': (window) => window.retry(),
  'project.close': (window) => window.closeProject(),
  'dataApp.open': (window, input) => window.openDataApp(input.path),
  'file.show': (window, input) => window.showFile(input.path),
  'dataApp.place': (window, { area }) => window.placeDataApp(area),
  'dataApp.new': (window) => window.newDataApp(),
  'agent.state': () => agentInstall.state,
  'agent.install': () => { void agentInstall.install(); },
  'chat.list': (window) => window.listChats(),
  'chat.open': (window, { chat }) => window.showChat(chat),
  'chat.new': (window) => window.startAfresh(),
  'chat.events': (window, { chat }) => window.chatEvents(chat),
  'chat.send': (window, { chat, text }) => window.sendMessage(chat, text),
  'chat.stop': (window, { chat }) => window.stopTurn(chat),
  'chat.answerPermission': (window, { chat, id, optionId }) => window.answerPermission(chat, id, optionId),
  'chat.answerQuestions': (window, { chat, id, answers }) => window.answerQuestions(chat, id, answers),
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
