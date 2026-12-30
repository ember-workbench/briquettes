import { mkdir, writeFile } from 'node:fs/promises';
import { installFixture } from './workspace-fixture.mjs';

const { chromium } = await import(process.env.PLAYWRIGHT_MODULE || 'playwright');
const launch = process.env.CHROMIUM_MODULE
  ? await import(process.env.CHROMIUM_MODULE).then(async ({ default: Chromium }) => ({
      executablePath: await Chromium.executablePath(),
      args: Chromium.args,
    }))
  : {};
const browser = await chromium.launch(launch);
const base = process.env.PARITY_ORIGIN || 'http://127.0.0.1:4173';
const label = process.env.PARITY_LABEL || 'before-react';
const output = new URL('../test-results/parity/' + label + '/', import.meta.url);
await mkdir(output, { recursive: true });
const evidence = [];
try {
  for (const width of [1440, 390, 1050, 1049, 760, 759]) {
    const height = width === 390 ? 844 : 1000;
    for (const [screen, path, heading] of [
      ['conversation', '/conversations/owner-1', 'Worker recovery'],
      ['work-list', '/work-items', 'Work in motion.'],
      ['work-detail', '/work-items/work-1', 'Fix worker recovery'],
    ]) {
      const page = await browser.newPage({
        viewport: { width, height },
        locale: 'en-US',
        timezoneId: 'UTC',
      });
      await installFixture(page);
      await page.goto(base + path);
      await page.getByRole('heading', { name: heading, exact: true, level: 1 }).waitFor();
      await page.evaluate(() => document.fonts.ready);
      const capture = async (name) => {
        const file = name + '-' + width + 'x' + height + '.png';
        await page.screenshot({
          path: new URL(file, output).pathname,
          fullPage: true,
          animations: 'disabled',
        });
        evidence.push({ file, screen: name, width, height, path });
      };
      await capture(screen);
      if (width === 1440 || width === 390) {
        if (screen === 'conversation' && width === 390) {
          await page
            .getByRole('button', { name: /^Show (?:connected )?team$/ })
            .click({ force: width === 1440 });
          await page.getByRole('dialog').waitFor();
          await capture('connected-team');
          await page.keyboard.press('Escape');
          if (width === 390) {
            await page.getByRole('button', { name: 'Open navigation' }).click();
            await page.getByRole('dialog').waitFor();
            await capture('navigation-drawer');
          }
        }
        if (screen === 'work-detail') {
          await page.getByRole('button', { name: 'Work item status: Open' }).click();
          await page.getByRole('button', { name: 'Canceled', exact: true }).click();
          await page.getByRole('dialog').waitFor();
          await capture('cancel-confirmation');
        }
      }
      await page.close();
    }
  }
  for (const state of ['loading', 'empty', 'error']) {
    for (const width of [1440, 390]) {
      const height = width === 390 ? 844 : 1000;
      const page = await browser.newPage({ viewport: { width, height } });
      await installFixture(page, { state });
      await page.goto(base + '/work-items');
      if (state === 'empty') {
        await page.getByText('A clear factory floor').waitFor();
      }
      if (state === 'error') {
        await page.getByRole('alert').waitFor();
      }
      if (state === 'loading') {
        await page.getByText('Loading work items…').waitFor();
      }
      await page.evaluate(() => document.fonts.ready);
      const file = state + '-' + width + 'x' + height + '.png';
      await page.screenshot({
        path: new URL(file, output).pathname,
        fullPage: true,
        animations: 'disabled',
      });
      evidence.push({ file, screen: state, width, height, path: '/work-items' });
      await page.close();
    }
  }
  await writeFile(
    new URL('manifest.json', output),
    JSON.stringify({ label, browser: browser.version(), evidence }, null, 2) + '\n',
  );
  console.log(label + ': captured ' + evidence.length + ' rendered states');
} finally {
  await browser.close();
}
