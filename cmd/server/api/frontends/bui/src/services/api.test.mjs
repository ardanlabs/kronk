import test from 'node:test';
import assert from 'node:assert/strict';
import { api } from './api.ts';

function sseResponse(frames) {
  const encoder = new TextEncoder();
  const stream = new ReadableStream({
    start(controller) {
      for (const frame of frames) {
        controller.enqueue(encoder.encode(frame));
      }
      controller.close();
    },
  });
  return new Response(stream, {
    status: 200,
    headers: { 'Content-Type': 'text/event-stream' },
  });
}

test('generateImage surfaces server error.message after progress events', async () => {
  const origFetch = globalThis.fetch;
  const progressEvents = [];
  globalThis.fetch = async () =>
    sseResponse([
      'event: progress\ndata: {"scope":"request","status":"progress","stage":"denoise","step":1,"steps":4,"percent":25}\n\n',
      'event: error\ndata: {"error":{"message":"model failed to generate image","type":"internal_server_error","code":"internal"}}\n\n',
    ]);

  try {
    await assert.rejects(
      () => api.generateImage({ model: 'flux', prompt: 'a cat' }, (ev) => progressEvents.push(ev)),
      (err) => {
        assert.ok(err instanceof Error);
        assert.equal(err.message, 'model failed to generate image');
        return true;
      },
    );
    assert.equal(progressEvents.length, 1);
    assert.equal(progressEvents[0].step, 1);
  } finally {
    globalThis.fetch = origFetch;
  }
});

test('generateImage falls back to generic message when error message is absent', async () => {
  const origFetch = globalThis.fetch;
  globalThis.fetch = async () =>
    sseResponse([
      'event: progress\ndata: {"scope":"request","status":"progress","stage":"denoise","step":1,"steps":4,"percent":25}\n\n',
      'event: error\ndata: {"error":{}}\n\n',
    ]);

  try {
    await assert.rejects(
      () => api.generateImage({ model: 'flux', prompt: 'a cat' }, () => {}),
      (err) => {
        assert.ok(err instanceof Error);
        assert.equal(err.message, 'Image generation failed');
        return true;
      },
    );
  } finally {
    globalThis.fetch = origFetch;
  }
});

test('generateImage preserves flat error.message payload', async () => {
  const origFetch = globalThis.fetch;
  globalThis.fetch = async () =>
    sseResponse([
      'event: error\ndata: {"message":"flat stream error"}\n\n',
    ]);

  try {
    await assert.rejects(
      () => api.generateImage({ model: 'flux', prompt: 'a cat' }, () => {}),
      (err) => {
        assert.ok(err instanceof Error);
        assert.equal(err.message, 'flat stream error');
        return true;
      },
    );
  } finally {
    globalThis.fetch = origFetch;
  }
});
