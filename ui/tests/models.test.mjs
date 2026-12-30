import test from 'node:test';
import assert from 'node:assert/strict';
import { activeAgents, modelGroups, modelKey, modelName, priceLabel } from '../src/lib/models.ts';

const or = (model, created = 0, extra = {}) => ({ provider: 'openrouter', model, name: model, images: false, created, ...extra });

test('names stay readable with or without the catalog', () => {
  const claude = { provider: 'openrouter', model: 'anthropic/claude-example-1.5' };
  assert.equal(modelName(claude), 'Claude Example 1.5');
  assert.equal(modelName({ provider: 'chatgpt', model: 'gpt-6-mini' }), 'GPT 6 Mini');
  assert.equal(modelName(claude, [{ ...claude, name: 'Anthropic: Claude Example 1.5' }]), 'Claude Example 1.5');
  assert.equal(modelName({ provider: 'local', model: 'qwen3:30b' }), 'qwen3:30b');
  assert.equal(modelName({ provider: '', model: '' }), 'Choose a model');
  assert.equal(modelName(undefined), '');
});

test('prices are only shown when known', () => {
  assert.equal(priceLabel(or('a/b', 0, { input_price: 4, output_price: 20 })), '$4 in · $20 out per 1M tokens');
  assert.equal(priceLabel(or('a/b', 0, { input_price: 0.075, output_price: 0.3 })), '$0.075 in · $0.3 out per 1M tokens');
  assert.equal(priceLabel(or('a/b')), '');
  assert.equal(priceLabel(or('a/b:free')), 'Free');
  assert.equal(priceLabel({ ...or('x'), provider: 'chatgpt' }), 'Included in your plan');
});

test('the short list leads with favorites and never repeats a model', () => {
  const options = [
    { ...or('gpt-x'), provider: 'chatgpt' },
    ...[1, 2, 3, 4, 5, 6].map((n) => or('google/gemini-' + n, n)),
    or('google/gemini-9:free', 9),
    or('obscure/model', 10),
  ];
  const groups = modelGroups(options, ['openrouter:google/gemini-6', 'openrouter:gone/model'], '');
  assert.deepEqual(
    groups.map((g) => g.title),
    ['Favorites', 'Your ChatGPT plan', 'Newest on OpenRouter'],
  );
  assert.deepEqual(
    groups[2].items.map((m) => m.model),
    ['google/gemini-5', 'google/gemini-4', 'google/gemini-3', 'google/gemini-2'],
  );
  const keys = groups.flatMap((g) => g.items.map(modelKey));
  assert.equal(new Set(keys).size, keys.length);
});

test('search covers every model, in any word order', () => {
  const options = [or('obscure/model', 1), or('google/gemini-pro', 2)];
  assert.deepEqual(modelGroups(options, [], 'PRO gemini')[0].items, [options[1]]);
  assert.deepEqual(modelGroups(options, [], 'obscure')[0].items, [options[0]]);
  assert.deepEqual(modelGroups(options, [], 'nothing'), []);
});

test('installed agents stay distinct from the same family of OpenRouter models', () => {
  const agy = { provider: 'agy', model: 'default', name: 'Antigravity CLI', images: false };
  const claude = { ...agy, provider: 'claude', name: 'Claude Code' };
  const gemini = or('google/gemini-pro');
  const options = [agy, claude, gemini];
  assert.equal(modelName(agy), 'Antigravity');
  assert.equal(modelName(claude), 'Claude Code');
  assert.deepEqual(modelGroups(options, [], '')[0].items, [agy, claude]);
  assert.deepEqual(modelGroups(options, [], 'Gemini')[0].items, [agy, gemini]);
  assert.match(priceLabel(agy), /own default/);
  const codex = { ...agy, provider: 'codex', name: 'Codex' };
  assert.equal(modelName({ ...codex, model: 'gpt-6' }), 'Codex · gpt-6');
  assert.deepEqual(modelGroups([codex, { ...codex, model: 'gpt-6', name: 'GPT-6' }], [], '').map((g) => g.title), ['Installed agents', 'Codex']);
});

test('only agents that are installed and turned on can answer', () => {
  const state = { agents: [{ id: 'claude', name: 'Claude Code' }, { id: 'codex', name: 'Codex' }], settings: { agents: { codex: { on: true }, agy: { on: true } } } };
  assert.deepEqual(activeAgents(state).map((a) => a.id), ['codex']);
  assert.deepEqual(activeAgents(null), []);
});

test('multiple local models stay distinct in groups, favorites and search', () => {
  const a = { provider: 'local', model: 'qwen4-35b-a3b', name: 'qwen4-35b-a3b', images: false };
  const b = { provider: 'local', model: 'qwen4-35b-a3b-uncensored', name: 'qwen4-35b-a3b-uncensored', images: true };
  assert.deepEqual(
    modelGroups([a, b], ['local:qwen4-35b-a3b-uncensored'], '').map((g) => [g.title, g.items.map((m) => m.model)]),
    [
      ['Favorites', ['qwen4-35b-a3b-uncensored']],
      ['On your computer', ['qwen4-35b-a3b']],
    ],
  );
  assert.deepEqual(modelGroups([a, b], [], 'uncensored')[0].items, [b]);
});
