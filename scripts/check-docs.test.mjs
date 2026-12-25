import assert from 'node:assert/strict';
import test from 'node:test';

import { instructionBytes } from './check-docs.mjs';

test('counts only repository instructions against the byte limit', () => {
  const managed = '<!-- skillsaw:start -->\n' + 'Generated. '.repeat(500) + '\n<!-- skillsaw:end -->';
  assert.equal(instructionBytes('é' + managed + '\n'), 3);
});
