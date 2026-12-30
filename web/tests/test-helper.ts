import QUnit from 'qunit';
import { setApplication } from '@ember/test-helpers';
import { start } from 'ember-qunit';
import Application from '../app/app';
import '../app/components/composer.rendering-test.gts';
import '../app/components/question-form.rendering-test.gts';
import '../app/components/transcript.rendering-test.gts';
import '../app/components/modal.rendering-test.gts';
import '../app/components/work-item-status-control.rendering-test.gts';
import '../app/components/list-search.rendering-test.gts';
import '../app/components/agent-pages.rendering-test.gts';
import '../app/components/new-work-item.rendering-test.gts';

QUnit.config.autostart = false;
QUnit.on('testEnd', (result) => {
  if (result.status === 'failed') {
    console.error(JSON.stringify(result));
  }
});
QUnit.on('runEnd', (result) => {
  Object.assign(window, { emberTestResults: result });
});
setApplication(Application.create({ autoboot: false, rootElement: '#ember-testing' }));
start();
