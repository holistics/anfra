import {
  mkdirSync, mkdtempSync, realpathSync, rmSync, symlinkSync, writeFileSync,
} from 'node:fs';
import { homedir, tmpdir } from 'node:os';
import path from 'node:path';
import { beforeEach, describe, expect, it } from 'vitest';
import { findProject, Projects } from './projects';

let root: string;
beforeEach(() => { root = realpathSync(mkdtempSync(path.join(tmpdir(), 'anfra-desktop-'))); });

function projectFolder (name: string): string {
  const dir = path.join(root, name);
  mkdirSync(path.join(dir, '.anfra'), { recursive: true });
  return dir;
}

describe('findProject', () => {
  it('takes a folder with an .anfra folder, by its real path', () => {
    const dir = projectFolder('sales');
    symlinkSync(dir, path.join(root, 'link'));
    expect(findProject(path.join(root, 'link'))).toEqual({ name: 'sales', dir });
  });

  it('refuses any other folder, and the home folder, whose .anfra is anfra\'s own', () => {
    expect(() => findProject(root)).toThrow("isn't an anfra project");
    expect(() => findProject(homedir())).toThrow("isn't an anfra project");
    expect(() => findProject(path.join(root, 'missing'))).toThrow('There is no folder at');
  });
});

describe('Projects', () => {
  it('keeps the trusted and the recent projects, the last opened first', () => {
    const [sales, marketing] = [findProject(projectFolder('sales')), findProject(projectFolder('marketing'))];
    const projects = new Projects(root);
    expect(projects.isTrusted(sales)).toBe(false);
    projects.trust(sales);
    for (const project of [sales, marketing, sales]) projects.opened(project);

    const reread = new Projects(root);
    expect(reread.isTrusted(sales)).toBe(true);
    expect(reread.isTrusted(marketing)).toBe(false);
    expect(reread.recent()).toMatchObject([sales, marketing]);
    rmSync(sales.dir, { recursive: true });
    expect(reread.recent()).toMatchObject([marketing]);
  });

  it('says when each recent project was last opened, but not of one an older version kept', () => {
    const [sales, marketing] = [findProject(projectFolder('sales')), findProject(projectFolder('marketing'))];
    writeFileSync(path.join(root, 'projects.json'), JSON.stringify({ recent: [sales.dir, marketing.dir] }));
    new Projects(root).opened(marketing, new Date(5000));
    expect(new Projects(root).recent()).toEqual([{ ...marketing, openedAt: 5000 }, sales]);
  });

  it('trusts nothing when its file is damaged', () => {
    writeFileSync(path.join(root, 'projects.json'), '{"trusted": "/"');
    const projects = new Projects(root);
    expect(projects.recent()).toEqual([]);
    expect(projects.isTrusted({ name: '', dir: '/' })).toBe(false);
  });
});
