import { ComponentHarness, Harness, role, testId } from '@harnessed-ts/core';

@Harness({ host: testId('question-form') })
export class QuestionFormHarness extends ComponentHarness {
  field(index) {
    return this.elementBy(role('textbox')).nth(index);
  }
  async write(index, text) {
    await this.field(index).fill(text);
  }
  async draft(index) {
    return this.field(index).inputValue();
  }
  async notice() {
    return this.elementBy(role('alert')).text();
  }
}
