import { authFetch } from '@ember-joinery/auth/auth-fetch';
import { cookieAdapter } from '@ember-joinery/auth/cookie';
import type { AuthAdapter, AuthUser } from '@ember-joinery/auth/adapter';
import { client } from './generated/client.gen';
import { getBrowserSession } from './generated/sdk.gen';

const SIGN_IN = '/sign-in';
const SESSION_PATH = '/api/auth/session';
const MAX_TIMEOUT = 2 ** 31 - 1;
const RECHECK_DELAY = 1000;
const RETRY_DELAY = 5000;
const USER_ID_HEADER = 'X-Briquettes-User-ID';
const SESSION_CHANGED_HEADER = 'X-Briquettes-Session-Changed';

let identity: { id?: string; login?: string; expires: number } = { expires: 0 };

/** Pin the shell identity before Ember issues the first request. */
export function pinSession(document: Document) {
  const metadata = (name: string) =>
    document.head.querySelector<HTMLMetaElement>(`meta[name="${name}"]`)?.content;
  const expires = Number(metadata('briquettes-session-expiry'));
  identity = {
    id: metadata('briquettes-user-id'),
    login: metadata('briquettes-user-login'),
    expires: Number.isFinite(expires) ? expires : 0,
  };
}

export function userID() {
  return identity.id;
}

export function userLogin() {
  return identity.login;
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
  if (id) {
    headers.set(USER_ID_HEADER, id);
  }
  const response = await globalThis.fetch(input, { ...init, headers });
  if (response.headers.get(SESSION_CHANGED_HEADER) === 'true') {
    location.reload();
  }
  return response;
};

export const browserAdapter = cookieAdapter({
  me: SESSION_PATH,
  signIn: SIGN_IN,
  signOut: SESSION_PATH,
  fetch: briquettesFetch,
});

function renderedUser(): AuthUser | undefined {
  const id = userID();
  if (!id || identity.expires <= Date.now()) {
    return undefined;
  }
  return { id, name: userLogin() ?? id };
}

/** Use the session already verified for this document on the first check. */
export function workspaceAdapter(hasPageState: boolean): AuthAdapter {
  let initialUser = hasPageState ? renderedUser() : undefined;
  if (!initialUser) {
    return browserAdapter;
  }
  return {
    ...browserAdapter,
    async state() {
      if (!initialUser) {
        return browserAdapter.state();
      }
      const user = initialUser;
      initialUser = undefined;
      return { status: 'signed-in', user };
    },
  };
}

export async function resumeSignIn(): Promise<void> {
  const location = globalThis.location;
  if (!location || location.pathname === SIGN_IN || !userID()) {
    return;
  }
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
export function watchSessionExpiry(hasPageState = false): () => void {
  const expires = identity.expires;
  if (expires <= 0) {
    return () => {};
  }
  let timer: ReturnType<typeof setTimeout>;
  let checking = false;
  let disposed = false;
  const schedule = (remaining: number) => {
    clearTimeout(timer);
    if (!disposed) {
      timer = setTimeout(revalidate, Math.min(Math.max(remaining, RECHECK_DELAY), MAX_TIMEOUT));
    }
  };
  const revalidate = async () => {
    if (checking || disposed) {
      return;
    }
    checking = true;
    clearTimeout(timer);
    try {
      const { data, response } = await getBrowserSession();
      if (disposed) {
        return;
      }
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
    if (document.visibilityState === 'visible') {
      void revalidate();
    }
  };
  const revalidateRestoredPage = (event: PageTransitionEvent) => {
    if (event.persisted || !hasPageState) {
      revalidateVisible();
    }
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
