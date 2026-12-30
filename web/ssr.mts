import { createEmberRenderer, type EmberApplication } from '@veneer-ts/ssr/ember';
import Application from './app/app';

export const render = createEmberRenderer({
  rehydrate: true,
  // Veneer reads getURL only after it visits the route.
  app: () => Application.create({ autoboot: false }) as EmberApplication,
});
