import { expect, it } from 'vitest';
import { readTimestamp } from './timestamp';

it('uses the timestamp offset and preserves the wire value and fractional precision', () => {
  const raw = '1970-01-01T00:30:00.1234567890+00:30';
  expect(readTimestamp(raw)).toEqual({ raw, epochMilliseconds: 123 });
});

it.each(['2026-02-30T10:00:00Z', '2026-02-28T24:00:00Z', '2026-02-28T10:00:00'])(
  'ignores unusable timestamp %s',
  (raw) => expect(readTimestamp(raw)).toBeUndefined(),
);
