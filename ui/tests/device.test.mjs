import test from 'node:test';
import assert from 'node:assert/strict';
import { deviceName } from '../src/lib/device.ts';

test('devices get names people recognize', () => {
  const mac = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 Version/18.0 Safari/605.1.15';
  for (const [ua, touch, want] of [
    ['Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148', 5, 'iPhone'],
    [mac, 5, 'iPad'],
    [mac, 0, 'Safari on Mac'],
    ['Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/140.0.0.0 Safari/537.36', 0, 'Chrome on Linux'],
    ['Mozilla/5.0 (Linux; Android 15) AppleWebKit/537.36 Chrome/140.0.0.0 Mobile Safari/537.36', 5, 'Chrome on Android'],
    ['', 0, 'Browser'],
  ])
    assert.equal(deviceName(ua, touch), want);
});
