import assert from 'node:assert/strict';
import { execFileSync, spawnSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import { checkMinimum } from './report-code-health.mjs';

const reporter = fileURLToPath(new URL('./report-code-health.mjs', import.meta.url));

function fixture(t) {
  const root = mkdtempSync(join(tmpdir(), 'code-health-test-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const git = (...args) => execFileSync('git', args, { cwd: root, encoding: 'utf8' }).trim();
  git('init', '--quiet', '--template=');
  const files = {
    'cmd/report/main.go': [
      'package main', '', 'func score(value int) int {',
      ...Array.from({ length: 18 }, (_, index) => `    if value == ${index} { return ${index} }`),
      '    return 0', '}', '',
    ].join('\n'),
    'internal/note.go': 'package internal\n',
    'web/app/example.gts': 'export const View = <template>Example</template>;\n',
    'web/app/widgets.harness.js': 'export function label() { return "hello"; }\n',
    'pkg/briquettesapi/api.gen.go': 'package briquettesapi\n',
    'cmd/report/main_test.go': 'package main\n',
    'web/app/example.rendering-test.gts': 'export const Test = <template>Test</template>;\n',
    'web/app/api/generated/model.ts': 'export const generated = 1;\n',
    'web/app/api/schema.ts': 'export const schema = 1;\n',
    'web/app/example.d.ts': 'declare const example: number;\n',
    'web/app/types.spec.ts': 'export const fixture = 1;\n',
    'scripts/report.ts': 'export const report = 1;\n',
  };
  for (const [file, content] of Object.entries(files)) {
    const path = join(root, file);
    mkdirSync(dirname(path), { recursive: true });
    writeFileSync(path, content);
  }
  git('add', '--', ...Object.keys(files));
  git('-c', 'user.name=Test', '-c', 'user.email=test@example.com',
    'commit', '--quiet', '--no-gpg-sign', '-m', 'Add source fixture');
  return { root, git };
}

test('reports the committed Go and web source even when a score is below the minimum', t => {
  const { root, git } = fixture(t);
  writeFileSync(join(root, 'web/app/untracked.ts'), 'export const ignored = true;\n');
  writeFileSync(join(root, 'cmd/report/main.go'), 'package main\n');

  const report = spawnSync(process.execPath, [reporter, git('rev-parse', 'HEAD')], {
    cwd: root, encoding: 'utf8',
  });

  assert.equal(report.status, 0, report.stderr);
  assert.match(report.stdout, new RegExp(git('rev-parse', 'HEAD')));
  assert.match(report.stdout, /\| Combined \| [0-8]?\d \| 4 \|/);
  assert.match(report.stdout, /\| Go \| [0-8]?\d \| 2 \|/);
  assert.match(report.stdout, /\| Web \| 100 \| 2 \|/);
});

test('enforces the minimum after it prints the complete report', t => {
  const { root } = fixture(t);

  const report = spawnSync(process.execPath, [reporter, 'HEAD', '--enforce'], {
    cwd: root, encoding: 'utf8',
  });

  assert.equal(report.status, 1, report.stderr);
  assert.match(report.stdout, /Mode: enforce minimum 86/);
  assert.match(report.stdout, /\| Web \| 100 \| 2 \|/);
  assert.match(report.stderr, /below 86:.*Go/);
});

test('requires 86 for every score', () => {
  const labels = ['Combined', 'Go', 'Web'];
  assert.doesNotThrow(() => checkMinimum(labels.map(label => ({ label, score: 86 }))));
  for (const low of labels) {
    const rows = labels.map(label => ({ label, score: label === low ? 85 : 86 }));
    assert.throws(() => checkMinimum(rows), { message: `Skillsaw scores below 86: ${low} (85).` });
  }
});

test('rejects an incomplete Lizard scan', t => {
  const { root } = fixture(t);
  const bin = join(root, 'bin');
  mkdirSync(bin);
  writeFileSync(join(bin, 'lizard'), `#!/usr/bin/env node
const { spawnSync } = require('node:child_process');
const args = process.argv.slice(2).filter(arg => arg !== 'internal/note.go');
const result = spawnSync('lizard', args, {
  stdio: 'inherit', env: { ...process.env, PATH: process.env.TEST_LIZARD_PATH },
});
process.exitCode = result.status ?? 1;
`, { mode: 0o755 });

  const report = spawnSync(process.execPath, [reporter], {
    cwd: root,
    encoding: 'utf8',
    env: { ...process.env, PATH: `${bin}:${process.env.PATH}`, TEST_LIZARD_PATH: process.env.PATH },
  });

  assert.equal(report.status, 1);
  assert.match(report.stderr, /Incomplete Lizard measurement for Combined\. Missing files: internal\/note\.go\./);
  assert.equal(report.stdout, '');
});

test('enforces 86 for each changed file, including browser tests', t => {
  const { root, git } = fixture(t);
  writeFileSync(join(root, 'cmd/report/main.go'), 'package main\nfunc main() {}\n');
  const commit = () => {
    git('add', '.');
    git('-c', 'user.name=Test', '-c', 'user.email=test@example.com',
      'commit', '--quiet', '--no-gpg-sign', '-m', 'Update fixture');
  };
  commit();
  const base = git('rev-parse', 'HEAD');
  const path = 'web/tests/flow.mjs';
  mkdirSync(join(root, 'web/tests'));
  writeFileSync(join(root, path), [
    'export function flow() {',
    ...Array.from({ length: 40 }, (_, i) => `  step(${i});`),
    '}', '',
  ].join('\n'));
  commit();
  const report = spawnSync(process.execPath, [reporter, 'HEAD', '--base', base, '--enforce'], {
    cwd: root, encoding: 'utf8',
  });
  assert.equal(report.status, 1);
  assert.match(report.stdout, /\| Combined \| 100 \|/);
  assert.match(report.stdout, /web\/tests\/flow\.mjs/);
  assert.match(report.stderr, /below 86:.*web\/tests\/flow\.mjs/);
});

test('accepts a changed test at 86 and rejects it at 85', () => {
  const label = 'web/tests/flow.mjs';
  assert.doesNotThrow(() => checkMinimum([{ label, score: 86 }]));
  assert.throws(() => checkMinimum([{ label, score: 85 }]), /flow\.mjs \(85\)/);
});
