export async function launchBrowser() {
  const { chromium } = await import(process.env.PLAYWRIGHT_MODULE || 'playwright');
  let options = {};
  if (process.env.CHROMIUM_MODULE) {
    const { default: Chromium } = await import(process.env.CHROMIUM_MODULE);
    options = { executablePath: await Chromium.executablePath(), args: Chromium.args };
  }
  return chromium.launch(options);
}
