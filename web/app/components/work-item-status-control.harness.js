import { ComponentHarness, Harness, role, testId } from '@harnessed-ts/core';

@Harness({ host: testId('work-item-status-control') })
export class WorkItemStatusControlHarness extends ComponentHarness {
  trigger() {
    return this.elementBy(role('button', { name: 'Work item status: Open' }));
  }
  open() {
    return this.trigger().click();
  }
  option(label) {
    return this.elementBy(role('button', { name: label, exact: true }));
  }
  choose(label) {
    return this.option(label).click();
  }
  size() {
    return this.elementBy(testId('work-item-status')).boundingBox();
  }
}
