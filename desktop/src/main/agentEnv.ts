// The environment an agent runs in: the user's login shell's, as in a terminal. An app opened from the
// macOS Dock has a bare one, without the user's PATH and API keys.
import { spawn } from 'node:child_process';
import { userInfo } from 'node:os';
import path from 'node:path';

const MARK = '__anfra_env__';

/** The login shell's environment, or the app's own if the shell doesn't give one in time. */
export async function loginShellEnv (
  shell = userInfo().shell || process.env.SHELL || '/bin/sh',
  timeoutMs = 10_000,
): Promise<NodeJS.ProcessEnv> {
  // This program prints it, run as Node: `env` can't separate values with line breaks on every system.
  const print = `'${process.execPath}' -p '"${MARK}" + JSON.stringify(process.env) + "${MARK}"'`;
  try {
    const output = await shellOutput(shell, ['-ilc', print], timeoutMs);
    // The user's shell setup may print too.
    const env = JSON.parse(output.split(MARK)[1]) as NodeJS.ProcessEnv;
    delete env.ELECTRON_RUN_AS_NODE;
    return env;
  } catch (err) {
    console.warn(`Couldn't read the environment of ${shell}, so agents get the app's own: ${(err as Error).message}`);
    return process.env;
  }
}

function shellOutput (shell: string, args: string[], timeoutMs: number): Promise<string> {
  return new Promise((resolve, reject) => {
    // Detached: an interactive shell takes over its terminal, which would suspend an app started from one.
    const child = spawn(shell, args, {
      detached: true, stdio: ['ignore', 'pipe', 'ignore'], env: { ...process.env, ELECTRON_RUN_AS_NODE: '1' }, timeout: timeoutMs, killSignal: 'SIGKILL',
    });
    let output = '';
    child.stdout.on('data', (chunk: Buffer) => { output += chunk.toString(); });
    child.once('error', reject);
    child.once('exit', (code, signal) => { if (code !== 0) reject(new Error(signal ? 'it took too long' : `it exited with code ${code}`)); });
    child.once('close', () => resolve(output));
  });
}

/** `env` with the app's anfra as the last place to look for one: a user who only has the app has no other. */
export function withAnfra (env: NodeJS.ProcessEnv, anfraBinary: string): NodeJS.ProcessEnv {
  if (!path.isAbsolute(anfraBinary)) return env; // found on PATH
  return { ...env, PATH: [env.PATH, path.dirname(anfraBinary)].filter(Boolean).join(path.delimiter) };
}
