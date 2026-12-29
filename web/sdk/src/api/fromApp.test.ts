import { describe, expect, it } from 'vitest';
import { coreClient } from './client';
import { postFromApp } from './fromApp';

/** A client that records each request's body, and answers `{}`. */
function recording () {
  const bodies: unknown[] = [];
  const client = coreClient('http://host/api', (async (request: Request) => {
    bodies.push(await request.json());
    return new Response('{}', { headers: { 'Content-Type': 'application/json' } });
  }) as typeof fetch);
  return { client, bodies };
}

describe('postFromApp', () => {
  it('says which Data App a call is from, and what in it, whatever the frame says', async () => {
    const { client, bodies } = recording();
    const post = postFromApp(client, { id: 'apps/sales.html' });
    await post('/core.lineage', { targets: [] }, undefined);
    await post('/core.show', {}, undefined, { app: 'builder', query: 'trend', ...{ id: 'apps/other.html' } });
    expect(bodies).toEqual([
      { targets: [], call_origin: { data_app: { id: 'apps/sales.html' } } },
      { call_origin: { data_app: { id: 'apps/sales.html', app: 'builder', query: 'trend' } } },
    ]);
  });

  it('says nothing for a page that serves no Data App', async () => {
    const { client, bodies } = recording();
    await postFromApp(client, null)('/core.show', { fqn: 'sales' }, undefined);
    expect(bodies).toEqual([{ fqn: 'sales' }]);
  });

  it('takes only an op that can be told where the call is from', () => {
    const post = postFromApp(recording().client, { id: 'apps/sales.html' });
    // @ts-expect-error core.status has no call_origin, so a Data App's call can't use it
    void post('/core.status', {}, undefined);
  });
});
