import { visitWithRehydration } from '@veneer-ts/ember';
import Application from './app/app';
import { pinSession } from './app/api/session';

pinSession(document);
const rootElement = document.getElementById('root');
if (!rootElement) {
  throw new Error('The Workspace root is missing.');
}
const app = Application.create({ autoboot: false });
const url = location.pathname + location.search + location.hash;
await visitWithRehydration(app, url, { rootElement });
