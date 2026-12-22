import test from 'node:test';
import assert from 'node:assert/strict';
import { isSelfHostedTopic } from '../src/lib/notify.ts';

test('only direct self-hosted topic URLs enable a test push', () => {
  for (const url of [
    '',
    'topic',
    'https://push.example.org/',
    'https://ntfy.sh/topic',
    ' http://NTFY.SH.:8080/topic ',
    'https://sub.ntfy.sh/topic',
    'https://push.example.org@ntfy.sh/topic',
    'https://ntfy。sh/topic',
  ]) {
    assert.equal(isSelfHostedTopic(url), false, url);
  }
  for (const url of ['http://127.0.0.1:8080/topic', 'https://push.example.org/base/topic', 'https://myntfy.sh/topic']) {
    assert.equal(isSelfHostedTopic(url), true, url);
  }
});
