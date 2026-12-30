import { ComponentHarness, Harness, role } from '@harnessed-ts/core';

@Harness({ host: role('group', { name: 'Filter work by status' }) })
export class WorkFilterHarness extends ComponentHarness {
  showCompleted() {
    return this.elementBy(role('radio', { name: /^Completed\b/ })).click();
  }

  showOpen() {
    return this.elementBy(role('radio', { name: /^Open\b/ })).click();
  }
}
