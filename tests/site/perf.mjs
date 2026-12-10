// Perf budget under CPU throttling (6x slowdown, like a weak laptop). Fails the build on a breach.
// Budgets are deliberately loose now; tighten them as the site settles.
import { chromium } from "@playwright/test";

const url = process.env.SITE_URL || "http://127.0.0.1:4173/";
const budget = { lcpMs: 2500, cls: 0.1, longTaskTotalMs: 600, worstFrameMs: 100, transferKB: 1500, jsKB: 200 };

const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
const page = await ctx.newPage();
const cdp = await ctx.newCDPSession(page);
await cdp.send("Emulation.setCPUThrottlingRate", { rate: 6 });
await page.addInitScript(() => {
  window.__m = { lcp: 0, cls: 0, long: 0 };
  new PerformanceObserver((l) => { for (const e of l.getEntries()) window.__m.lcp = e.startTime; }).observe({ type: "largest-contentful-paint", buffered: true });
  new PerformanceObserver((l) => { for (const e of l.getEntries()) if (!e.hadRecentInput) window.__m.cls += e.value; }).observe({ type: "layout-shift", buffered: true });
  new PerformanceObserver((l) => { for (const e of l.getEntries()) window.__m.long += Math.max(0, e.duration - 50); }).observe({ type: "longtask", buffered: true });
});
let bytes = 0, js = 0;
page.on("response", async (r) => {
  const len = Number((await r.headers())["content-length"] || 0) || (await r.body().catch(() => Buffer.alloc(0))).length;
  bytes += len;
  if ((r.headers()["content-type"] || "").includes("javascript")) js += len;
});
await page.goto(url, { waitUntil: "networkidle" });
// Scroll the whole page at a steady pace and record the worst frame gap.
const worst = await page.evaluate(async () => {
  let worst = 0, last = performance.now();
  const h = document.documentElement.scrollHeight - innerHeight;
  const t0 = performance.now();
  await new Promise((done) => {
    const step = (now) => {
      worst = Math.max(worst, now - last); last = now;
      const p = Math.min(1, (now - t0) / 4000);
      scrollTo(0, h * p);
      p < 1 ? requestAnimationFrame(step) : done();
    };
    requestAnimationFrame(step);
  });
  return worst;
});
const m = await page.evaluate(() => window.__m);
const got = { lcpMs: Math.round(m.lcp), cls: +m.cls.toFixed(3), longTaskTotalMs: Math.round(m.long), worstFrameMs: Math.round(worst), transferKB: Math.round(bytes / 1024), jsKB: Math.round(js / 1024) };
await browser.close();
let bad = 0;
for (const k of Object.keys(budget)) {
  const ok = got[k] <= budget[k];
  if (!ok) bad++;
  console.log(`${ok ? "PASS" : "FAIL"} ${k}: ${got[k]} (budget ${budget[k]})`);
}
process.exit(bad ? 1 : 0);
