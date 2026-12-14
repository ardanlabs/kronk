import test from 'node:test';
import assert from 'node:assert/strict';
import { findInstalledModel, translatorModels } from './buckyModels.ts';

const catalog = {
  id: 'silero-vad',
  url: 'https://huggingface.co/ggml-org/whisper-vad/resolve/main/ggml-silero-v5.1.2.bin',
};
const detector = { id: 'silero-v5.1.2' };
const whisper = { id: 'tiny' };

test('detector-only installation keeps the removal ID and clears a saved Translator choice', () => {
  assert.equal(findInstalledModel(catalog, [detector]), detector);
  assert.deepEqual(translatorModels([detector], detector.id), { models: [], selectedModel: '' });
});

test('mixed installation offers Whisper models and restores only a valid preference', () => {
  const custom = { id: 'custom.en' };
  const installed = [detector, whisper, custom];
  assert.equal(findInstalledModel(catalog, installed), detector);
  assert.deepEqual(translatorModels(installed, detector.id), {
    models: [whisper, custom], selectedModel: whisper.id,
  });
  assert.equal(translatorModels(installed, custom.id).selectedModel, custom.id);
});

test('catalog alias is also excluded and unrelated models do not mark Silero installed', () => {
  const alias = { id: catalog.id };
  assert.equal(findInstalledModel(catalog, [alias]), alias);
  assert.equal(findInstalledModel(catalog, [whisper]), undefined);
  assert.deepEqual(translatorModels([alias], null).models, []);
});
