const {chromium} = require("playwright");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const [base, input, reference] = process.argv.slice(2);
(async function () {
  const browser = await chromium.launch({headless:true, executablePath:process.env.AF_STUDIO_BROWSER});
  try {
    for (const [name, width, height] of [["desktop",1440,940],["mobile",390,844]]) {
      const page = await browser.newPage({
        viewport:{width,height},locale:"zh-CN",isMobile:width < 700,hasTouch:width < 700,
      });
      page.setDefaultTimeout(9000);
      const errors = [];
      page.on("pageerror",e => errors.push(e.message));
      const by = s => page.locator(s);
      const shot = async label => {
        const dims = await page.evaluate(()=>[document.documentElement.clientWidth,document.documentElement.scrollWidth]);
        assert.equal(dims[0],dims[1],label+" horizontal overflow");
        if (process.env.AF_STUDIO_SHOTS) {
          await page.screenshot({path:path.join(process.env.AF_STUDIO_SHOTS,"studio-"+name+"-"+label+".png"),fullPage:true});
        }
      };
      await page.goto(base,{waitUntil:"networkidle"});
      await shot("create");
      assert(await by("#produce").isDisabled());
      await by("#choose").click();
      await by("#library .empty").waitFor();
      await by("#library button").click();
      await by("#learn").waitFor();
      await shot("learn");
      await by("#reference").setInputFiles(reference);
      await by("#ref-title").fill("山野纪行 · 纪实短片");
      await by("#start").click();
      await by("#current .status.good").waitFor();
      assert(await by("#produce").isDisabled());
      await by("#choose").click();
      await page.reload({waitUntil:"networkidle"});
      await by("#library .portrait .primary").waitFor();
      assert.match(await by("#library .style-information").innerText(), /口播配图.*深底高对比/s);
      await by("#library .portrait .quiet").click();
      const provenance=await by("#detail-body .style-information").innerText();
      assert.match(provenance, /直接切换（安全默认）/);
      assert.match(provenance, /尚未确认：转场、声音风格/);
      await by("#detail [data-close]").click();
      await shot("ready");
      await by("#library .portrait .primary").click();
      await by("#raw").setInputFiles(input);
      await by("#player").waitFor();
      await by("#name").fill("我的第一段口播");
      assert(await by("#produce").isEnabled());
      await by("#produce").click();
      await by("#detail-body video").waitFor();
      await by("#detail-body .status.good").waitFor();
      await shot("delivery");
      const [download] = await Promise.all([page.waitForEvent("download"), by("#detail-body a").click()]);
      assert.deepEqual(fs.readFileSync(await download.path()), fs.readFileSync(input));
      await by("#detail [data-close]").click();
      await page.reload({waitUntil:"networkidle"});
      await by("#films .item").waitFor();
      await by("#films .item button").click();
      await by("#detail-body a").waitFor();
      assert.deepEqual(errors,[]);
      console.log(name+": browser learn, pinned library, render, download and reopen passed");
      await page.close();
    }
  } finally { await browser.close(); }
})().catch(e=>{console.error(e);process.exitCode=1;});
