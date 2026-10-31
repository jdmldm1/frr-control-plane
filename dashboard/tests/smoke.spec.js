import { test, expect } from '@playwright/test';

test('per-node dashboard renders every view from live data', async ({ page }) => {
  const errors = [];
  page.on('pageerror', (e) => errors.push(String(e)));
  page.on('console', (m) => m.type() === 'error' && errors.push(m.text()));

  await page.goto('/#graph');
  await expect(page.locator('h1')).toContainText('frr-nyc');
  await expect(page.locator('.conn')).toHaveText('live');
  await expect(page.locator('.graph canvas').first()).toBeVisible();

  // Map: Leaflet loads lazily and draws a marker per router.
  await page.click('nav button:has-text("map")');
  await expect(page.locator('.leaflet-container')).toBeVisible();
  await expect(page.locator('path.leaflet-interactive').first()).toBeVisible();

  // Reachability from this node to the 4 other simulated routers.
  await page.click('nav button:has-text("reachability")');
  await expect(page.locator('.wrap tbody tr')).toHaveCount(4);
  await expect(page.locator('.wrap tbody .pill.yes').first()).toBeVisible();

  // Links table, then a link's detail panel.
  await page.click('nav button:has-text("links")');
  const row = page.locator('tbody tr', { hasText: 'frr-nyc → frr-chi' }).first();
  await row.click();
  await expect(page.locator('aside h3', { hasText: 'frr-nyc → frr-chi' })).toBeVisible();
  await expect(page.locator('aside')).toContainText('measured here');

  // Fault injection through the simulator shows up as a degraded link and an event.
  await page.click('aside button:has-text("+100 ms")');
  await expect(row).toContainText('degraded', { timeout: 15_000 });
  await page.click('nav button:has-text("events")');
  await expect(page.locator('tbody')).toContainText('one-way latency', { timeout: 15_000 });

  // Shortest path from this node.
  await page.selectOption('aside select >> nth=1', 'frr-sea');
  await expect(page.locator('aside')).toContainText('total');

  expect(errors).toEqual([]);
});

test('incidents, config history, traceroute and replay', async ({ page, request }) => {
  const errors = [];
  page.on('pageerror', (e) => errors.push(String(e)));

  // A config change in the simulator (OSPF cost) and a short link failure.
  await request.post('/api/v1/sim/fault', { data: { a: 'frr-nyc', b: 'frr-chi', kind: 'cost', value: 50 } });
  await request.post('/api/v1/sim/fault', { data: { a: 'frr-nyc', b: 'frr-dal', kind: 'down', for: '6s' } });

  await page.goto('/#incidents');
  await expect(page.locator('article', { hasText: 'Config change on frr-nyc' })).toBeVisible({ timeout: 15_000 });
  await expect(page.locator('article', { hasText: 'interface' }).first()).toContainText('route change', { timeout: 15_000 });
  await expect(page.locator('header .inc')).toContainText('open incident');

  await page.click('nav button:has-text("config")');
  await expect(page.locator('.l.del')).toContainText('ip ospf cost 10');
  await expect(page.locator('.l.add')).toContainText('ip ospf cost 50');

  // Traceroute (simulated in -simulate mode) toward a remote router.
  await page.click('nav button:has-text("graph")');
  await page.selectOption('aside select >> nth=1', 'frr-sea');
  await page.click('aside button:has-text("trace actual path")');
  await expect(page.locator('aside .trace')).toContainText('frr-sea', { timeout: 15_000 });

  // Replay from the incident card: the replay bar appears, and back to live.
  await page.click('nav button:has-text("incidents")');
  await page.locator('article button:has-text("replay")').first().click();
  await expect(page.locator('.bar input[type=range]')).toBeVisible({ timeout: 10_000 });
  await expect(page.locator('header .replaying')).toHaveText('REPLAY');
  await page.click('button:has-text("back to live")');
  await expect(page.locator('header .replaying')).toHaveCount(0);

  expect(errors).toEqual([]);
});
