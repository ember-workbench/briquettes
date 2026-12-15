export {};

// @types/qunit omits QUnit's modern reporter events; these are the events we consume.
declare global {
  interface QUnit {
    on(event: 'testEnd', callback: (result: { status: string }) => void): void;
    on(
      event: 'runEnd',
      callback: (result: {
        testCounts: {
          passed: number;
          failed: number;
          skipped: number;
          todo: number;
          total: number;
        };
      }) => void,
    ): void;
  }
}
