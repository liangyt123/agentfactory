// Trusted verifier: no generated test code is imported by Node.
const http = require("node:http");
const fs = require("node:fs");
const { chromium } = require("playwright");

async function verify() {
  const input = JSON.parse(fs.readFileSync(0, "utf8"));
  const files = new Map(Object.entries(input.files).map(([name, base64]) => ["/" + name, Buffer.from(base64, "base64")]));
  const types = { ".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8", ".png": "image/png", ".json": "application/json" };
  const server = http.createServer((req, res) => {
    const name = req.url === "/" ? "/index.html" : req.url;
    if (req.method !== "GET" || !files.has(name)) {
      res.writeHead(404).end();
      return;
    }
    const extension = name.slice(name.lastIndexOf("."));
    res.writeHead(200, {
      "Content-Type": types[extension],
      "X-Content-Type-Options": "nosniff",
      "Content-Security-Policy": "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'; object-src 'none'; worker-src 'none'"
    });
    res.end(files.get(name));
  });
  let browser;
  try {
    await new Promise((resolve, reject) => { server.once("error", reject); server.listen(0, "127.0.0.1", resolve); });
    const origin = "http://127.0.0.1:" + server.address().port;
    browser = await chromium.launch({headless: true, chromiumSandbox: false, timeout: 20000});
    const results = [];
    for (const item of input.suite.cases) {
      const context = await browser.newContext({viewport: {width: 960, height: 576}, serviceWorkers: "block", acceptDownloads: false});
      const steps = [];
      let status = "passed";
      try {
        await context.route("**/*", route => {
          const u = new URL(route.request().url());
          return u.origin === origin && route.request().method() === "GET" ? route.continue() : route.abort();
        });
        const page = await context.newPage();
        page.setDefaultTimeout(2500);
        const errors = [];
        page.on("pageerror", () => errors.push("page error"));
        page.on("popup", popup => { errors.push("unexpected popup"); popup.close().catch(() => {}); });
        await page.goto(origin, {waitUntil: "domcontentloaded", timeout: 10000});
        for (let i = 0; i < item.steps.length; i++) {
          const step = item.steps[i];
          let observed = "";
          try {
            if (step.action === "press") {
              await page.keyboard.press(step.key);
            } else if (step.action === "hold") {
              await page.keyboard.down(step.key);
              try { await page.waitForTimeout(step.duration_ms); } finally { await page.keyboard.up(step.key); }
            } else if (step.action === "click") {
              await page.getByRole("button", {name: step.target, exact: true}).click();
            } else if (step.action === "expect_text") {
              const locator = page.locator("[data-af-observation=" + JSON.stringify(step.target) + "]");
              const until = Date.now() + 2500;
              let matched = false;
              do {
                if (await locator.count() === 1 && await locator.isVisible()) {
                  observed = (await locator.innerText({timeout: 500})).trim().slice(0, 512);
                  if (observed === step.equals) { matched = true; break; }
                }
                await page.waitForTimeout(50);
              } while (Date.now() < until);
              if (!matched) throw new Error("visible text assertion failed");
            } else {
              throw new Error("unknown verifier action");
            }
            steps.push({index: i, status: "passed", observed});
          } catch {
            steps.push({index: i, status: "failed", observed});
            status = "failed";
            break;
          }
        }
        if (errors.length) status = "failed";
      } catch {
        status = "failed";
      } finally {
        await context.close();
      }
      results.push({id: item.id, status, steps});
    }
    process.stdout.write(JSON.stringify({results}));
  } finally {
    if (browser) await browser.close();
    await new Promise(resolve => server.close(resolve));
  }
}

verify().catch(() => { process.stderr.write("trusted browser verifier failed\n"); process.exitCode = 1; });
