import { describe, expect, it } from 'vitest';
import type { CatalogEntry } from '@/lib/catalog';
import { withNewDataApp } from './linking';

const app = (path: string): CatalogEntry => ({ kind: 'app', path, label: path });

describe('withNewDataApp', () => {
  it('links a chat that has no Data App to the new one, in a folder too', () => {
    const after: CatalogEntry[] = [app('a.html'), { kind: 'folder', path: 'sales', name: 'sales', children: [app('sales/b.html')] }];
    expect(withNewDataApp({ id: '1' }, [app('a.html')], after)).toEqual({ id: '1', path: 'sales/b.html' });
    expect(withNewDataApp({ id: '1' }, [app('a.html')], [app('a.html')])).toEqual({ id: '1' });
  });

  it('leaves alone what a chat makes besides its Data App', () => {
    const chat = { id: '1', path: 'a.html' };
    expect(withNewDataApp(chat, [app('a.html')], [app('a.html'), app('b.html')])).toEqual(chat);
  });

  it('follows a Data App that its chat renames, and keeps the chat of one that is deleted', () => {
    const chat = { id: '1', path: 'a.html' };
    expect(withNewDataApp(chat, [app('a.html')], [app('b.html')])).toEqual({ id: '1', path: 'b.html' });
    expect(withNewDataApp(chat, [app('a.html')], [])).toEqual(chat);
  });
});
