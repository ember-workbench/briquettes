import { run } from '@ember/runloop';
import { visitWithRehydration } from '@veneer-ts/ember';
import Application from './app/app';
import { pinSession } from './app/api/session';

await run(() => {
  pinSession(document);
  const rootElement = document.getElementById('root');
  if (!rootElement) {
    throw new Error('The Workspace root is missing.');
  }
  const app = Application.create({ autoboot: false });
  const url = location.pathname + location.search + location.hash;
  return visitWithRehydration(app, url, { rootElement });
});
