import { mkdir } from 'node:fs/promises';
import { releaseHost, ROOT } from './release-host.mjs';
import { launchBrowser } from './browser-runtime.mjs';
import { detail, installFixture } from './workspace-fixture.mjs';

const label = process.argv[2];
if (!['before-reuse', 'after-reuse'].includes(label)) {
  throw new Error('Pass before-reuse or after-reuse');
}
const directory = ROOT + 'web/test-results/questions/' + label;
await mkdir(directory, { recursive: true });
const host = await releaseHost();
let browser;
try {
  browser = await launchBrowser();
  for (const viewport of [
    { width: 1440, height: 1000 },
    { width: 390, height: 844 },
  ]) {
    const page = await browser.newPage({ viewport, locale: 'en-US', timezoneId: 'UTC' });
    const conversation = detail('owner-1');
    conversation.tasks[0].status = 'input_required';
    conversation.tasks[0].question = {
      id: 'question-1',
      questions: [
        { text: 'Which path?', choices: ['Retry', 'Stop'], multiple: false },
        { text: 'Checks?', choices: ['History', 'Identity'], multiple: true },
      ],
    };
    await installFixture(page, { conversation });
    await page.goto(host.origin + '/conversations/owner-1');
    await page.getByRole('radio', { name: 'Retry', exact: true }).check();
    await page.getByRole('checkbox', { name: 'History', exact: true }).check();
    // Compare the same pane position after interaction scrolls a control into view.
    await page.locator('.question-form').evaluate((form) => {
      form.scrollTop = 0;
    });
    await page.evaluate(() => document.fonts.ready);
    await page.screenshot({
      path: directory + '/question-' + viewport.width + '.png',
      fullPage: true,
    });
    await page.close();
  }
} finally {
  await browser?.close();
  await host.stop();
}
