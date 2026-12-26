import { execFileSync } from 'node:child_process';
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { resolve } from 'node:path';

// Local setup and release archives should produce the same standalone app.
export function buildDesktop(dir, os, arch, version) {
  const win = os === 'windows';
  const mac = os === 'darwin';
  const target = mac ? 'Breeze.app/Contents/MacOS/Breeze' : win ? 'Breeze.exe' : 'Breeze';
  const flags = '-s -w -X main.version=' + version + (win ? ' -H windowsgui' : '');
  execFileSync('go', ['build', '-trimpath', '-tags', 'desktop', '-ldflags', flags, '-o', resolve(dir, target), './cmd/breezed'], {
    env: { ...process.env, GOOS: os, GOARCH: arch, CGO_ENABLED: '0' },
    stdio: 'inherit',
  });
  if (mac) bundleMac(resolve(dir, 'Breeze.app/Contents'), version);
  return mac ? 'Breeze.app' : target;
}

function bundleMac(dir, version) {
  const png = readFileSync('ui/public/icon-512.png');
  const header = Buffer.alloc(16);
  header.write('icns');
  header.writeUInt32BE(png.length + 16, 4);
  header.write('ic09', 8);
  header.writeUInt32BE(png.length + 8, 12);
  mkdirSync(dir + '/Resources', { recursive: true });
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
  <key>CFBundleShortVersionString</key><string>${version.match(/^v?(\d+\.\d+\.\d+)/)?.[1] ?? '0.0.0'}</string>
  <key>LSUIElement</key><true/>
</dict></plist>`,
  );
}
