import { test, expect } from '@playwright/test';

// API contract pins. Each endpoint's response is asserted at the
// "required keys are present" level — not pinned to exact values
// (which churn) and not pinned to a JSON snapshot (which is brittle
// to additive changes). The bug class caught here is "a field
// silently disappeared from a response" — the kind of thing that
// breaks a frontend caller weeks later.

test('GET /api/health returns version + status + database connectivity', async ({ request }) => {
  const r = await request.get('/api/health');
  expect(r.status()).toBe(200);
  const body = await r.json();
  expect(body).toHaveProperty('version');
  expect(body).toHaveProperty('status');
  expect(body).toHaveProperty('database');
  expect(body.database).toHaveProperty('connected');
});

test('GET /api/version returns a semver-shaped version', async ({ request }) => {
  const r = await request.get('/api/version');
  expect(r.status()).toBe(200);
  const body = await r.json();
  expect(body.version).toMatch(/^\d+\.\d+\.\d+$/);
});

test('GET /api/config returns a config envelope with dashboards array', async ({ request }) => {
  const r = await request.get('/api/config');
  expect(r.status()).toBe(200);
  const body = await r.json();
  expect(body).toHaveProperty('dashboards');
  expect(Array.isArray(body.dashboards)).toBeTruthy();
});

test('GET /api/auth/check reports authenticated user', async ({ request }) => {
  const r = await request.get('/api/auth/check');
  expect(r.status()).toBe(200);
  const body = await r.json();
  expect(body).toHaveProperty('authenticated');
  expect(body.authenticated).toBeTruthy();
});

test('GET /api/settings returns the keyed settings list', async ({ request }) => {
  const r = await request.get('/api/settings');
  expect(r.status()).toBe(200);
  const body = await r.json();
  expect(body).toHaveProperty('settings');
  expect(Array.isArray(body.settings)).toBeTruthy();
  // Must include server.port — it's the bootstrap key
  expect(body.settings.find((s: { key: string }) => s.key === 'server.port')).toBeDefined();
});

test('GET /api/backups returns a list with name+size+createdAt', async ({ request }) => {
  const r = await request.get('/api/backups');
  expect(r.status()).toBe(200);
  const body = await r.json();
  expect(body).toHaveProperty('backups');
  // First-run server has at least the startup backup
  expect(body.backups.length).toBeGreaterThan(0);
  const first = body.backups[0];
  expect(first).toHaveProperty('name');
  expect(first).toHaveProperty('size');
  expect(first).toHaveProperty('createdAt');
});

test('GET /api/logs returns records plus what is missing (start, dropped, capacity, level)', async ({ request }) => {
  const r = await request.get('/api/logs?limit=100&level=debug');
  expect(r.status()).toBe(200);
  expect(r.headers()['cache-control']).toBe('no-store');
  const body = await r.json();
  for (const k of ['startedAt', 'fetchedAt', 'capacity', 'dropped', 'buffered', 'matching', 'level', 'records']) {
    expect(body, k).toHaveProperty(k);
  }
  expect(body.capacity).toBe(2000);
  expect(Array.isArray(body.records)).toBeTruthy();
  // A running server has logged at least its own startup.
  expect(body.records.length).toBeGreaterThan(0);
  const rec = body.records[0];
  for (const k of ['time', 'level', 'message', 'attrs']) expect(rec, k).toHaveProperty(k);
  expect((await request.get('/api/logs?level=loud')).status()).toBe(400);
});

test('GET /api/discovery/scan returns the latest scan, null when none has been run', async ({ request }) => {
  const r = await request.get('/api/discovery/scan');
  expect(r.status()).toBe(200);
  const body = await r.json();
  expect(body).toHaveProperty('scan');
  if (body.scan !== null) {
    expect(Array.isArray(body.scan.results)).toBeTruthy();
    expect(body.scan.startedAt).toMatch(/Z$/);
  }
});

test('GET /api/discovery/detectors returns the bundled detector list with category+ports+signatures', async ({ request }) => {
  const r = await request.get('/api/discovery/detectors');
  expect(r.status()).toBe(200);
  const body = await r.json();
  expect(body).toHaveProperty('detectors');
  expect(body.detectors.length).toBeGreaterThan(0);
  // The detector shape (wire.ts ListedDetector): where one came from is `builtIn` (HOPS's own or yours),
  // its signatures are `rules`; the pictures the rows' icons point at come beside the list.
  expect(Array.isArray(body.icons)).toBeTruthy();
  const first = body.detectors[0];
  expect(first).toHaveProperty('id');
  expect(first).toHaveProperty('ref');
  expect(first).toHaveProperty('category');
  expect(Array.isArray(first.ports)).toBeTruthy();
  expect(typeof first.builtIn).toBe('boolean');
  expect(typeof first.rules).toBe('object');
  expect(body.detectors.some((d: { builtIn: boolean }) => d.builtIn)).toBeTruthy();
});

test('GET /api/icons returns the one icon list with each row\'s pointer, name and built-in mark', async ({ request }) => {
  const r = await request.get('/api/icons');
  expect(r.status()).toBe(200);
  const body = await r.json();
  // The one list (rework 3.4): a page of rows with the total. The frontend depends on the per-row shape;
  // a regression dropping any of these keys would break the icon picker (the pointer it saves, the
  // name it shows, the Built-in mark).
  expect(Array.isArray(body.rows)).toBeTruthy();
  expect(body.rows.length).toBeGreaterThan(0);
  expect(body.total).toBeGreaterThanOrEqual(body.rows.length);
  const first = body.rows[0];
  expect(first).toHaveProperty('entry.ref');
  expect(first).toHaveProperty('name');
  expect(first).toHaveProperty('builtIn');
});

test('GET /api/backgrounds returns presets', async ({ request }) => {
  const r = await request.get('/api/backgrounds');
  expect(r.status()).toBe(200);
  const body = await r.json();
  // Either backgrounds: [] OR a categorised shape — at minimum the request must succeed
  expect(body).toBeDefined();
});
