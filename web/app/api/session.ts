import { authFetch } from '@ember-joinery/auth/auth-fetch';
import { cookieAdapter } from '@ember-joinery/auth/cookie';
import type { SessionState } from '@ember-joinery/auth/adapter';
import { client } from './generated/client.gen';
import { getBrowserSession } from './generated/sdk.gen';

const SIGN_IN = '/sign-in';
const SESSION_PATH = '/api/auth/session';
const MAX_TIMEOUT = 2 ** 31 - 1;
const RECHECK_DELAY = 1000;
const RETRY_DELAY = 5000;
const USER_ID_HEADER = 'X-Briquettes-User-ID';
const SESSION_CHANGED_HEADER = 'X-Briquettes-Session-Changed';

function metadata(name: string): string | undefined {
  return globalThis.document?.querySelector<HTMLMetaElement>(`meta[name="${name}"]`)?.content;
}

// Keep the identity of the rendered workspace pinned until the page reloads.
export function userID(): string | undefined {
  return metadata('briquettes-user-id');
}

export function userLogin(): string | undefined {
  return metadata('briquettes-user-login');
}

export function userStorageKey(key: string): string {
  const id = userID();
  return id ? `${key}:user:${id}:` : key;
}

// Joinery owns cookie authentication. Briquettes additionally binds requests to
// the user in the rendered shell and reloads stale tabs after an account switch.
const briquettesFetch: typeof fetch = async (input, init) => {
  const location = globalThis.location;
  const url = input instanceof Request ? input.url : input;
  if (!location || new URL(url, location.href).origin !== location.origin) {
    return globalThis.fetch(input, init);
  }
  const headers = new Headers(
    init?.headers ?? (input instanceof Request ? input.headers : undefined),
  );
  const id = userID();
  if (id) headers.set(USER_ID_HEADER, id);
  const response = await globalThis.fetch(input, { ...init, headers });
  if (response.headers.get(SESSION_CHANGED_HEADER) === 'true') location.reload();
  return response;
};

export const browserAdapter = cookieAdapter({
  me: SESSION_PATH,
  signIn: SIGN_IN,
  signOut: SESSION_PATH,
  fetch: briquettesFetch,
});

/** Start a rendered Workspace with the identity Go already verified for that document. */
export function workspaceAdapter() {
  const id = userID();
  const expiry = Number(metadata('briquettes-session-expiry'));
  if (!id || !Number.isFinite(expiry) || expiry <= Date.now() || !document.getElementById('veneer-state')) {
    return browserAdapter;
  }
  let initial: SessionState | undefined = { status: 'signed-in', user: { id, name: userLogin() ?? id } };
  return {
    ...browserAdapter,
    async state() {
      const state = initial;
      initial = undefined;
      return state ?? browserAdapter.state();
    },
  };
}

export async function resumeSignIn(): Promise<void> {
  const location = globalThis.location;
  if (!location || location.pathname === SIGN_IN || !userID()) return;
  await browserAdapter.signIn({ returnTo: location.pathname + location.search });
}

export function showSignIn(): void {
  globalThis.location?.replace(SIGN_IN);
}

const joineryFetch = authFetch(browserAdapter, {
  fetch: briquettesFetch,
  onUnauthorized: resumeSignIn,
});

/** Authenticated requests use Joinery's cookie transport and unauthorized handling. */
export const authenticatedFetch: typeof fetch = (input, init) =>
  globalThis.location ? joineryFetch(input, init) : globalThis.fetch(input, init);

client.setConfig({ fetch: authenticatedFetch });

/** Recheck the server's sliding deadline without extending an idle session. */
export function watchSessionExpiry(): () => void {
  const expires = Number(metadata('briquettes-session-expiry'));
  if (!Number.isFinite(expires) || expires <= 0) return () => {};
  let timer: ReturnType<typeof setTimeout>;
  let checking = false;
  let disposed = false;
  const schedule = (remaining: number) => {
    clearTimeout(timer);
    if (!disposed)
      timer = setTimeout(revalidate, Math.min(Math.max(remaining, RECHECK_DELAY), MAX_TIMEOUT));
  };
  const revalidate = async () => {
    if (checking || disposed) return;
    checking = true;
    clearTimeout(timer);
    try {
      const { data, response } = await getBrowserSession();
      if (disposed) return;
      const deadline = Date.parse(data?.expires_at ?? '');
      if (!response?.ok || !Number.isFinite(deadline)) {
        schedule(RETRY_DELAY);
        return;
      }
      // The initial shell's deadline may have moved while the tab was open.
      // Use the server's clock when available to avoid early expiry checks.
      const serverTime = Date.parse(response.headers.get('Date') ?? '');
      schedule(deadline - (Number.isFinite(serverTime) ? serverTime : Date.now()));
    } catch {
      schedule(RETRY_DELAY);
    } finally {
      checking = false;
    }
  };
  const revalidateVisible = () => {
    if (document.visibilityState === 'visible') void revalidate();
  };
  const revalidateRestoredPage = (event: PageTransitionEvent) => {
    if (event.persisted || !document.getElementById('veneer-state')) revalidateVisible();
  };
  schedule(expires - Date.now());
  document.addEventListener('visibilitychange', revalidateVisible);
  window.addEventListener('pageshow', revalidateRestoredPage);
  return () => {
    disposed = true;
    clearTimeout(timer);
    document.removeEventListener('visibilitychange', revalidateVisible);
    window.removeEventListener('pageshow', revalidateRestoredPage);
  };
}
