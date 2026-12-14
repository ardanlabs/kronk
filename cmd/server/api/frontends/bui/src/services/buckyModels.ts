import type { BuckyCatalogEntry, BuckyModelEntry } from '../types';

export function findInstalledModel(entry: BuckyCatalogEntry, installed: BuckyModelEntry[]) {
  // The SDK indexes the download filename, not necessarily the catalog ID.
  const filename = new URL(entry.url).pathname.split('/').pop() ?? '';
  const id = filename.replace(/^ggml-/, '').replace(/\.bin$/, '');
  return installed.find(m => m.id === id) ?? installed.find(m => m.id === entry.id);
}

export function translatorModels(installed: BuckyModelEntry[], preferred: string | null) {
  // Exclude both Silero names without restricting custom Whisper downloads to the catalog.
  const models = installed.filter(m => !/^silero-v(?:ad|\d+(?:\.\d+)*)$/i.test(m.id));
  const selected = models.find(m => m.id === preferred) ?? models[0];
  return { models, selectedModel: selected?.id ?? '' };
}
