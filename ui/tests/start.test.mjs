import test from 'node:test';
import assert from 'node:assert/strict';
import { brief, isShort, startingPoints, usingLine, waiting } from '../src/lib/start.ts';

test('the greeting says what waits, in words', () => {
  assert.equal(waiting({ needs: 2, due: 0, fresh: 1 }), 'Two things need you, and one is new.');
  assert.equal(waiting({ needs: 1, due: 1, fresh: 3 }), 'One thing needs you, one is due, and three are new.');
  assert.equal(waiting({ needs: 0, due: 2, fresh: 0 }), 'Two things are due.');
  assert.equal(waiting({ needs: 0, due: 0, fresh: 12 }), '12 things are new.');
  assert.match(waiting({ needs: 0, due: 0, fresh: 0 }), /caught up/);
});

test('the line above the message says what is used, and where it is', () => {
  const file = (name, path) => ({ is: 'note:' + name, name, path });
  assert.equal(usingLine([]), 'Using only what you type');
  assert.equal(usingLine([file('Money.html', '~/D'), file('About me.md', '~/D')]), 'Using Money.html and About me.md in ~/D');
  const folder = { is: 'folder:shop', name: 'shop', path: '~/code/shop', folder: true };
  assert.equal(usingLine([folder, file('Plan.md', '~/D')]), 'Using Plan.md in ~/D, and ~/code/shop');
  assert.equal(usingLine([folder, file('a.py', '~/code/shop/src')]), 'Using a.py in ~/code/shop/src', 'its folder goes without saying');
  const always = { ...file('About me.md', '~/D'), always: true };
  assert.equal(usingLine([folder, always]), 'Using ~/code/shop', 'and so does what every chat reads');
  assert.equal(usingLine([always], '~/D'), 'Using ~/D');
  assert.equal(usingLine(['a', 'b', 'c', 'd'].map((n) => file(n, '~/D'))), 'Using a and 3 more files in ~/D');
});

test('there is always a place to begin, from the user’s own things first', () => {
  const none = { threads: [], notes: [], folders: [], artifacts: [] };
  assert.equal(startingPoints(none).length, 3);
  assert.ok(startingPoints(none).every((p) => p.draft));
  const task = { line: 1, text: 'Send the invoice', done: false };
  const note = (access) => ({ id: 'n', title: 'Plan', project: 'Work', access, tasks: [{ ...task, text: 'Old', done: true }, task] });
  const all = {
    threads: [
      { id: 'a', title: 'Busy', busy: true },
      { id: 'b', title: 'Trip', folder: 'Trip', updated_at: new Date().toISOString() },
    ],
    notes: [note('general')],
    folders: [{ name: 'shop', title: 'shop', linked: true, path: '~/code/shop' }],
    artifacts: [],
    about: 'me',
  };
  const points = startingPoints(all);
  assert.deepEqual([points[0].chat, points[1].folder, points[2].folder], ['b', 'Work', 'shop']);
  assert.match(points[1].draft, /Send the invoice/);
  assert.ok(
    !JSON.stringify(startingPoints({ ...all, notes: [note('private')] })).includes('invoice'),
    'a private note stays out of a message',
  );
  assert.ok(startingPoints({ ...all, folder: 'Trip' }).every((p) => p.chat === 'b' || p.folder === 'Trip'));
});

test('a long task takes one line on the start screen', () => {
  assert.equal(brief('Call the **movers**'), 'Call the movers');
  assert.equal(
    brief('Capture `snapshot()` before and after every turn that changes a file in the folder'),
    'Capture snapshot() before and after every turn that changes…',
  );
  assert.equal(brief('x'.repeat(90)).length, 61);
});

test('only a plain, short answer is large', () => {
  assert.ok(isShort('You have €560 left for May.'));
  for (const text of ['', 'One\n\nTwo', '- one', '# Title', '`' + '``js', 'See https://example.org', 'x'.repeat(221)])
    assert.ok(!isShort(text), text);
});
