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
    const page = await browser.newPage({ viewport, hasTouch: name === 'mobile' });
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
      if (name === 'mobile') {
        const coverageResults=[];
        // Measure the union of visible HUD rectangles, not just page overflow.
        for (const [label, size, limit] of [
          ['small', {width:320,height:568}, .32],
          ['portrait', {width:390,height:844}, .32],
          ['landscape', {width:640,height:360}, .48],
        ]) {
          await page.setViewportSize(size);
          await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
          const coverage = await page.evaluate(() => {
            const selectors = ['.hud-character', '.hud-nav', '.side-panel', '.touch-controls', '.exploration-info-toggle'];
            const boxes = selectors.flatMap(selector => [...document.querySelectorAll(selector)])
              .filter(el => { const style=getComputedStyle(el); return style.display !== 'none' && style.visibility !== 'hidden' && Number(style.opacity)>0; })
              .map(el => el.getBoundingClientRect());
            let blocked=0, total=0;
            for(let y=0;y<40;y++)for(let x=0;x<40;x++){
              const px=(x+.5)*innerWidth/40,py=(y+.5)*innerHeight/40;total++;
              if(boxes.some(box=>px>=box.left&&px<box.right&&py>=box.top&&py<box.bottom))blocked++;
            }
            return blocked/total;
          });
          assert.equal(await page.locator('.touch-controls').isVisible(), true, `${label} must expose touch controls`);
          for(const button of await page.locator('.touch-controls button').all()) {
            const box=await button.boundingBox();
            assert.ok(box && box.x>=0 && box.y>=0 && box.x+box.width<=size.width && box.y+box.height<=size.height, `${label} touch control outside viewport`);
          }
          await page.screenshot({path:path.join(output,`mobile-${label}-hud.png`)});
          coverageResults.push({label, viewport:size, coveredFraction:coverage, limit});
          await fs.writeFile(path.join(output,'viewport-coverage.json'),JSON.stringify({method:'40x40 sample of union of visible HUD bounding rectangles; conservative estimate, not pixel-level occlusion',results:coverageResults},null,2)+'\n');
          assert.ok(coverage <= limit, `${label} HUD obscures ${(coverage*100).toFixed(1)}% of the screen (limit ${limit*100}%)`);
        }
        const toggle=page.locator('#explorationInfoToggle');
        assert.equal(await toggle.getAttribute('aria-expanded'),'false');
        await toggle.click();
        assert.equal(await page.locator('#explorationInfo').isVisible(),true,'map and quest panel must open');
        assert.equal(await toggle.getAttribute('aria-expanded'),'true');
        await page.locator('#journalOpen').click();
        assert.equal(await page.locator('#questJournal').isVisible(),true,'journal remains reachable');
        await page.locator('#questJournal').getByRole('button',{name:'关闭任务日志'}).click();
        await toggle.click();
        assert.equal(await page.locator('#explorationInfo').isVisible(),false,'map and quest panel must close');
      }
      assert.deepEqual(errors, []);
    } finally { await page.close(); }
  }
  console.log('Viewport overflow and browser errors checked; screenshots require visual review.');
} finally {
  await browser?.close();
  await new Promise(resolve => server.close(resolve));
}
