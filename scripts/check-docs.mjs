import { execFileSync, spawnSync } from 'node:child_process';
import { existsSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const instructionsByteLimit = 1500;
const agentInstructions = 'AGENTS.md';
const skillsawBlock = /<!-- skillsaw:start -->[\s\S]*?<!-- skillsaw:end -->/;

export function instructionBytes(body) {
  return Buffer.byteLength(body.replace(skillsawBlock, ''));
}

function main() {
  const root = fileURLToPath(new URL('../', import.meta.url));
  const files = [...new Set(execFileSync('git',
    ['ls-files', '--cached', '--others', '--exclude-standard', '-z', '--', '*.md'],
    { cwd: root, encoding: 'utf8' }).split('\0').filter(Boolean))]
    .filter(file => existsSync(resolve(root, file)));
  const instructions = readFileSync(resolve(root, agentInstructions), 'utf8');
  if (instructionBytes(instructions) > instructionsByteLimit) {
    console.error(agentInstructions + ': limit outside the Skillsaw block is ' + instructionsByteLimit + ' bytes');
    process.exitCode = 1;
  }
  runCheck(root, 'remark', ['--use', 'remark-validate-links', '--frail', '--quiet', '--no-stdout', '--', ...files]);
  runCheck(root, 'skillsaw', ['prose', 'check', ...files]);
}

function runCheck(root, tool, args) {
  const result = spawnSync(resolve(root, 'node_modules/.bin', tool), args,
    { cwd: root, stdio: 'inherit' });
  if (result.status !== 0) {
    if (result.error) console.error(result.error.message);
    process.exitCode = 1;
  }
}

if (process.argv[1] && fileURLToPath(import.meta.url) === resolve(process.argv[1])) main();
