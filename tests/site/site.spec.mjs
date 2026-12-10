import { test, expect } from "@playwright/test";

// The real endpoint is never called: every test that submits the form answers it from a mock,
// so the real waitlist sheet cannot get test rows.
const MARK = "e2e-test@boottop-test.invalid";

async function mockEndpoint(page) {
  const hits = [];
  await page.route(/script\.google(usercontent)?\.com/, (route) => {
    hits.push(route.request().postData());
    route.fulfill({ status: 200, body: "ok" });
  });
  return hits;
}

for (const path of ["/", "/report.html"]) {
  test(`${path}: loads clean`, async ({ page }) => {
    const errors = [];
    const failed = [];
    page.on("console", (m) => m.type() === "error" && errors.push(m.text()));
    page.on("pageerror", (e) => errors.push(String(e)));
    page.on("requestfailed", (r) => failed.push(r.url()));
    page.on("response", (r) => r.status() >= 400 && failed.push(`${r.status()} ${r.url()}`));
    await page.goto(path, { waitUntil: "networkidle" });
    await expect(page).toHaveTitle(/boottop/i);
    await expect(page.locator("h1")).toHaveCount(1);
    expect(errors, errors.join("\n")).toEqual([]);
    expect(failed, failed.join("\n")).toEqual([]);
  });

  test(`${path}: no horizontal scroll on a phone`, async ({ browser }) => {
    const ctx = await browser.newContext({ viewport: { width: 375, height: 800 } });
    const page = await ctx.newPage();
    await page.goto(path);
    const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(over).toBeLessThanOrEqual(0);
    await ctx.close();
  });
}

test("every internal link and anchor resolves", async ({ page, request }) => {
  for (const start of ["/", "/report.html"]) {
    await page.goto(start);
    const links = await page.$$eval("a[href]", (as) => as.map((a) => a.getAttribute("href")));
    for (const href of new Set(links)) {
      if (href.startsWith("mailto:")) { expect(href).toMatch(/^mailto:[^@\s]+@[^@\s]+$/); continue; }
      if (/^https?:/.test(href)) { expect(href).toMatch(/^https:\/\//); continue; }
      if (href.startsWith("#")) {
        if (href.length > 1) await expect(page.locator(href), `${start} ${href}`).toHaveCount(1);
        continue;
      }
      const res = await request.get(new URL(href, page.url()).toString());
      expect(res.status(), `${start} -> ${href}`).toBe(200);
    }
  }
});

test("waitlist: bad email is blocked, nothing is sent", async ({ page }) => {
  const hits = await mockEndpoint(page);
  await page.goto("/");
  await page.fill("#email", "not-an-email");
  await page.click("#join button[type=submit]");
  expect(hits).toHaveLength(0);
});

test("waitlist: a marked test signup shows the confirm message (mocked endpoint)", async ({ page }) => {
  const hits = await mockEndpoint(page);
  await page.goto("/");
  await page.fill("#email", MARK);
  await page.click("#join button[type=submit]");
  const done = page.locator(".form-done, .form-note[data-state=error]");
  await expect(done.first()).toBeVisible();
  // With no endpoint set the form says it is not connected; with one it must have posted the marked email.
  if (hits.length) {
    expect(hits[0]).toContain(encodeURIComponent(MARK).replace(/%40/g, "%40"));
    await expect(page.locator(".form-done")).toContainText("Check your inbox");
  } else {
    await expect(page.locator(".form-note[data-state=error]")).toContainText("isn't connected");
  }
});

test("calculator updates with inputs", async ({ page }) => {
  await page.goto("/");
  await page.fill("#boxes", "10");
  const a = await page.locator('[data-r="2029"]').textContent();
  await page.fill("#boxes", "20");
  const b = await page.locator('[data-r="2029"]').textContent();
  expect(Number(b.replace(/,/g, ""))).toBe(Number(a.replace(/,/g, "")) * 2);
});

test("copy rules: no em or en dashes in visible text", async ({ page }) => {
  for (const p of ["/", "/report.html"]) {
    await page.goto(p);
    const text = await page.locator("body").innerText();
    expect(text, p).not.toMatch(/[–—]/);
  }
});

for (const [name, vp] of [["desktop", { width: 1280, height: 800 }], ["phone", { width: 390, height: 844 }]]) {
  test(`visual: home above the fold, ${name}`, async ({ browser }) => {
    const ctx = await browser.newContext({ viewport: vp, reducedMotion: "reduce" });
    const page = await ctx.newPage();
    await page.goto("/", { waitUntil: "networkidle" });
    await page.evaluate(() => document.fonts.ready);
    await expect(page).toHaveScreenshot(`home-${name}.png`);
    await ctx.close();
  });
}
