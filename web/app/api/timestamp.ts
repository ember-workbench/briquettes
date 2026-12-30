import { parseRfc3339 } from '@millwork-ts/core';

const WIRE_TIMESTAMP = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/;
const SUB_MILLISECOND_FRACTION = /(\.\d{3})\d+/;

/** Read a Briquettes timestamp for display and ordering while preserving its original wire value. */
export function readTimestamp(raw: unknown) {
  if (typeof raw !== 'string' || !WIRE_TIMESTAMP.test(raw)) {
    return undefined;
  }
  try {
    // The workspace orders and formats timestamps at millisecond precision.
    const { epochMilliseconds } = parseRfc3339(raw.replace(SUB_MILLISECOND_FRACTION, '$1'));
    return { raw, epochMilliseconds };
  } catch {
    return undefined;
  }
}
