import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { existsSync, readdirSync } from 'node:fs';
import {
  mkdir, mkdtemp, readFile, writeFile,
} from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { beforeEach, describe, expect, it } from 'vitest';
import type { AgentInstallState } from '../bridge';
import { AgentInstall, type AgentRelease, type Fetch } from './agentInstall';

let agents: string;
let archive: Buffer;
let release: AgentRelease;
let states: AgentInstallState[];
beforeEach(async () => {
  const dir = await mkdtemp(path.join(tmpdir(), 'anfra-desktop-'));
  agents = path.join(dir, 'agents');
  await mkdir(path.join(dir, 'release'));
  await writeFile(path.join(dir, 'release/agent'), 'the agent', { mode: 0o755 });
  execFileSync('tar', ['-czf', path.join(dir, 'agent.tar.gz'), '-C', path.join(dir, 'release'), '.']);
  archive = await readFile(path.join(dir, 'agent.tar.gz'));
  release = {
    name: 'fake', version: '1.2.3', program: 'agent', url: 'https://example.com/agent.tar.gz', bytes: archive.length, sha256: createHash('sha256').update(archive).digest('hex'),
  };
  states = [];
});

const answering = (body: BodyInit, status = 200): Fetch => async () => new Response(body, { status });
const agentFrom = (fetch: Fetch) => new AgentInstall(release, agents, fetch, (state) => states.push(state));
const left = () => readdirSync(path.join(agents, 'fake'));

describe('AgentInstall', () => {
  it('downloads, checks and unpacks the agent, and finds it the next time', async () => {
    const agent = agentFrom(answering(new Uint8Array(archive)));
    expect(agent.state).toEqual({ state: 'missing', bytes: archive.length });
    await agent.install();
    expect(states.at(0)).toEqual({ state: 'downloading', received: 0, bytes: archive.length });
    expect(states).toContainEqual({ state: 'downloading', received: archive.length, bytes: archive.length });
    expect(states.at(-1)).toEqual({ state: 'installed' });
    expect(await readFile(agent.program, 'utf8')).toBe('the agent');
    expect(left()).toEqual(['1.2.3']);
    expect(agentFrom(answering('')).state).toEqual({ state: 'installed' });
  });

  it('refuses a file with another checksum, and leaves nothing of it', async () => {
    const agent = agentFrom(answering('something else'));
    await agent.install();
    expect(agent.state).toMatchObject({ state: 'failed', problem: expect.stringContaining("isn't the one this app expects") });
    expect(existsSync(agent.program)).toBe(false);
    expect(left()).toEqual([]);
  });

  it('can be tried again after a download that broke off', async () => {
    const broken = () => new ReadableStream({
      start (controller) { controller.enqueue(new Uint8Array(archive.subarray(0, 20))); },
      pull (controller) { controller.error(new Error('connection reset')); },
    });
    const answers = [broken(), new Uint8Array(archive)];
    const agent = agentFrom(async () => new Response(answers.shift()));
    await agent.install();
    expect(agent.state).toMatchObject({ state: 'failed', problem: expect.stringContaining('connection reset') });
    await agent.install();
    expect(agent.state).toEqual({ state: 'installed' });
  });

  it('says what the server answered when it has no file', async () => {
    const agent = agentFrom(answering('', 404));
    await agent.install();
    expect(agent.state).toMatchObject({ problem: expect.stringContaining('the server answered 404') });
  });
});
