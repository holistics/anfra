// The project's files that the agent's messages link to.
import type { InjectionKey } from 'vue';

/** The folder of the project the window shows. */
export const PROJECT_DIR: InjectionKey<string> = Symbol('project dir');

/**
 * The file in the project at `dir` that a link names, by its path there, without the line it may point at.
 * Undefined when the link leads outside the project.
 */
export function projectFile (href: string, dir: string): string | undefined {
  let file = href.replace(/#.*$/, '').replace(/(:\d+){1,2}$/, '');
  if (/^[a-z][a-z\d+.-]*:/i.test(file) && !/^file:\/\/\//i.test(file)) return undefined;
  file = file.replace(/^file:\/\//i, '');
  try { file = decodeURI(file); } catch { /* it has a bare % in it */ }
  if (file.startsWith(`${dir}/`)) file = file.slice(dir.length + 1);
  const outside = !file || file.startsWith('/') || file.split('/').includes('..');
  return outside ? undefined : file.replace(/^\.\//, '');
}
