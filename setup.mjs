// Build a standalone app from a clone or source ZIP. No global installs.
import { execFileSync } from 'node:child_process';
import { resolve } from 'node:path';
import { buildDesktop } from './packaging/desktop.mjs';

function npm(...args) {
  // On Windows npm is a .cmd script. Only pass the fixed arguments below.
  const options = { cwd: 'ui', stdio: 'inherit' };
  if (process.platform === 'win32') execFileSync('cmd.exe', ['/d', '/c', 'npm', ...args], options);
  else execFileSync('npm', args, options);
}

function setup() {
  const [major, minor] = process.versions.node.split('.').map(Number);
  if (major < 22 || (major === 22 && minor < 6)) {
    throw Error('Install Node.js 22.6 or newer from https://nodejs.org/ and reopen your terminal.');
  }
  process.chdir(import.meta.dirname);
  const [os, arch] = execFileSync('go', ['env', 'GOHOSTOS', 'GOHOSTARCH'], { encoding: 'utf8' }).trim().split(/\s+/);
  console.log('Installing dependencies and building the Breeze interface…');
  npm('ci', '--include=dev');
  npm('run', 'build', '--', '--outDir', 'desktop-dist');
  console.log('Building Breeze Desktop…');
  const app = buildDesktop('bin', os, arch, 'development');
  const command = os === 'darwin' ? 'open bin/Breeze.app' : os === 'windows' ? '.\\bin\\Breeze.exe' : './bin/Breeze';
  console.log('Built ' + resolve('bin', app));
  console.log('Run ' + command + ' from the repository folder to open Breeze.');
}

try {
  setup();
} catch (error) {
  if (error.code === 'ENOENT' && error.path === 'go') {
    console.error('Install Go 1.26 or newer from https://go.dev/dl/ and reopen your terminal.');
  } else if (error.code === 'ENOENT' && error.path === 'npm') {
    console.error('Install npm with Node.js from https://nodejs.org/ and reopen your terminal.');
  } else {
    console.error('Breeze setup failed. ' + error.message);
  }
  process.exitCode = 1;
}
