// The projects the app knows: those opened before, and those the user trusts. Kept in projects.json in
// the app's data folder.
import {
  readdirSync, readFileSync, realpathSync, statSync,
} from 'node:fs';
import { homedir } from 'node:os';
import path from 'node:path';
import type { Project, RecentProject } from '../bridge';
import { writeJson } from './jsonFile';

const RECENT_LIMIT = 8;

interface Kept { recent: { dir: string, openedAt?: number }[], trusted: string[] }

export class Projects {
  private readonly file: string;
  private kept: Kept;

  constructor (dataDir: string) {
    this.file = path.join(dataDir, 'projects.json');
    this.kept = readKept(this.file);
  }

  /** The projects opened before, the last one first. Those no longer there are left out. */
  recent (): RecentProject[] {
    return this.kept.recent.filter(({ dir }) => isProject(dir)).map((opened) => ({ ...projectIn(opened.dir), ...opened }));
  }

  isTrusted (project: Project): boolean {
    return this.kept.trusted.includes(project.dir);
  }

  trust (project: Project): void {
    if (this.isTrusted(project)) return;
    this.keep({ ...this.kept, trusted: [...this.kept.trusted, project.dir] });
  }

  opened ({ dir }: Project, at = new Date()): void {
    const others = this.kept.recent.filter((project) => project.dir !== dir);
    this.keep({ ...this.kept, recent: [{ dir, openedAt: at.getTime() }, ...others].slice(0, RECENT_LIMIT) });
  }

  private keep (kept: Kept): void {
    this.kept = kept;
    writeJson(this.file, kept);
  }
}

function readKept (file: string): Kept {
  try {
    const kept = JSON.parse(readFileSync(file, 'utf8')) as Partial<Kept>;
    return { recent: recentIn(kept.recent), trusted: paths(kept.trusted) };
  } catch {
    return { recent: [], trusted: [] }; // none yet, or unreadable: ask about trust again
  }
}

const list = (value: unknown): unknown[] => (Array.isArray(value) ? value : []);
const paths = (value: unknown): string[] => list(value).filter((item) => typeof item === 'string');

// Older versions kept only the paths.
const recentIn = (value: unknown): Kept['recent'] => list(value)
  .map((item) => (typeof item === 'string' ? { dir: item } : item as Kept['recent'][number]))
  .filter((item) => typeof item?.dir === 'string');

/**
 * The project in `dir`, by its real path, so that a link to a trusted folder isn't trusted once it
 * points elsewhere. Throws, saying why, if there is none.
 */
export function findProject (dir: string): Project {
  let real: string;
  try {
    real = realpathSync(dir);
  } catch {
    throw new Error(`There is no folder at ${dir}`);
  }
  if (!isProject(real)) throw new Error(`${path.basename(real)} isn't an anfra project, because it has no .anfra folder. Choose the project's top folder, or make a project with New project.`);
  return projectIn(real);
}

const projectIn = (dir: string): Project => ({ name: path.basename(dir), dir });

export const isHomeFolder = (dir: string): boolean => dir === homedir();

export const isEmptyFolder = (dir: string): boolean => readdirSync(dir).length === 0;

// The .anfra in the home folder is anfra's own state, not a project's settings.
export function isProject (dir: string): boolean {
  return !isHomeFolder(dir) && (statSync(path.join(dir, '.anfra'), { throwIfNoEntry: false })?.isDirectory() ?? false);
}
