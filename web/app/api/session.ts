import { endBrowserSession, getBrowserSession } from './generated/sdk.gen';

const UNAUTHORIZED = 401;
const SIGN_IN = '/sign-in';
const MAX_TIMEOUT = 2 ** 31 - 1;
const USER_ID_HEADER = 'X-Briquettes-User-ID';
const SESSION_CHANGED_HEADER = 'X-Briquettes-Session-Changed';

function metadata(name: string): string | undefined {
  return globalThis.document?.querySelector<HTMLMetaElement>(`meta[name="${name}"]`)?.content;
}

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

export function sessionHeaders(): Record<string, string> {
  const id = userID();
  return id ? { [USER_ID_HEADER]: id } : {};
}

function signIn(resume: boolean): void {
  const location = globalThis.window?.location;
  if (!location || location.pathname === SIGN_IN) return;
  const query = new URLSearchParams();
  if (resume) query.set('return_to', location.pathname + location.search);
  location.replace(resume ? `${SIGN_IN}?${query}` : SIGN_IN);
}

export function handleSessionResponse(response: Response): void {
  if (response.status === UNAUTHORIZED && userID()) signIn(true);
  if (response.headers.get(SESSION_CHANGED_HEADER) === 'true') globalThis.window?.location.reload();
}

export function watchSessionExpiry(): () => void {
  const expires = Number(metadata('briquettes-session-expiry'));
  if (!Number.isFinite(expires) || expires <= 0) return () => {};
  let timer: ReturnType<typeof setTimeout>;
  const check = () => {
    const remaining = expires - Date.now();
    if (remaining <= 0) signIn(true);
    else timer = setTimeout(check, Math.min(remaining, MAX_TIMEOUT));
  };
  const revalidate = async () => {
    if (document.visibilityState !== 'visible') return;
    const { response } = await getBrowserSession({ headers: sessionHeaders() });
    if (response) handleSessionResponse(response);
  };
  check();
  document.addEventListener('visibilitychange', revalidate);
  window.addEventListener('pageshow', revalidate);
  return () => {
    clearTimeout(timer);
    document.removeEventListener('visibilitychange', revalidate);
    window.removeEventListener('pageshow', revalidate);
  };
}

export async function signOut(): Promise<void> {
  const { response } = await endBrowserSession({ headers: sessionHeaders() });
  if (response?.headers.get(SESSION_CHANGED_HEADER) === 'true') {
    handleSessionResponse(response);
    return;
  }
  if (!response?.ok && response?.status !== UNAUTHORIZED) throw new Error('Briquettes could not sign you out.');
  signIn(false);
}
