import { readFile } from 'node:fs/promises';

export const sessionUser = { id: '42', name: 'dev-user' };

export async function installSessionFixture(page, origin, entryPaths) {
  const shell = await readFile(new URL('../dist/index.html', import.meta.url), 'utf8');
  const signedInShell = shell.replace(
    '</head>',
    `<meta name="briquettes-user-id" content="${sessionUser.id}">` +
      `<meta name="briquettes-user-login" content="${sessionUser.name}"></head>`,
  );
  const serveShell = (route) => route.fulfill({ contentType: 'text/html', body: signedInShell });
  for (const path of entryPaths) {
    await page.route(origin + path, serveShell);
  }
  await page.route('**/api/auth/session', (route) => {
    if (route.request().method() !== 'GET') {
      return route.fallback();
    }
    return route.fulfill({
      json: {
        ...sessionUser,
        expires_at: new Date(Date.now() + 30 * 60 * 1000).toISOString(),
      },
    });
  });
}
