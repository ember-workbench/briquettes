import { createEmberRenderer, type EmberApplication } from '@veneer-ts/ssr/ember';
import { clearWindow } from 'isomorphic-dompurify';
import Application from './app/app';

const renderEmber = createEmberRenderer({
  rehydrate: true,
  // Veneer reads getURL only after it visits the route.
  app: () => Application.create({ autoboot: false }) as EmberApplication,
});

export async function render(request: Parameters<typeof renderEmber>[0]) {
  try {
    return await renderEmber(request);
  } finally {
    clearWindow();
  }
}
