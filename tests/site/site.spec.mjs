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

for (const path of ["/", "/report.html", "/privacy.html"]) {
test(`${path}: loads clean`, async ({ page }) => {
    const errors = [];
    const failed = [];
    page.on("console", (m) => m.type() === "error" && errors.push(m.text()));
    page.on("pageerror", (e) => errors.push(String(e)));
    // the browser cancels film range requests it no longer needs while it streams; that is not a failure
    page.on("requestfailed", (r) => !(/\.(mp4|webm)$/.test(r.url()) && /ABORTED/.test(r.failure()?.errorText || "")) && failed.push(r.url()));
    page.on("response", (r) => r.status() >= 400 && failed.push(`${r.status()} ${r.url()}`));
    // the film keeps streaming, so the network never goes idle: wait for load, then give scripts time to run
    await page.goto(path, { waitUntil: "load" });
    await page.waitForTimeout(2500);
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
      // the bar stays away while the desktop film is on screen, so read past it first
      if (input === "#j-email" && path === "/") await page.locator("#check").scrollIntoViewIfNeeded();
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
    if (input === "#j-email" && path === "/") await page.locator("#check").scrollIntoViewIfNeeded();
    await page.fill(input, MARK);
    const form = page.locator(`form:has(${input})`);
    await form.locator("button[type=submit]").click();
    await expect.poll(() => hits.length).toBe(1);
    expect(hits[0]).toContain(encodeURIComponent(MARK));
    await expect(form.locator("[data-form-status]")).toContainText("Check your inbox");
  });
}

test("film: on desktop the first screen keeps the headline and email field until the visitor scrolls, then the film plays", async ({ page }) => {
  await page.goto("/");
  await expect(page.locator("#h-email")).toBeVisible();
  await expect(page.locator("#h-email")).toBeInViewport();
  await expect(page.locator("[data-film]")).toHaveAttribute("data-mode", "scrub");
  // no autoplay: after 5 s the first screen is unchanged
  await page.waitForTimeout(5000);
  await expect(page.locator("#hero-h")).toBeInViewport();
  await expect(page.locator("[data-film]")).toHaveClass(/is-intro/);
  expect(await page.evaluate(() => window.__filmT)).toBeLessThan(0.5);
  await page.mouse.wheel(0, 200);
  await expect.poll(() => page.evaluate(() => window.__filmT), { timeout: 10000 }).toBeGreaterThan(2);
  // the hero form waits for the end card, so keyboard users don't tab into an invisible form
  expect(await page.locator(".film__join").evaluate((f) => f.inert)).toBe(true);
});

test("film: scrolling moves it along faster than real time", async ({ page }) => {
  await page.goto("/");
  await page.mouse.wheel(0, 60);
  await expect.poll(() => page.evaluate(() => window.__filmT), { timeout: 10000 }).toBeGreaterThan(0.5);
  const t0 = await page.evaluate(() => window.__filmT);
  const w0 = Date.now();
  for (let i = 0; i < 12; i++) { await page.mouse.wheel(0, 120); await page.waitForTimeout(100); }
  await page.waitForTimeout(1500);
  const moved = (await page.evaluate(() => window.__filmT)) - t0;
  const wall = (Date.now() - w0) / 1000;
  expect(moved).toBeGreaterThan(wall * 1.5);
});

test("film: the end card puts the real form on the film's own button, and it signs up (mocked endpoint)", async ({ page }) => {
  const hits = await mockEndpoint(page);
  await page.goto("/");
  // scroll begins the film; then jump near its end card
  await page.mouse.wheel(0, 200);
  await expect.poll(() => page.evaluate(() => window.__filmT), { timeout: 10000 }).toBeGreaterThan(0.2);
  await page.evaluate(() => { const v = document.querySelector("[data-video]"); v.currentTime = 26; v.play(); });
  await expect(page.locator("[data-film]")).toHaveClass(/is-cta/, { timeout: 8000 });
  await expect(page.locator("#h-email")).toBeVisible();
  // the bottom bar steps aside so there is one form on screen
  await expect(page.locator(".joinbar")).toHaveClass(/off/);
  await page.fill("#h-email", MARK);
  await page.locator(".film__join button[type=submit]").click();
  await expect.poll(() => hits.length).toBe(1);
  await expect(page.locator(".film__join [data-form-status]")).toContainText("Check your inbox");
});

test("film: phones get the 4:5 cut inline with the form under it", async ({ browser }) => {
  const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true });
  const page = await ctx.newPage();
  await page.goto("/");
  await expect(page.locator("[data-film]")).toHaveAttribute("data-mode", "inline");
  await expect.poll(() => page.evaluate(() => document.querySelector("[data-video]").currentSrc), { timeout: 10000 }).toMatch(/boottop-45\.(webm|mp4)$/);
  await expect.poll(() => page.evaluate(() => window.__filmT), { timeout: 10000 }).toBeGreaterThan(1);
  await page.locator("#h-email").scrollIntoViewIfNeeded();
  await expect(page.locator("#h-email")).toBeInViewport();
  await ctx.close();
});

test("film: on phones the film's own end-card button is real and takes you to the email field", async ({ browser }) => {
  const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true });
  const page = await ctx.newPage();
  await page.goto("/");
  await expect.poll(() => page.evaluate(() => window.__filmT), { timeout: 10000 }).toBeGreaterThan(0.5);
  await page.evaluate(() => { const v = document.querySelector("[data-video]"); v.currentTime = 29.3; v.play(); });
  await expect(page.locator("[data-film]")).toHaveClass(/is-cta/, { timeout: 8000 });
  const pill = page.locator("[data-pill]");
  await expect(pill).toBeVisible();
  // the hit area sits on the film's lower half, inside the picture
  const [pb, vb] = [await pill.boundingBox(), await page.locator("[data-video]").boundingBox()];
  expect(pb.y).toBeGreaterThan(vb.y + vb.height * 0.5);
  expect(pb.y + pb.height).toBeLessThan(vb.y + vb.height);
  await pill.tap();
  await expect(page.locator("#h-email")).toBeFocused();
  await ctx.close();
});

test("film: reduced motion does not autoplay and keeps the native controls", async ({ browser }) => {
  const ctx = await browser.newContext({ reducedMotion: "reduce" });
  const page = await ctx.newPage();
  await page.goto("/");
  await page.waitForTimeout(1500);
  const v = await page.evaluate(() => { const v = document.querySelector("[data-video]"); return { paused: v.paused, controls: v.controls, t: v.currentTime }; });
  expect(v).toEqual({ paused: true, controls: true, t: 0 });
  await expect(page.locator("#h-email")).toBeVisible();
  await ctx.close();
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
    // The film frame is checked by its own tests; its poster decode varies run to run, so it is masked here.
    await expect(page).toHaveScreenshot(`home-${name}.png`, { mask: [page.locator(".film__frame video")] });
    await ctx.close();
  });
}

test("free check offers the signed Windows build", async ({ page }) => {
  await page.goto("/");
  const dl = page.locator(".check__dl a.btn");
  await expect(dl).toHaveText("Download for Windows");
  await expect(dl).toHaveAttribute("href", /^https:\/\/github\.com\/NatikChhabra\/boottop\/releases\/download\/v\d+\.\d+\.\d+\/boottop_\d+\.\d+\.\d+_windows_amd64\.zip$/);
});
