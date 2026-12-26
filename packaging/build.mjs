// Run with make packages on Linux or macOS. No cross-platform C toolchain required.
import { createHash } from 'node:crypto';
import { execFileSync } from 'node:child_process';
import { mkdirSync, readFileSync, writeFileSync, mkdtempSync, rmSync } from 'node:fs';
import { resolve } from 'node:path';
import { tmpdir } from 'node:os';
import { buildDesktop } from './desktop.mjs';

const version = process.argv[2];
if (!/^[a-zA-Z0-9][a-zA-Z0-9.+-]*$/.test(version)) throw Error('Invalid version');
const out = resolve('bin/packages', version);
mkdirSync(out, { recursive: true });
const sums = [];

for (const os of ['linux', 'darwin', 'windows']) {
  for (const arch of ['amd64', 'arm64']) {
    const temp = mkdtempSync(resolve(tmpdir(), 'breeze-build-'));
    const name = 'Breeze-' + (os === 'darwin' ? 'macOS' : os) + '-' + (arch === 'amd64' ? 'x64' : arch) + (os === 'linux' ? '.tar.gz' : '.zip');
    console.log(name);
    try {
      const target = buildDesktop(temp, os, arch, version);
      if (os === 'linux') execFileSync('tar', ['czf', name, target], { cwd: temp });
      else execFileSync('zip', ['-qr', name, target], { cwd: temp });
      const bytes = readFileSync(resolve(temp, name));
      writeFileSync(resolve(out, name), bytes);
      sums.push(createHash('sha256').update(bytes).digest('hex') + '  ' + name);
    } finally {
      rmSync(temp, { recursive: true, force: true });
    }
  }
}
writeFileSync(out + '/SHA256SUMS', sums.join('\n') + '\n');
