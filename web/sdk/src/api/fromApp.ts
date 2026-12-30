/**
 * The one way a call for a Data App reaches the core API. It says which Data App the call is from
 * (`call_origin.data_app`, or `parent_call_origin.data_app` for a plugin's exploratory query), and takes only the ops that can be told, since the server holds a call to
 * its Data App by that alone: one that leaves it out is held to nothing.
 */
import { connectionFailed } from '../common/errors';
import type { CoreClient } from './client';
import { toSdkError, type ApiErrorBody } from './errors';
import type { components, paths } from './schema';

type JsonOf<T> = T extends { content: { 'application/json': infer B } } ? B : never;
type BodyOf<P extends keyof paths> = paths[P] extends { post: { requestBody?: infer R } } ? JsonOf<NonNullable<R>> : never;
type AnswerOf<P extends keyof paths> = paths[P] extends { post: { responses: { 200: infer R } } } ? JsonOf<R> : never;

/** Whether `B` names a `call_origin`: no body, or one of any keys, doesn't. */
type TakesOrigin<B> = [B] extends [never] ? false : string extends keyof B ? false : 'call_origin' extends keyof B ? true : false;

/** The ops whose input has a `call_origin`. */
type FromAppPath = { [P in keyof paths]: TakesOrigin<BodyOf<P>> extends true ? P : never }[keyof paths];

/** What in its Data App a call is for: an app, and its query or filter control. None for the page's own. */
export type OriginPart = Omit<components['schemas']['DataAppCall'], 'id'>;

/** The Data App whose page a call is for, by its id; `null` for a call from none. */
export type FromDataApp = { id: string } | null;

function isAbort (err: unknown): boolean {
  return err instanceof Error && err.name === 'AbortError';
}

/** Calls an op, and answers its answer, or throws the SDK error its failure is. */
export type PostFromApp = <P extends FromAppPath, T = AnswerOf<P>>(
  path: P, body: Omit<BodyOf<P>, 'call_origin' | 'parent_call_origin'>, signal: AbortSignal | undefined, part?: OriginPart,
  init?: { parseAs?: 'stream', headers?: Record<string, string>, exploratory?: boolean },
) => Promise<T>;

export function postFromApp (client: CoreClient, dataApp: FromDataApp): PostFromApp {
  return async <T>(path: FromAppPath, body: object, signal: AbortSignal | undefined, part: OriginPart = {}, { exploratory, ...init }: { exploratory?: boolean } = {}): Promise<T> => {
    // The id goes last: the rest is the frame's word.
    const origin = dataApp ? { [exploratory ? 'parent_call_origin' : 'call_origin']: { data_app: { ...part, id: dataApp.id } } } : {};
    let result;
    try {
      result = await client.POST(path, { body: { ...body, ...origin }, signal, ...init } as never) as { data?: T, error?: unknown, response: Response };
    } catch (err) {
      if (isAbort(err)) throw err;
      throw connectionFailed(`The server could not be reached: ${(err as Error).message}`);
    }
    const { data, error, response } = result;
    if (!data) throw toSdkError(response.status, (error as { error?: ApiErrorBody } | undefined)?.error);
    return data;
  };
}
