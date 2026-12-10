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

// The page asks GitHub for the star count; answer it here so a rate-limited CI runner doesn't log an error.
test.beforeEach(async ({ page }) => {
  await page.route(/api\.github\.com/, (route) => route.fulfill({ status: 200, contentType: "application/json", body: '{"stargazers_count":0}' }));
});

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
  await page.fill("#f-email", "not-an-email");
  await page.click("#contact form[data-waitlist] button[type=submit]");
  await page.waitForTimeout(300);
  expect(hits).toHaveLength(0);
});

test("waitlist: an empty submit shows one error under the field, nothing else, and nothing is sent", async ({ page }) => {
  const hits = await mockEndpoint(page);
  for (const path of ["/", "/report.html"]) {
    await page.goto(path);
    for (const input of ["#j-email", "#f-email"]) {
      const form = page.locator(`form:has(${input})`);
      await form.locator("button[type=submit]").click();
      await expect(form.locator(".field__error:visible")).toHaveCount(1);
      await expect(form.locator("[data-form-status]")).toHaveText("");
      await expect(form.getByRole("button", { name: /^Join/ })).toBeVisible();
    }
  }
  expect(hits).toHaveLength(0);
});

for (const [path, input] of [["/", "#f-email"], ["/", "#j-email"], ["/report.html", "#f-email"], ["/report.html", "#j-email"]]) {
  test(`waitlist: ${path} ${input} posts a marked signup and shows the confirm line (mocked endpoint)`, async ({ page }) => {
    const hits = await mockEndpoint(page);
    await page.goto(path);
    await page.fill(input, MARK);
    const form = page.locator(`form:has(${input})`);
    await form.locator("button[type=submit]").click();
    await expect.poll(() => hits.length).toBe(1);
    expect(hits[0]).toContain(encodeURIComponent(MARK));
    await expect(form.locator("[data-form-status]")).toContainText("Check your inbox");
  });
}

test("story: plays by itself in under 30 s, scrolling pushes it ahead, the email bar is there from the first screen", async ({ page }) => {
  await page.goto("/");
  await expect(page.locator(".joinbar")).toBeInViewport();
  await page.evaluate(() => window.__storyStart());
  await expect.poll(() => page.evaluate(() => window.__storyP()), { timeout: 30000 }).toBe(1);
  await expect(page.locator("[data-end] #h-email")).toBeInViewport();
});

test("story: a visitor who scrolls gets to the sign-up fast", async ({ page }) => {
  await page.goto("/");
  const t0 = Date.now();
  for (let i = 0; i < 14; i++) { await page.mouse.wheel(0, 90); await page.waitForTimeout(120); }
  await expect.poll(() => page.evaluate(() => window.__storyP()), { timeout: 15000 }).toBeGreaterThan(0.84);
  expect(Date.now() - t0).toBeLessThan(15000);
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
