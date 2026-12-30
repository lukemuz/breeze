import test from 'node:test';
import assert from 'node:assert/strict';
import { deviceName, followKeyboard } from '../src/lib/device.ts';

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

test('turning the phone is not mistaken for a keyboard', (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const style = {};
  const root = { clientHeight: 844, classList: { toggle() {} }, style: { setProperty: (k, v) => (style[k] = v) } };
  const view = Object.assign(new EventTarget(), { height: 844, scale: 1 });
  let typing = false;
  const fake = {
    navigator: { userAgent: 'iPhone', maxTouchPoints: 5 },
    document: { documentElement: root, activeElement: { matches: () => typing } },
    window: Object.assign(new EventTarget(), { visualViewport: view, scrollTo() {} }),
  };
  for (const [name, value] of Object.entries(fake)) {
    const old = Object.getOwnPropertyDescriptor(globalThis, name);
    Object.defineProperty(globalThis, name, { value, configurable: true });
    t.after(() => (old ? Object.defineProperty(globalThis, name, old) : delete globalThis[name]));
  }
  const resize = (height) => {
    view.height = height;
    view.dispatchEvent(new Event('resize'));
    return style['--app-height'];
  };
  followKeyboard();
  // Back upright: the page is tall again while the visible area still has its sideways height.
  assert.equal(resize(390), '100dvh');
  typing = true;
  assert.equal(resize(500), '500px', 'a real keyboard still shrinks the page');
  // The final size arrives without another event.
  view.height = 844;
  t.mock.timers.tick(500);
  assert.equal(style['--app-height'], '100dvh');
});
