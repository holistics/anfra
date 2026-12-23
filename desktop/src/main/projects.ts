// The projects the app knows: those opened before, and those the user trusts. Kept in projects.json in
// the app's data folder.
import {
  mkdirSync, readFileSync, realpathSync, renameSync, statSync, writeFileSync,
} from 'node:fs';
import { homedir } from 'node:os';
import path from 'node:path';
import type { Project } from '../bridge';

const RECENT_LIMIT = 8;

interface Kept { recent: string[], trusted: string[] }

export class Projects {
  private readonly file: string;
  private kept: Kept;

  constructor (dataDir: string) {
    this.file = path.join(dataDir, 'projects.json');
    this.kept = readKept(this.file);
  }

  /** The projects opened before, the last one first. Those no longer there are left out. */
  recent (): Project[] {
    return this.kept.recent.filter(isProject).map(projectIn);
  }

  isTrusted (project: Project): boolean {
    return this.kept.trusted.includes(project.dir);
  }

  trust (project: Project): void {
    if (this.isTrusted(project)) return;
    this.keep({ ...this.kept, trusted: [...this.kept.trusted, project.dir] });
  }

  opened (project: Project): void {
    const others = this.kept.recent.filter((dir) => dir !== project.dir);
    this.keep({ ...this.kept, recent: [project.dir, ...others].slice(0, RECENT_LIMIT) });
  }

  // Written whole, then renamed, so a crash never leaves half a file.
  private keep (kept: Kept): void {
    this.kept = kept;
    mkdirSync(path.dirname(this.file), { recursive: true });
    writeFileSync(`${this.file}.tmp`, `${JSON.stringify(kept, null, 2)}\n`, { mode: 0o600 });
    renameSync(`${this.file}.tmp`, this.file);
  }
}

function readKept (file: string): Kept {
  try {
    const kept = JSON.parse(readFileSync(file, 'utf8')) as Partial<Kept>;
    return { recent: paths(kept.recent), trusted: paths(kept.trusted) };
  } catch {
    return { recent: [], trusted: [] }; // none yet, or unreadable: ask about trust again
  }
}

const paths = (value: unknown): string[] => (Array.isArray(value) ? value.filter((item) => typeof item === 'string') : []);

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
  if (!isProject(real)) throw new Error(`${path.basename(real)} isn't an anfra project, because it has no .anfra folder. Choose the project's top folder.`);
  return projectIn(real);
}

const projectIn = (dir: string): Project => ({ name: path.basename(dir), dir });

// The .anfra in the home folder is anfra's own state, not a project's settings.
function isProject (dir: string): boolean {
  return dir !== homedir() && (statSync(path.join(dir, '.anfra'), { throwIfNoEntry: false })?.isDirectory() ?? false);
}
