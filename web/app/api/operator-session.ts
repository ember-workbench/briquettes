import { endOperatorSession, getOperatorSession } from './generated/sdk.gen';

const UNAUTHORIZED = 401;
const SIGN_IN = '/sign-in';
const MAX_TIMEOUT = 2 ** 31 - 1;
const OPERATOR_HEADER = 'X-Briquettes-Operator';
const SESSION_CHANGED_HEADER = 'X-Briquettes-Session-Changed';

function metadata(name: string): string | undefined {
  return globalThis.document?.querySelector<HTMLMetaElement>(`meta[name="${name}"]`)?.content;
}

export function operatorID(): string | undefined {
  return metadata('briquettes-operator');
}

export function operatorLogin(): string | undefined {
  return metadata('briquettes-operator-login');
}

export function operatorStorageKey(key: string): string {
  const id = operatorID();
  return id ? `${key}:operator:${id}:` : key;
}

export function operatorHeaders(): Record<string, string> {
  const id = operatorID();
  return id ? { [OPERATOR_HEADER]: id } : {};
}

function signIn(resume: boolean): void {
  const location = globalThis.window?.location;
  if (!location || location.pathname === SIGN_IN) return;
  const query = new URLSearchParams();
  if (resume) query.set('return_to', location.pathname + location.search);
  location.replace(resume ? `${SIGN_IN}?${query}` : SIGN_IN);
}

export function handleSessionResponse(response: Response): void {
  if (response.status === UNAUTHORIZED && operatorID()) signIn(true);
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
    const { response } = await getOperatorSession({ headers: operatorHeaders() });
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
  const { response } = await endOperatorSession({ headers: operatorHeaders() });
  if (response?.headers.get(SESSION_CHANGED_HEADER) === 'true') {
    handleSessionResponse(response);
    return;
  }
  if (!response?.ok && response?.status !== UNAUTHORIZED) throw new Error('Briquettes could not sign you out.');
  signIn(false);
}
