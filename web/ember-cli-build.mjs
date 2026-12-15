import EmberApp from 'ember-cli/lib/broccoli/ember-app.js';
import { compatBuild } from '@embroider/compat';

export default async function (defaults) {
  const { buildOnce } = await import('@embroider/vite');
  // API/components use explicit imports; keep colocated tests out of Ember's registry.
  return compatBuild(new EmberApp(defaults, {}), buildOnce, { staticAppPaths: ['api', 'components'] });
}
