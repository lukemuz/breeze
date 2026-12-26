// Run with make packages on Linux or macOS. No cross-platform C toolchain required.
import { createHash } from 'node:crypto';
import { execFileSync } from 'node:child_process';
import { mkdirSync, readFileSync, writeFileSync, mkdtempSync, rmSync } from 'node:fs';
import { resolve } from 'node:path';
import { tmpdir } from 'node:os';

const version = process.argv[2];
if (!/^[a-zA-Z0-9][a-zA-Z0-9.+-]*$/.test(version)) throw Error('Invalid version');
const out = resolve('bin/packages', version);
mkdirSync(out, { recursive: true });
const sums = [];

function bundleMac(dir) {
  const png = readFileSync('ui/public/icon-512.png');
  const header = Buffer.alloc(16);
  header.write('icns');
  header.writeUInt32BE(png.length + 16, 4);
  header.write('ic09', 8);
  header.writeUInt32BE(png.length + 8, 12);
  mkdirSync(dir + '/Resources');
  writeFileSync(dir + '/Resources/Breeze.icns', Buffer.concat([header, png]));
  writeFileSync(
    dir + '/Info.plist',
    `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
  <key>CFBundleName</key><string>Breeze</string>
  <key>CFBundleExecutable</key><string>Breeze</string>
  <key>CFBundleIconFile</key><string>Breeze.icns</string>
  <key>CFBundleIdentifier</key><string>com.lukemuz.breeze</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>${version.replace(/^v/, '')}</string>
  <key>LSUIElement</key><true/>
</dict></plist>`,
  );
}

for (const os of ['linux', 'darwin', 'windows']) {
  for (const arch of ['amd64', 'arm64']) {
    const temp = mkdtempSync(resolve(tmpdir(), 'breeze-build-'));
    const mac = os === 'darwin',
      win = os === 'windows';
    const name = 'Breeze-' + (mac ? 'macOS' : os) + '-' + (arch === 'amd64' ? 'x64' : arch) + (os === 'linux' ? '.tar.gz' : '.zip');
    const target = mac ? 'Breeze.app/Contents/MacOS/Breeze' : win ? 'Breeze.exe' : 'Breeze';
    console.log(name);
    try {
      const flags = '-s -w -X main.version=' + version + (win ? ' -H windowsgui' : '');
      execFileSync('go', ['build', '-trimpath', '-tags', 'desktop', '-ldflags', flags, '-o', resolve(temp, target), './cmd/breezed'], {
        env: { ...process.env, GOOS: os, GOARCH: arch, CGO_ENABLED: '0' },
        stdio: 'inherit',
      });
      if (mac) bundleMac(temp + '/Breeze.app/Contents');
      if (os === 'linux') execFileSync('tar', ['czf', name, target], { cwd: temp });
      else execFileSync('zip', ['-qr', name, mac ? 'Breeze.app' : target], { cwd: temp });
      const bytes = readFileSync(resolve(temp, name));
      writeFileSync(resolve(out, name), bytes);
      sums.push(createHash('sha256').update(bytes).digest('hex') + '  ' + name);
    } finally {
      rmSync(temp, { recursive: true, force: true });
    }
  }
}
writeFileSync(out + '/SHA256SUMS', sums.join('\n') + '\n');
