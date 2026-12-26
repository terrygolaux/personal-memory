'use strict';
const { test, expect } = require('./fixtures.cjs');

const background = page => page.evaluate(() => getComputedStyle(document.documentElement).backgroundColor);

test('le thème suit le système puis le choix mémorisé @mobile', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.goto('/graph/');
  const html = page.locator('html');
  const toggle = page.locator('#theme-toggle');
  await expect(html).toHaveAttribute('data-theme', 'dark');
  await expect(toggle).toHaveAccessibleName(/^Thème automatique/);
  const dark = await background(page);
  await page.emulateMedia({ colorScheme: 'light' });
  await expect(html).toHaveAttribute('data-theme', 'light');
  const light = await background(page);
  expect(light).not.toBe(dark);

  await toggle.click();
  await expect(toggle).toHaveAccessibleName(/^Thème clair/);
  await page.emulateMedia({ colorScheme: 'dark' });
  await expect(html).toHaveAttribute('data-theme', 'light');
  expect(await background(page)).toBe(light);

  await page.emulateMedia({ colorScheme: 'light' });
  await toggle.click();
  await page.reload();
  await expect(html).toHaveAttribute('data-theme', 'dark');
  await expect(toggle).toHaveAccessibleName(/^Thème sombre/);
  expect(await background(page)).toBe(dark);
});

test('l’en-tête tient sur un petit écran', async ({ page }) => {
  for (const [width, height] of [[320, 568], [360, 780], [390, 600], [560, 600], [700, 600], [701, 900], [901, 900], [768, 1024], [844, 390]]) {
    await page.setViewportSize({ width, height });
    await page.goto('/graph/?section=explorer');
    await expect(page.locator('#theme-toggle')).toBeVisible();
    const box = await page.evaluate(() => {
      const header = document.querySelector('.app-header');
      const parts = [...header.querySelectorAll('.wordmark, .app-navigation .button, #theme-toggle, #logout-form')].map(e => e.getBoundingClientRect()).filter(r => r.width);
      const overlap = parts.some((a, i) => parts.slice(i + 1).some(b => a.left < b.right - 1 && b.left < a.right - 1 && a.top < b.bottom - 1 && b.top < a.bottom - 1));
      return { overflow: header.scrollWidth - header.clientWidth, overlap, bottom: Math.max(...parts.map(r => r.bottom)) - header.getBoundingClientRect().bottom };
    });
    expect(box.overflow, `${width}×${height}`).toBeLessThanOrEqual(0);
    expect(box.overlap, `${width}×${height}`).toBe(false);
    expect(box.bottom, `${width}×${height}`).toBeLessThanOrEqual(1);
  }
});
