import { ComponentHarness, Harness, role, testId } from '@harnessed-ts/core';

@Harness({ host: testId('composer') })
export class ComposerHarness extends ComponentHarness {
  get message() {
    return this.elementBy(role('textbox', { name: 'Message the foreman' }));
  }
  async write(text) {
    await this.message.fill(text);
  }
  async draft() {
    return this.message.inputValue();
  }
}
