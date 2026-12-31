import { execFileSync, spawnSync } from 'node:child_process';
import { closeSync, mkdirSync, mkdtempSync, openSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { basename, dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { parseArgs } from 'node:util';

const skillsawVersion = '0.31.0';
const lizardVersion = '1.26.2';
const minimumScore = 86;
const skillsaw = fileURLToPath(new URL('../node_modules/.bin/skillsaw', import.meta.url));
const skillsawPackage = new URL('../node_modules/@skillsaw/cli/package.json', import.meta.url);

function isSource(path) {
  if (/\.gen\.go$|\.d\.ts$|^web\/app\/api\/(generated\/|schema\.ts$)/.test(path)) {
    return false;
  }
  return /\.(go|js|jsx|ts|tsx|mjs|cjs|gts|gjs)$/.test(path);
}

function productFiles(revision) {
  const tracked = execFileSync('git', [
    'ls-tree', '-r', '-z', '--name-only', revision, '--', 'cmd', 'internal', 'pkg', 'web/app',
  ], { encoding: 'utf8' }).split('\0');

  return tracked.filter(path => {
    if (/(^|\/)(tests?|specs?|__tests__|cypress|e2e)\/|(^|\/)test_[^/]*$|[._-](test|spec)\.[^/.]+$/.test(path)) {
      return false;
    }
    return isSource(path) && (path.startsWith('web/app/') || path.endsWith('.go'));
  });
}

function checkToolVersions() {
  const { version } = JSON.parse(readFileSync(skillsawPackage, 'utf8'));
  if (version !== skillsawVersion) {
    throw new Error(`Expected Skillsaw ${skillsawVersion}, found ${version}.`);
  }
  const lizard = execFileSync('lizard', ['--version'], { encoding: 'utf8' }).trim();
  if (lizard !== lizardVersion) {
    throw new Error(`Expected Lizard ${lizardVersion}, found ${lizard}.`);
  }
}

function createSnapshot(directory, revision, files) {
  mkdirSync(directory);
  execFileSync('git', ['init', '--quiet', '--template='], { cwd: directory });
  // An empty base makes Skillsaw scan every selected file.
  execFileSync('git', [
    '-c', 'user.name=Code Health', '-c', 'user.email=code-health@example.com',
    'commit', '--quiet', '--allow-empty', '--no-gpg-sign', '-m', 'Empty source baseline',
  ], { cwd: directory });
  for (const file of files) {
    const path = join(directory, file);
    mkdirSync(dirname(path), { recursive: true });
    const source = execFileSync('git', ['show', `${revision}:${file}`]);
    writeFileSync(path, source);
  }
}

function readMeasurement(directory, reportPath) {
  // Write the JSON to a file so the CLI can finish writing large reports.
  const output = openSync(reportPath, 'w');
  try {
    const result = spawnSync(skillsaw, ['quality', 'measure', '--base', 'HEAD', '--json'], {
      cwd: directory, stdio: ['ignore', output, 'inherit'],
    });
    if (result.error) {
      throw result.error;
    }
    if (result.status !== 0) {
      throw new Error(`Skillsaw failed (${result.signal ?? result.status}).`);
    }
  } finally {
    closeSync(output);
  }

  const report = JSON.parse(readFileSync(reportPath, 'utf8'));
  if (report.warnings.length) {
    throw new Error(`Skillsaw measurement warnings: ${report.warnings.join(' ')}`);
  }
  return report;
}

function measure(directory, reportPath, files) {
  const report = readMeasurement(directory, reportPath);
  const measured = new Set(report.files
    .filter(file => file.test === false && Number.isInteger(file.head?.loc))
    .map(file => file.path));
  const missing = files.filter(file => !measured.has(file));
  const score = report.score.after;
  if (missing.length || measured.size !== files.length || !Number.isInteger(score) || score < 0 || score > 100) {
    const reason = missing.length ? `Missing files: ${missing.join(', ')}.`
      : `Reported ${measured.size} of ${files.length} files with score ${score}.`;
    throw new Error(`Incomplete Lizard measurement for ${basename(directory)}. ${reason}`);
  }
  return score;
}

export function checkMinimum(rows) {
  const belowMinimum = rows.filter(({ score }) => score < minimumScore);
  if (belowMinimum.length) {
    const scores = belowMinimum.map(({ label, score }) => `${label} (${score})`).join(', ');
    throw new Error(`Skillsaw scores below ${minimumScore}: ${scores}.`);
  }
}

function changedScores(snapshot, revision, base) {
  const paths = execFileSync('git', [
    'diff', '--name-only', '-z', '--diff-filter=ACMRT', '--end-of-options', `${base}...${revision}`, '--',
    'api', 'charts', 'cmd', 'internal', 'pkg', 'scripts', 'tests', 'web',
  ], { encoding: 'utf8' }).split('\0');
  const files = paths.filter(isSource);
  if (!files.length) {
    return [];
  }
  const directory = join(snapshot, 'Changed');
  createSnapshot(directory, revision, files);
  const report = readMeasurement(directory, join(snapshot, 'Changed.json'));
  const results = new Map(report.files.map(file => [file.path, file]));
  return files.flatMap(label => {
    const file = results.get(label);
    if (file?.head?.functions === 0) {
      return [];
    }
    const score = file?.health.after;
    if (!Number.isInteger(score) || score < 0 || score > 100) {
      throw new Error(`Missing Skillsaw score for ${label}.`);
    }
    return [{ label, score, files: 1 }];
  });
}

function main() {
  const { values, positionals } = parseArgs({
    options: { enforce: { type: 'boolean' }, base: { type: 'string' } },
    allowPositionals: true,
  });
  checkToolVersions();
  const revision = execFileSync('git', [
    'rev-parse', '--verify', '--end-of-options', `${positionals[0] ?? 'HEAD'}^{commit}`,
  ], { encoding: 'utf8' }).trim();
  const snapshot = mkdtempSync(join(tmpdir(), 'code-health-'));
  try {
    const rows = productScores(snapshot, revision);
    if (values.base) {
      rows.push(...changedScores(snapshot, revision, values.base));
    }
    printReport(revision, rows, values.enforce);
    if (values.enforce) {
      checkMinimum(rows);
    }
  } finally {
    rmSync(snapshot, { recursive: true, force: true });
  }
}

function productScores(snapshot, revision) {
  const files = productFiles(revision);
  const goFiles = files.filter(file => !file.startsWith('web/app/'));
  const webFiles = files.filter(file => file.startsWith('web/app/'));
  return [
    ['Combined', files],
    ['Go', goFiles],
    ['Web', webFiles],
  ].map(([label, selected]) => {
    const directory = join(snapshot, label);
    createSnapshot(directory, revision, selected);
    const score = measure(directory, join(snapshot, `${label}.json`), selected);
    return { label, score, files: selected.length };
  });
}

function printReport(revision, rows, enforce) {
  console.log([
    '## Code health', '',
    `Commit: \`${revision}\``,
    `Tools: Skillsaw ${skillsawVersion}, Lizard ${lizardVersion}`,
    enforce ? `Mode: enforce minimum ${minimumScore}` : 'Mode: report only', '',
    '| Source | Score | Files |',
    '| --- | ---: | ---: |',
    ...rows.map(({ label, score, files }) => `| ${label} | ${score} | ${files} |`),
  ].join('\n'));
}

if (import.meta.main) {
  try {
    main();
  } catch (error) {
    console.error(`Code health: ${error.message}`);
    process.exitCode = 1;
  }
}
