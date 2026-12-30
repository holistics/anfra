// Answers the page's requests (src/bridge.ts).
import {
  app, dialog, ipcMain, nativeTheme, type WebContents,
} from 'electron';
import { channelOf, type RequestName, type Requests } from '../bridge';
import type { AgentInstall } from './agentInstall';
import type { Anfra } from './anfra';
import { isAppPage } from './appPage';
import {
  ensureDataSourcesFile, readDataSources, saveDataSource, testDataSource,
} from './dataSources';
import { ProjectWindow } from './projectWindow';
import type { StartWindow } from './startWindow';
import type { Windows } from './windows';

type Answers<Window, Name extends RequestName> = {
  [Each in Name]: (window: Window, input: Requests[Each]['input']) => Requests[Each]['answer'] | Promise<Requests[Each]['answer']>;
};

/** The requests that the start window's page may make too. */
type SharedName = 'window.state' | 'project.new' | 'project.choose' | 'project.open' | 'theme.set';

const sharedAnswers = (windows: Windows): Answers<StartWindow | ProjectWindow, SharedName> => ({
  'window.state': (window) => window.state,
  'project.new': ({ window }, kind) => windows.newProject(kind, window),
  'project.choose': ({ window }) => windows.chooseProject(window),
  'project.open': (_window, { dir }) => windows.openProject(dir),
  // Every page of the app that follows the device then follows this.
  'theme.set': (_window, { choice }) => { nativeTheme.themeSource = choice; },
});

const projectAnswers = (windows: Windows, anfra: Anfra, agentInstall: AgentInstall): Answers<ProjectWindow, Exclude<RequestName, SharedName>> => ({
  'project.others': (window) => window.otherProjects(),
  'project.retry': (window) => window.retry(),
  'project.close': (window) => windows.closeProject(window),
  'dataApp.open': (window, input) => window.openDataApp(input.path),
  'file.show': (window, input) => window.showFile(input.path),
  'dataApp.commands': (window) => window.dataAppCommands(),
  'dataApp.run': (window, { command }) => window.runDataAppCommand(command),
  'sidebar.toggle': (window) => window.toggleSidebar(),
  'palette.close': (window) => window.closePalette(),
  'dataApp.place': (window, { area }) => window.placeDataApp(area),
  'dataApp.new': (window) => window.newDataApp(),
  'app.versions': async () => ({ desktop: app.getVersion(), anfra: await anfra.version(), claudeCode: agentInstall.version }),
  'agent.state': () => agentInstall.state,
  'agent.install': () => { void agentInstall.install(); },
  'dataSource.list': (window) => readDataSources(window.projectDir),
  'dataSource.save': async (window, change) => {
    const { projectDir } = window;
    await ensureDataSourcesFile(anfra, projectDir);
    saveDataSource(projectDir, change);
  },
  'dataSource.test': (window, { name }) => testDataSource(anfra, window.projectDir, name),
  'dataSource.delete': (window, { name }) => window.deleteDataSource(name),
  'dataSource.chooseFile': async ({ window }) => {
    const { canceled, filePaths } = await dialog.showOpenDialog(window, {
      title: 'Choose a DuckDB file', message: 'Choose a DuckDB file', properties: ['openFile'],
      filters: [{ name: 'DuckDB', extensions: ['duckdb', 'db', 'ddb'] }, { name: 'All files', extensions: ['*'] }],
    });
    return canceled ? undefined : filePaths[0];
  },
  'repoSetting.list': (window) => anfra.settings(window.projectDir),
  'repoSetting.change': async (window, { key, value }) => {
    const { needsRestart } = await anfra.changeSetting(window.projectDir, key, value);
    return { serverIsStale: needsRestart && !await window.restartServer() };
  },
  'cloud.orgs': (window) => anfra.orgs(window.projectDir),
  'cloud.signIn': async (window, { address }) => ({ url: await window.signIn(address) }),
  'cloud.cancelSignIn': (window) => window.cancelSignIn(),
  'cloud.signOut': (window, { url }) => window.signOut(url),
  'chat.list': (window) => window.listChats(),
  'chat.open': (window, { chat }) => window.showChat(chat),
  'chat.new': (window) => window.startAfresh(),
  'chat.events': (window, { chat }) => window.chatEvents(chat),
  'chat.send': (window, { chat, text }) => window.sendMessage(chat, text),
  'chat.stop': (window, { chat }) => window.stopTurn(chat),
  'chat.answerPermission': (window, { chat, id, optionId }) => window.answerPermission(chat, id, optionId),
  'chat.answerQuestions': (window, { chat, id, answers }) => window.answerQuestions(chat, id, answers),
});

/** Answers every request. Only a window's own page and its command palette are answered: any other frame is refused. */
export function answerRequests (windows: Windows, anfra: Anfra, agentInstall: AgentInstall): void {
  const answerIn = <Window extends StartWindow | ProjectWindow>(
    answers: Record<string, (window: Window, input: never) => unknown>,
    windowWith: (page: WebContents) => Window | undefined,
  ) => {
    for (const [name, answer] of Object.entries(answers)) {
      ipcMain.handle(channelOf(name), (event, input) => {
        const window = windowWith(event.sender);
        if (!window || !event.senderFrame || !isAppPage(event.senderFrame.url)) throw new Error(`${name} isn't a request this page may make`);
        return answer(window, input as never);
      });
    }
  };
  answerIn(sharedAnswers(windows), (page) => windows.withPage(page));
  answerIn(projectAnswers(windows, anfra, agentInstall), (page) => ProjectWindow.withPage(page));
}
