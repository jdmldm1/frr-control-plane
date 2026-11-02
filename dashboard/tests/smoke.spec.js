import { test, expect } from '@playwright/test';

test('per-node dashboard renders every view from live data', async ({ page }) => {
  const errors = [];
  page.on('pageerror', (e) => errors.push(String(e)));
  page.on('console', (m) => m.type() === 'error' && errors.push(m.text()));

  await page.goto('/#graph');
  await expect(page.locator('.brand .badge')).toContainText('frr-nyc');
  await expect(page.locator('.conn')).toHaveText('live');
  await expect(page.locator('.graph canvas').first()).toBeVisible();

  await page.click('nav button:has-text("reachability")');
  await expect(page.locator('.wrap tbody tr')).toHaveCount(4);
  await expect(page.locator('.wrap tbody .pill.yes').first()).toBeVisible();

  await page.click('nav button:has-text("links")');
  const row = page.locator('tbody tr', { hasText: 'frr-nyc → 10.255.0.2' }).first();
  await row.click();
  await expect(page.locator('aside.detail h3', { hasText: 'frr-nyc → 10.255.0.2' })).toBeVisible();
  await expect(page.locator('aside.detail')).toContainText('measured here');

  await page.click('aside.detail button:has-text("+100 ms")');
  await expect(row).toContainText('degraded', { timeout: 15_000 });
  await page.click('nav button:has-text("events")');
  await expect(page.locator('tbody')).toContainText('one-way latency', { timeout: 15_000 });

  await page.selectOption('aside.detail select >> nth=1', '10.255.0.5');
  await expect(page.locator('aside.detail')).toContainText('total');

  expect(errors).toEqual([]);
});

test('incidents, config history, traceroute and replay', async ({ page, request }) => {
  const errors = [];
  page.on('pageerror', (e) => errors.push(String(e)));

  await request.post('/api/v1/sim/fault', { data: { a: 'frr-nyc', b: 'frr-chi', kind: 'cost', value: 50 } });
  await request.post('/api/v1/sim/fault', { data: { a: 'frr-nyc', b: '10.255.0.3', kind: 'down', for: '6s' } });

  await page.goto('/#incidents');
  await expect(page.locator('article', { hasText: 'Config change on frr-nyc' })).toBeVisible({ timeout: 15_000 });
  await expect(page.locator('article', { hasText: 'interface' }).first()).toContainText('route change', { timeout: 15_000 });
  await expect(page.locator('header .inc')).toContainText('open');

  await page.click('nav button:has-text("config")');
  await expect(page.locator('.l.del')).toContainText('ip ospf cost 10');
  await expect(page.locator('.l.add')).toContainText('ip ospf cost 50');

  await page.click('nav button:has-text("graph")');
  await page.selectOption('aside.detail select >> nth=1', '10.255.0.5');
  await page.click('aside.detail button:has-text("trace actual path")');
  await expect(page.locator('aside .trace')).toContainText('10.255.0.5', { timeout: 15_000 });

  await page.click('nav button:has-text("incidents")');
  await page.locator('article button:has-text("replay")').first().click();
  await expect(page.locator('.bar input[type=range]')).toBeVisible({ timeout: 10_000 });
  await expect(page.locator('header .replaying')).toHaveText('REPLAY');
  await page.click('button:has-text("back to live")');
  await expect(page.locator('header .replaying')).toHaveCount(0);

  expect(errors).toEqual([]);
});

test('route explorer, search, shortcuts, compare and what changed', async ({ page, request }) => {
  const errors = [];
  page.on('pageerror', (e) => errors.push(String(e)));

  await page.goto('/#graph');
  await expect(page.locator('.brand .badge')).toContainText('frr-nyc');

  await page.keyboard.press('?');
  await expect(page.getByRole('dialog', { name: 'keyboard shortcuts' })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog')).toHaveCount(0);

  await page.keyboard.press('g');
  await page.keyboard.press('i');
  await expect(page.locator('nav button.active')).toContainText('incidents');

  await page.keyboard.press('/');
  await page.getByPlaceholder('search routers').fill('10.255.0.2');
  await expect(page.locator('.box .group').first()).toBeVisible();
  await page.getByRole('button', { name: /explore route for 10.255.0.2/ }).click();
  await expect(page.locator('nav button.active')).toContainText('routes');
  await expect(page.locator('.wrap h3')).toHaveText('10.255.0.2/32');
  await expect(page.locator('article.won')).toContainText('ospf');
  await expect(page.locator('article.won .verdict')).toContainText(/best|only/);

  await request.post('/api/v1/sim/fault', { data: { a: 'frr-nyc', b: 'frr-chi', kind: 'cost', value: 70 } });
  await page.keyboard.press('g');
  await page.keyboard.press('l');
  await page.locator('tbody tr', { hasText: 'frr-nyc → 10.255.0.2' }).first().click();
  await expect(page.locator('aside.detail')).toContainText('What changed');
  await expect(page.locator('aside.detail details').first()).toContainText('config v', { timeout: 15_000 });

  await page.keyboard.press('g');
  await page.keyboard.press('d');
  await expect(page.locator('h4', { hasText: 'Routers' })).toBeVisible({ timeout: 15_000 });
  await expect(page.locator('h4', { hasText: 'Links' })).toBeVisible();
  await expect(page.locator('.wrap p.muted')).toContainText('links');

  expect(errors).toEqual([]);
});

test.describe('phone', () => {
  test.use({ viewport: { width: 390, height: 800 }, hasTouch: true });

  test('menu drawer, no sideways scroll, details sheet', async ({ page }) => {
    await page.goto('/#graph');
    await expect(page.locator('.brand .badge')).toContainText('frr-nyc');
    await expect(page.locator('aside.side')).not.toBeInViewport();

    await page.getByLabel('menu', { exact: true }).click();
    await expect(page.locator('aside.side')).toBeInViewport();
    await page.click('nav button:has-text("links")');
    await expect(page.locator('aside.side')).not.toBeInViewport();
    await expect(page.locator('tbody tr').first()).toBeVisible();

    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
    expect(overflow).toBeLessThanOrEqual(0);

    await page.locator('tbody tr').first().click();
    await expect(page.locator('aside.detail')).toBeInViewport();
    await page.getByLabel('close details').click();
    await expect(page.locator('aside.detail')).not.toBeInViewport();
  });
});
