import { afterEach, expect, it, vi } from 'vitest';
import { client } from './generated/client.gen';
import { pinSession, authenticatedFetch, watchSessionExpiry, workspaceAdapter } from './session';

const origin = 'https://briquettes.example';

function browser(initialExpiry = Date.now() + 1000) {
  const assign = vi.fn();
  const reload = vi.fn();
  const location = {
    href: origin + '/work-items',
    origin,
    pathname: '/work-items',
    search: '',
    assign,
    reload,
  };
  vi.stubGlobal('location', location);
  vi.stubGlobal(
    'document',
    Object.assign(new EventTarget(), {
      visibilityState: 'visible',
      head: {
        querySelector: (selector: string) => ({
          content: selector.includes('briquettes-session-expiry') ? String(initialExpiry) : '42',
        }),
      },
    }),
  );
  vi.stubGlobal('window', Object.assign(new EventTarget(), { location }));
  pinSession(document);
  client.setConfig({ baseUrl: origin });
  return { assign, reload };
}

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

it('checks the current deadline before signing out at an outdated shell expiry', async () => {
  vi.useFakeTimers();
  const now = new Date('2026-12-18T12:00:00Z');
  vi.setSystemTime(now);
  const initialExpiry = now.getTime() + 1000;
  const renewedExpiry = initialExpiry + 30 * 60 * 1000;
  const { assign } = browser(initialExpiry);
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(
      new Response(
        JSON.stringify({
          id: '42',
          name: 'user',
          expires_at: new Date(renewedExpiry).toISOString(),
        }),
        {
          headers: { 'Content-Type': 'application/json' },
        },
      ),
    )
    .mockResolvedValueOnce(
      new Response(JSON.stringify({ code: 'unauthorized', message: 'Sign in' }), {
        status: 401,
        headers: { 'Content-Type': 'application/json' },
      }),
    );
  vi.stubGlobal('fetch', fetch);
  const stop = watchSessionExpiry();
  try {
    await vi.advanceTimersByTimeAsync(1000);
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(assign).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(30 * 60 * 1000);
    expect(fetch).toHaveBeenCalledTimes(2);
    expect(assign).toHaveBeenCalledWith('/sign-in?returnTo=%2Fwork-items');
  } finally {
    stop();
  }
});

it('uses the rendered session once and checks the server again on refresh', async () => {
  browser();
  const fetch = vi.fn().mockResolvedValue(new Response(null, { status: 401 }));
  vi.stubGlobal('fetch', fetch);
  const adapter = workspaceAdapter(true);
  expect(await adapter.state()).toEqual({ status: 'signed-in', user: { id: '42', name: '42' } });
  expect(fetch).not.toHaveBeenCalled();
  expect(await adapter.state()).toEqual({ status: 'signed-out' });
  expect(fetch).toHaveBeenCalledTimes(1);
});

it.each([
  { hasPageState: false, remaining: 60_000 },
  { hasPageState: true, remaining: 0 },
])(
  'checks the server without fresh page credentials ($hasPageState, $remaining)',
  async ({ hasPageState, remaining }) => {
    browser(Date.now() + remaining);
    const fetch = vi.fn().mockResolvedValue(new Response(null, { status: 401 }));
    vi.stubGlobal('fetch', fetch);
    expect(await workspaceAdapter(hasPageState).state()).toEqual({ status: 'signed-out' });
    expect(fetch).toHaveBeenCalledTimes(1);
  },
);

it('checks the rendered session when a page is restored and stops after cleanup', async () => {
  browser();
  const fetch = vi.fn().mockResolvedValue(new Response(null, { status: 401 }));
  vi.stubGlobal('fetch', fetch);
  const restore = () =>
    window.dispatchEvent(Object.assign(new Event('pageshow'), { persisted: true }));
  const stop = watchSessionExpiry(true);
  try {
    window.dispatchEvent(new Event('pageshow'));
    expect(fetch).not.toHaveBeenCalled();
    restore();
    await vi.waitFor(() => expect(fetch).toHaveBeenCalledTimes(1));
  } finally {
    stop();
  }
  restore();
  expect(fetch).toHaveBeenCalledTimes(1);
});

it('binds requests to the rendered user and redirects on 401 without replaying a command', async () => {
  const { assign } = browser();
  const fetch = vi.fn().mockResolvedValue(new Response(null, { status: 401 }));
  vi.stubGlobal('fetch', fetch);
  await authenticatedFetch('/api/a2a', { method: 'POST', body: '{}' });
  expect(fetch).toHaveBeenCalledTimes(1);
  const headers = new Headers(fetch.mock.calls[0][1].headers);
  expect(headers.get('X-Briquettes-User-ID')).toBe('42');
  expect(headers.get('X-Requested-With')).toBe('joinery-auth');
  expect(assign).toHaveBeenCalledWith('/sign-in?returnTo=%2Fwork-items');
});

it('reloads a stale account tab without replacing its pinned user', async () => {
  const { reload, assign } = browser();
  const lookup = vi.spyOn(document.head, 'querySelector');
  const fetch = vi.fn().mockResolvedValue(
    new Response(null, {
      status: 409,
      headers: { 'X-Briquettes-Session-Changed': 'true' },
    }),
  );
  vi.stubGlobal('fetch', fetch);
  await authenticatedFetch('/api/work-items');
  expect(lookup).not.toHaveBeenCalled();
  expect(reload).toHaveBeenCalledTimes(1);
  expect(assign).not.toHaveBeenCalled();
  expect(new Headers(fetch.mock.calls[0][1].headers).get('X-Briquettes-User-ID')).toBe('42');
});
