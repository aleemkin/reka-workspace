import assert from 'node:assert/strict';
import { test } from 'node:test';
import { baseOrigin } from './origin.mjs';

test('release builds require HTTPS; watch builds allow only loopback HTTP', () => {
  assert.equal(baseOrigin('https://reka.example'), 'https://reka.example');
  for (const host of ['localhost', '127.0.0.1', '127.0.0.2', '[::1]']) {
    const url = `http://${host}:8080`;
    assert.equal(baseOrigin(url, true), url);
    assert.throws(() => baseOrigin(url));
  }
  for (const url of ['http://reka.example', 'http://127.evil.example', 'http://localhost.evil.example',
    'http://10.10.0.1', 'ftp://localhost', 'https://user:pass@reka.example',
    'https://reka.example/path', 'https://reka.example?query=1', 'https://reka.example#fragment']) {
    assert.throws(() => baseOrigin(url, true), url);
    assert.throws(() => baseOrigin(url), url);
  }
});
