import crypto from "k6/crypto";
import http from 'k6/http';
import { check, fail, sleep } from 'k6';
import { Counter, Trend } from 'k6/metrics';

const fixture = JSON.parse(open(__ENV.REKA_LOAD_CONFIG));
const wav = open(__ENV.REKA_LOAD_WAV, 'b');
const served = new Counter('practice_served');
const completed = new Counter('practice_completed');
const feedback = new Trend('answer_to_feedback_ms', true);
const vus = Number(__ENV.K6_VUS || 5);

export const options = {
  vus,
  duration: __ENV.K6_DURATION || '30s',
  thresholds: {
    http_req_failed: ['rate<0.01'],
    checks: ['rate>0.99'],
    'http_req_duration{operation:summary}': ['p(95)<1000'],
    'http_req_duration{operation:sync}': ['p(95)<2000'],
    answer_to_feedback_ms: ['p(95)<5000'],
    practice_served: ['count>0'],
    practice_completed: ['count>0'],
  },
  systemTags: ['status', 'method', 'name', 'scenario', 'expected_response'],
};

function request(method, path, client, operation, body, contentType = 'application/json', expectedStatus = 200) {
  const response = http.request(method, fixture.base_url + path, body, {
    headers: { Authorization: `Bearer ${client.token}`, 'Content-Type': contentType },
    tags: { name: operation, operation },
    timeout: '10s',
  });
  if (!check(response, { [`${operation}: HTTP ${expectedStatus}`]: r => r.status === expectedStatus })) {
    fail(`${operation} returned HTTP ${response.status}`);
  }
  return response.json();
}

export default function () {
  const client = fixture.clients[(__VU - 1) % fixture.clients.length];
  const vault = `/api/v1/vaults/${client.vault_id}`;
  request('GET', `${vault}/practice/summary`, client, 'summary');
  request('GET', `${vault}/analytics`, client, 'analytics');
  request('GET', `${vault}/practice/history?limit=20`, client, 'history');

  const path = `load-${__VU}-${__ITER}.md`;
  const upload = request('PUT', `${vault}/sync/${path}`, client, 'sync', JSON.stringify({
    _id: path, note_id: `load-${__VU}-${__ITER}`,
    content: `# Cells\n\nMitochondria produce ATP. Revision ${__ITER}.`,
  }), 'application/json', 201);
  check(upload, { 'sync persisted its revision': r => r.ok && r.rev });

  const next = request('POST', `${vault}/practice/acquire`, client, 'acquire', '{}');
  if (!next.done) {
    served.add(1);
    const started = Date.now();
    const recording = `/api/v1/attempts/${next.attempt_id}/recording`;
    const grant = request('POST', recording, client, 'recording', JSON.stringify({
      size: wav.byteLength, sha256: crypto.sha256(wav, 'hex'),
    }));
    const stored = http.put(grant.url, wav, { headers: { 'If-None-Match': '*' }, tags: { name: 'storage' } });
    check(stored, { 'storage status': response => response.status === 200 });
    request('POST', `${recording}/confirm`, client, 'confirm', JSON.stringify({ key: grant.key }), 'application/json', 202);
    const status = request('GET', `/api/v1/attempts/${next.attempt_id}/status`, client, 'status');
    if (check(status, { 'attempt completed': r => r.status === 'completed' })) {
      completed.add(1);
      feedback.add(Date.now() - started);
    }
  }
  sleep(0.2);
}
