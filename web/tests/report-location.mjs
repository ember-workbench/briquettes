import { resolve } from 'node:path';

export default class ReportLocation {
  constructor({ reportFile }) {
    this.reportFile = reportFile;
  }

  printsToStdio() {
    return true;
  }

  onExit() {
    console.log('Playwright report: ' + resolve(this.reportFile));
  }
}
