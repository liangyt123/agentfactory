import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import http from 'node:http';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { chromium } from 'playwright';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const output = process.env.GAMECHECK_OUTPUT;
if (!output) throw new Error('GAMECHECK_OUTPUT is required');
const types = { '.html': 'text/html', '.js': 'text/javascript', '.mjs': 'text/javascript', '.css': 'text/css', '.png': 'image/png', '.webp': 'image/webp', '.jpg': 'image/jpeg', '.svg': 'image/svg+xml', '.json': 'application/json' };
const server = http.createServer(async (req, res) => {
  const name = decodeURIComponent(new URL(req.url, 'http://localhost').pathname);
  const file = path.resolve(root, name === '/' ? 'index.html' : '.' + name);
  if (!file.startsWith(root + path.sep)) { res.writeHead(403).end(); return; }
  try { const body = await fs.readFile(file); res.writeHead(200, { 'content-type': types[path.extname(file)] || 'application/octet-stream' }).end(body); }
  catch { res.writeHead(404).end(); }
});
const port = await new Promise(resolve => server.listen(0, '127.0.0.1', () => resolve(server.address().port)));
let browser;
try {
  browser = await chromium.launch({ headless: true, ...(process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH ? { executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH } : {}) });
  for (const [name, viewport] of [['desktop', { width: 1440, height: 810 }], ['mobile', { width: 390, height: 844 }]]) {
    const page = await browser.newPage({ viewport });
    try {
      const errors = [];
      page.setDefaultTimeout(8000);
      page.on('pageerror', error => console.error('page error:', error.message));
      page.on('response', response => { if (response.status() >= 400) console.error('HTTP', response.status(), response.url()); });
      page.on('pageerror', error => errors.push(error.message));
      await page.goto(`http://127.0.0.1:${port}/`);
      await page.getByRole('button', { name: '开始游戏' }).waitFor({ state: 'visible' });
      await page.waitForFunction(() => !document.querySelector('#newGameBtn').disabled);
      await page.evaluate(() => document.fonts.ready);
      for (const [stage, action] of [
        ['title', async () => {}],
        ['characters', async () => page.getByRole('button', { name: '开始游戏' }).click()],
        ['root', async () => { await page.locator('[data-hero="qingyi"]').click(); await page.getByRole('button', { name: /下一步：灵根/ }).click(); }],
        ['hud', async () => { await page.locator('[data-root="water"]').click(); await page.getByRole('button', { name: /踏入青岚谷/ }).click(); await page.locator('#heroName').waitFor({ state: 'visible' }); }],
      ]) {
        await action();
        await page.evaluate(async () => {
          await document.fonts.ready;
          await Promise.all(Array.from(document.images, image => image.decode().catch(() => {})));
          await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
        });
        await page.screenshot({ path: path.join(output, `${name}-${stage}.png`) });
        const dimensions = await page.evaluate(() => ({ width: document.documentElement.scrollWidth, height: document.documentElement.scrollHeight, innerWidth, innerHeight }));
        assert.ok(dimensions.width <= dimensions.innerWidth && dimensions.height <= dimensions.innerHeight, `${name} ${stage} overflows viewport: ${JSON.stringify(dimensions)}`);
      }
      assert.deepEqual(errors, []);
    } finally { await page.close(); }
  }
  console.log('Viewport overflow and browser errors checked; screenshots require visual review.');
} finally {
  await browser?.close();
  await new Promise(resolve => server.close(resolve));
}
