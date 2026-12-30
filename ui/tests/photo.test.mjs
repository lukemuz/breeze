import test from 'node:test';
import assert from 'node:assert/strict';
import { fitPhoto } from '../src/lib/photo.ts';

test('photos shrink to their longest side and keep their shape', () => {
  assert.deepEqual(fitPhoto(4032, 3024), { width: 2048, height: 1536 });
  assert.deepEqual(fitPhoto(3024, 4032), { width: 1536, height: 2048 });
  assert.deepEqual(fitPhoto(800, 600), { width: 800, height: 600 });
  assert.deepEqual(fitPhoto(20000, 3), { width: 2048, height: 1 });
});
