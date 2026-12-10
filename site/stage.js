// The Monday stage: one pinned screen that plays like a short film once it starts. 0 the outage, then a rewind of 30 days, the agent's
// steps on four machines (the camera passes along them), the same Monday replayed clean, then the headline and form.
const stage = document.querySelector('[data-stage]');
const reduce = matchMedia('(prefers-reduced-motion: reduce)');
const $ = (s, r = document) => r.querySelector(s);
const clamp = (v, a = 0, b = 1) => Math.min(b, Math.max(a, v));
const ease = (t) => t < .5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2;
const seg = (p, a, b) => ease(clamp((p - a) / (b - a)));
const mix = (a, b, t) => a + (b - a) * t;

if (stage) {
  const cam = $('[data-cam]', stage), win = $('.plane--browser', stage), ticket = $('[data-ticket]', stage);
  const machs = [...stage.querySelectorAll('.mach')], log = $('[data-log]', stage), what = $('[data-what]', stage);
  // each card's expiry date rolls forward like a mechanical counter once its renewal is checked
  stage.querySelectorAll('[data-odo]').forEach(o => {
    const [a, b] = o.dataset.odo.split('|'); let k = 0;
    o.setAttribute('aria-label', b); o.innerHTML = [...a].map((ch, n) => {
      if (ch === b[n] || !/\d/.test(ch)) return `<span class="odo__f" aria-hidden="true">${ch}</span>`;
      const seq = []; let d = +ch; do { seq.push(d); d = (d + 1) % 10; } while (d !== +b[n]); seq.push(+b[n]);
      return `<span class="odo__c" aria-hidden="true"><span class="odo__s" style="--n:${seq.length - 1};--d:${(k++) * 70}ms">${seq.map(x => `<span>${x}</span>`).join('')}</span></span>`;
    }).join('');
  });
  const clock = $('[data-clock]', stage), when = $('[data-when]', stage), cap = $('[data-cap]', stage), end = $('[data-end]', stage);
  const h1 = $('[data-h1]', stage), shade = $('.stage__shade', stage), clockBox = $('.stage__clock', stage), bar = document.querySelector('[data-joinbar]'), foot = document.querySelector('#contact');

  const LOG = [
    ['rds-gw01', 'key P-256 made in LocalMachine\\My, marked not exportable'],
    ['rds-gw01', 'ACME order 7f3a: issued by Let\'s Encrypt R12, valid 90 days'],
    ['rds-gw01', 'RD Gateway SSL certificate set, TSGateway service reloaded'],
    ['rds-gw01', '<b>live check 443, 3389: serving new cert, chain OK</b>'],
    ['iis-web02', 'key made in LocalMachine\\WebHosting'],
    ['iis-web02', 'issued, 3 names: intranet., hr., wiki.example.com'],
    ['iis-web02', 'bindings updated: 3 sites, SNI on'],
    ['iis-web02', '<em>live check wiki.example.com: old cert still served, rolled back in 2.1 s</em>'],
    ['iis-web02', '<b>binding fixed to SNI, retried: serving new cert</b>'],
    ['fw-edge', 'key made on the firewall'],
    ['fw-edge', 'DNS-01 challenge via the DNS API, no inbound port opened'],
    ['fw-edge', 'pushed through the OPNsense API, web GUI restarted'],
    ['fw-edge', '<b>live check 443: GUI serving new cert</b>'],
    ['erp-app', 'key made inside /opt/tomcat/conf/keystore.p12'],
    ['erp-app', 'issued by corp-issuing-CA-02'],
    ['erp-app', 'keystore swapped, Tomcat restarted (11 s)'],
    ['erp-app', '<b>live check 8443: serving new cert, chain complete</b>'],
  ];
  // which log lines belong to machine i, step j
  const lineOf = [[0, 1, 2, 3], [4, 5, 6, [7, 8]], [9, 10, 11, 12], [13, 14, 15, 16]];

  let geo = null, logHTML = '';
  const stepsOf = machs.map(m => [...m.querySelectorAll('li')]);
  // show only the leave rows that fit whole inside the browser
  const fitRows = () => {
    const body = win.querySelector('.win__body'), rows = [...win.querySelectorAll('.page-ok__rows li')];
    rows.forEach(li => { li.style.display = ''; });
    if (win.dataset.mode !== 'with') return;
    const inWin = (el) => { let y = 0; while (el && el !== win) { y += el.offsetTop; el = el.offsetParent; } return y; }; // layout px, ignores the camera
    const lim = inWin(body) + body.clientHeight - 12;
    rows.forEach(li => { if (inWin(li) + li.offsetHeight > lim) li.style.display = 'none'; });
  };
  const measure = () => {
    if (bar) stage.style.setProperty('--bar-h', bar.offsetHeight + 'px');
    const vw = innerWidth, phone = vw < 768;
    const mw = machs[0].offsetWidth, gap = mw + (phone ? 120 : 90);
    // fit the browser between the headline and the email bar, at any screen height
    const pin = stage.querySelector('.stage__pin'), body = win.querySelector('.win__body'), head = stage.querySelector('.stage__head');
    const cueEl = stage.querySelector('[data-cue]'), hd = h1.style.display; h1.style.display = ''; if (cueEl) cueEl.style.display = ''; if (what) what.style.display = '';
    const hb = head.getBoundingClientRect().bottom - pin.getBoundingClientRect().top;
    h1.style.display = hd; if (what) what.style.display = hd;
    const barH = bar ? bar.offsetHeight : 0, pad = phone ? 18 : 28, chrome = win.offsetHeight - body.offsetHeight;
    const bodyH = clamp(innerHeight - barH - hb - pad * 2 - chrome, phone ? 150 : 170, phone ? 420 : 400);
    body.style.height = bodyH + 'px';
    const winH = bodyH + chrome, winW = win.offsetWidth, camTop = hb + Math.max(pad, (innerHeight - barH - hb - winH) / 2) + winH / 2;
    cam.style.top = camTop + 'px';
    const tw = ticket.offsetWidth, th = ticket.offsetHeight;
    // the fleet: cards under the caption, the log under the cards, both above the email bar
    h1.style.display = 'none'; if (cueEl) cueEl.style.display = 'none';
    const capB = head.getBoundingClientRect().bottom - pin.getBoundingClientRect().top;
    h1.style.display = hd; if (cueEl) cueEl.style.display = hd;
    const mh = Math.max(...machs.map(m => m.offsetHeight)), lh = parseFloat(getComputedStyle(log).lineHeight) || 22;
    const lpad = 34, barTop = innerHeight - barH, tyF = phone ? 30 : -40;
    // place both in screen space, undoing the perspective (1500px, origin 42% down) and the 4 degree tilt
    const tz = phone ? 560 : 860, mz = -900, y0 = pin.offsetHeight * .42, sr = Math.sin(4 * Math.PI / 180);
    const sC = 1500 / (1500 - (mz + tz)), sL = 1500 / (1500 - (mz + 120 + tz));
    const unproject = (yScreen, sc, z) => y0 + (yScreen - y0) / sc - camTop - tyF + z * sr;
    const cardTop = capB + (phone ? Math.max(26, (barTop - capB - mh * sC) / 2 - 12) : 36); // phones have no log, so centre the cards
    const mY = unproject(cardTop + mh * sC / 2, sC, mz);
    const logTop = cardTop + mh * sC + (phone ? 16 : 22);
    const logN = Math.max(3, Math.min(6, Math.floor(((barTop - 16 - logTop) / sL - lpad) / lh)));
    const logH = logN * lh + lpad;
    log.style.height = logH + 'px';
    const logY = unproject(logTop + logH * sL / 2, sL, mz + 120);
    // the same Monday: the headline is gone, so the browser moves up and grows to show the whole leave list
    const bodyH2 = clamp(barTop - capB - pad * 2 - chrome, phone ? 150 : 170, phone ? 460 : 470), winH2 = bodyH2 + chrome;
    const dyW = capB + Math.max(pad, (barTop - capB - winH2) / 2) + winH2 / 2 - camTop;
    geo = { phone, gap, mw, mz, tz, logY, mY, logN, bodyH, bodyH2, dyW,
      tkX: phone ? 0 : winW / 2 - tw / 2 - 24, tkY: winH / 2 - th / 2 - (phone ? 30 : 18) };
    machs.forEach((m, i) => { m.dataset.x = (i - 1.5) * gap; });
    if (win.dataset.mode === 'with') body.style.height = bodyH2 + 'px';
    fitRows();
  };

  const place = (el, x, y, z, ry = 0, o = 1, s = 1) => {
    el.style.transform = `translate(-50%,-50%) translate3d(${x}px,${y}px,${z}px) rotateY(${ry}deg) scale(${s})`;
    el.style.opacity = o;
  };

  const mt = [0, 0, 0, 0], LEAD = 250, STEP = 190, WARN = 2300, HOLDS = [1300, 2300, 1300, 1200], HOLD1 = 2300, MONDAY = 2200;
  let failCap = false, last = -1, tInDone = false, t0 = performance.now(), ps = 0, pT = 0, tPrev = 0, looping = false, started = false, visible = true, monT = 0, endOn = false, holdTo = t0 + 4500, vBoost = 0, yPrev = scrollY;
  const cue = stage.querySelector('[data-cue]');
  // The story plays on its own clock (about 23 s). Scrolling inside the stage pushes it ahead: each scrolled pixel adds
  // eased speed that dies away, and the story never lags behind how far through the stage the visitor has scrolled.
  const SPEED = [[.10, 9], [.31, .065], [.70, .10], [.84, .10], [1.01, .13]];
  const speedAt = (x) => { for (const [lim, v] of SPEED) if (x < lim) return v; return .13; };
  const loop = () => { if (!looping && visible) { looping = true; tPrev = performance.now(); yPrev = scrollY; requestAnimationFrame(tick); } };
  const begin = () => { if (started) return; started = true; pT = 1; if (cue) cue.classList.add('gone'); loop(); };
  const tick = (now) => {
    const dt = Math.min(.05, (now - tPrev) / 1000); tPrev = now;
    if (!visible) { looping = false; return; }
    // scroll read once per frame (no scroll listener): how far through the stage, and how fast the visitor is going
    const y = scrollY, dy = y - yPrev; yPrev = y;
    const span = stage.offsetHeight - innerHeight, f = span > 0 ? clamp((y - stage.offsetTop) / (span * .85)) : 0;
    if (dy > 0 && started) vBoost = Math.min(.9, vBoost + dy / innerHeight * .9);
    vBoost *= Math.exp(-dt * 3.2);
    const pushed = vBoost > .02 || f > ps + .01;
    ps = Math.min(pT, ps + (speedAt(ps) + vBoost) * dt);
    if (started && f > ps) ps = Math.min(pT, ps + (f - ps) * Math.min(1, dt * 5)); // catch up with the scroll, eased, never a jump
    if (now < holdTo && !pushed) ps = Math.min(ps, .10); // the opening line gets a moment unless the visitor is already scrolling
    // the camera waits on each machine until its checks have run, unless the visitor is scrolling ahead
    let busy = false;
    for (let i = 0; i < 4; i++) { const a = .30 + i * .1, need = 4 * STEP + (i === 1 ? WARN : 0) + (i === 0 ? LEAD : 0) + HOLDS[i];
      if (ps >= a && mt[i] && now - mt[i] < need) { if (pushed) mt[i] = Math.min(mt[i], now - need * Math.min(1, (ps - a) / .1)); else { busy = true; if (ps > a + .075) ps = a + .075; } } }
    if (ps >= .80 && !pushed) { if (!monT) monT = now; if (now - monT < MONDAY) { busy = true; ps = Math.min(ps, .80); } }
    render(ps);
    if (ps < pT || !tInDone || busy || vBoost > .001) requestAnimationFrame(tick); else looping = false;
  };
  window.__storyLag = () => (started ? pT - ps : 1);
  window.__storyP = () => ps;
  window.__storyStart = begin;
  let lastTx = 0;
  const render = (p) => {
    if (Math.abs(p - last) < 0.0002 && tInDone && !mt.some((m, i) => m && performance.now() - m < 4 * STEP + WARN + LEAD + 4600)) return; last = p;
    const now = performance.now();
    // read the cards' boxes before any write this frame (layout is still clean from the last paint, so no forced reflow)
    const boxes = machs.map(m => m.getBoundingClientRect()), widths = machs.map(m => m.offsetWidth);
    const g = geo, X = (geo.gap * 1.5);

    // camera: hold on the browser, pull to the fleet, pass along it, come back, step back for the headline
    const toFleet = seg(p, .20, .29), back = seg(p, .70, .75), away = seg(p, .84, .93);
    let pass = 0; for (let i = 0; i < 3; i++) pass += ease(seg(p, .30 + i * .1 + .075, .30 + i * .1 + .1)) / 3;
    let tx = mix(0, X, toFleet); tx = mix(tx, -X, pass); tx = mix(tx, 0, back);
    let tz = mix(0, g.tz, toFleet); tz = mix(tz, 0, back); tz = mix(tz, -1100, away);
    let rx = mix(0, 4, toFleet); rx = mix(rx, 0, back); rx = mix(rx, 14, away);
    const ry = (toFleet - back) * mix(-9, 9, pass) * (g.phone ? .25 : 1);
    const ty = mix(0, g.phone ? 30 : -40, toFleet) * (1 - back) + mix(0, -40, away);
    const dTx = tx - lastTx; lastTx = tx;
    cam.style.transform = `translate3d(${tx}px,${ty}px,${tz}px) rotateX(${rx}deg) rotateY(${ry}deg)`;

    // the browser leaves left as time rewinds and comes back from the right, fixed
    const out = seg(p, .17, .23), inn = seg(p, .712, .75);
    if (out < 1) place(win, mix(0, -1500, out), 0, 0, mix(0, 48, out), clamp(1 - out * 1.6));
    else place(win, 0, g.dyW + mix(60, 0, ease(inn)), mix(-260, 0, ease(inn)), 0, ease(inn));
    if (out >= 1 && inn <= 0) win.style.opacity = 0;
    if (away > 0) win.style.opacity = (1 - away) * +win.style.opacity;
    const clean = p >= .7;
    if (win.dataset.mode !== (clean ? 'with' : 'without')) { win.dataset.mode = clean ? 'with' : 'without'; win.querySelector('.win__body').style.height = (clean ? g.bodyH2 : g.bodyH) + 'px'; fitRows(); }

    // the ticket lands on the error, leaves with it
    const tIn = ease(clamp((performance.now() - t0 - 700) / 450)); if (tIn >= 1) tInDone = true;
    place(ticket, g.tkX, g.tkY + (1 - tIn) * 24, 40, 0, tIn * (1 - seg(p, .15, .19)));

    // the fleet: each machine's steps tick as the camera passes it
    let shown = 0; failCap = false;
    machs.forEach((m, i) => {
      const sx = +m.dataset.x + tx, lim = g.phone ? 12 : 28, turn = Math.max(-lim, Math.min(lim, -sx / 22));
      const op = clamp(toFleet * 1.4 - .2) * clamp(1 - (p - .70) / .015);
      place(m, +m.dataset.x, g.mY, g.mz - Math.abs(sx) * .25, turn, op);
      const bx = boxes[i]; // a card cut by the screen edge fades out (box from the last frame, read before writes)
      if (op > 0) { // the box is one frame old, so also test where this frame's camera move puts it; the worse of the two wins
        const k = widths[i] ? bx.width / widths[i] : 1, sh = dTx * k * 1.25;
        const vOf = (l, r) => (Math.min(r, innerWidth - 32) - Math.max(l, 32)) / bx.width;
        const vis = Math.min(vOf(bx.left, bx.right), vOf(bx.left + sh, bx.right + sh));
        m.style.opacity = op * clamp((vis - .97) / .03);
      }
      const a = .30 + i * .1, steps = stepsOf[i];
      if (p < a) mt[i] = 0; else if (!mt[i]) mt[i] = now;
      const el = mt[i] ? now - mt[i] - (i === 0 ? LEAD : 0) : -1; // checks run on a clock once the camera reaches the machine
      if (i === 1 && el > 4 * STEP && el < 4 * STEP + WARN + HOLD1 && p <= a + .0751) failCap = el < 4 * STEP + WARN ? 1 : 2;
      if (i === 1 && el >= 4 * STEP + WARN && p >= a && p <= a + .0751) failCap = 2;
      steps.forEach((li, j) => {
        const late = i === 1 && j === 3 ? WARN : 0;
        const on = el > (j + 1) * STEP + late;
        li.classList.toggle('on', on);
        const warnNow = i === 1 && j === 3 && el > (j + 1) * STEP && el <= (j + 1) * STEP + WARN;
        li.classList.toggle('warn', warnNow);
        if (li.dataset.tWait) { const tx = li.querySelector('span'), want = warnNow ? li.dataset.tWarn : on ? li.dataset.tOn : li.dataset.tWait; if (tx.textContent !== want) tx.textContent = want; }
        if (on) { const L = lineOf[i][j]; shown = Math.max(shown, Array.isArray(L) ? (warnNow ? L[0] : L[1]) + 1 : L + 1); }
        if (warnNow) shown = Math.max(shown, lineOf[1][3][0] + 1);
      });
      m.classList.toggle('done', steps.every(li => li.classList.contains('on')) && !(i === 1 && m.querySelector('.warn')));
    });
    const th = ry * Math.PI / 180; // undo the camera's yaw so the log stays centred on screen
    place(log, (-tx - (g.mz + 120) * Math.sin(th)) / Math.cos(th), g.logY, g.mz + 120, 0, clamp(toFleet * 1.4 - .3) * clamp(1 - (p - .70) / .015) * (shown > 0 ? 1 : 0) * (g.phone ? 0 : 1)); // too small to read on a phone; the cards carry the same steps
    const ts = (k) => { const t = 4 + k * 27; return `02:0${Math.floor(t / 60)}:${String(t % 60).padStart(2, '0')}`; };
    const lines = LOG.slice(0, shown).map(([h, t], k) => g.phone ? `${h}  ${t}` : `${ts(k)}  ${h.padEnd(10)} ${t}`).slice(-g.logN);
    const html = lines.map(l => `<div>${l}</div>`).join('');
    if (html !== logHTML) { logHTML = html; log.innerHTML = html; // only when a line is added: fit the newest lines
      const cs = getComputedStyle(log), room = log.clientHeight - parseFloat(cs.paddingTop) - parseFloat(cs.paddingBottom);
      let used = [...log.children].reduce((a, d) => a + d.offsetHeight, 0);
      while (log.children.length > 1 && used > room + 1) { used -= log.firstElementChild.offsetHeight; log.firstElementChild.remove(); } }

    // clock and caption
    let c = 'Mon 08:12', w = 'Monday morning', cp = 'The intranet certificate on your Windows server ran out at 23:59 on Sunday. Nobody had it on a list.';
    if (p >= .17 && p < .29) { const d = Math.round(30 * seg(p, .17, .28)); c = d ? `${d} day${d === 1 ? '' : 's'} back` : 'Mon 08:12'; w = 'Rewinding'; cp = '30 days earlier.'; }
    else if (p >= .29 && p < .715) { c = shown ? ts(shown - 1).slice(0, 5) : '02:00'; w = '30 days before it runs out'; cp = 'The agent renews each cert, binds it, checks it live, and rolls back if the check fails.'; if (failCap === 1) cp = 'iis-web02 failed its check. Rolled back in 2.1 s.'; else if (failCap === 2) cp = 'Binding fixed, checked again: passed.'; }
    else if (p >= .715) { c = 'Mon 08:12'; w = 'The same Monday'; cp = 'Same Monday, 08:12. Nothing broke.'; }
    if (clock.textContent !== c) clock.textContent = c;
    if (when.textContent !== w) when.textContent = w; if (cap.textContent !== cp) cap.textContent = cp;
    const endIn = seg(p, .845, .91);
    clockBox.style.opacity = cap.style.opacity = 1 - seg(p, .84, .89);
    h1.style.opacity = 1 - seg(p, .10, .15); h1.style.display = p > .158 ? 'none' : ''; if (what) { what.style.opacity = h1.style.opacity; what.style.display = h1.style.display; }
    cap.style.opacity = Math.min(+cap.style.opacity, 1 - seg(p, .11, .15) + seg(p, .17, .20)); if (cue) cue.style.display = h1.style.display;
    end.style.opacity = endIn; end.style.transform = `translateY(${(1 - endIn) * 24}px)`;
    if ((endIn > .5) !== endOn) { endOn = endIn > .5; end.classList.toggle('on', endOn); stage.classList.toggle('is-end', endOn); syncBar(); }
    shade.style.opacity = away * .92;
  };

  let footOn = false, stageMost = true;
  const syncBar = () => { if (!bar) return; bar.classList.toggle('off', (endOn && stageMost) || footOn); };
  const pin = stage.querySelector('.stage__pin');
  // pause the film when it is scrolled away, carry on when it comes back; the email bar steps aside for the end form
  new IntersectionObserver(es => { const r = es[0].intersectionRatio; visible = r > .3; stageMost = r > .5; syncBar(); if (visible && started) loop(); }, { threshold: [0, .3, .5, .7, 1] }).observe(pin);
  if (foot) new IntersectionObserver(es => { footOn = es[0].isIntersecting; syncBar(); }, { threshold: 0 }).observe(foot);

  const start = () => {
    if (reduce.matches) { end.style.opacity = 1; end.classList.add('on'); machs.forEach(m => { m.classList.add('done'); m.querySelectorAll('li').forEach(li => li.classList.add('on')); }); log.innerHTML = LOG.map(([h, t]) => `${h.padEnd(10)} ${t}`).slice(-6).map(l => `<div>${l}</div>`).join(''); win.dataset.mode = 'without'; return; }
    measure(); last = -1; render(0); stage.classList.add('is-ready'); loop();
    const sentinel = stage.querySelector('[data-start]');
    if (sentinel) new IntersectionObserver(es => { if (!es[0].isIntersecting && scrollY > 0) begin(); }).observe(sentinel);
    setTimeout(begin, 4500); // a moment for the headline, then it plays by itself
    if (cue) cue.addEventListener('click', begin);
    addEventListener('resize', () => { measure(); last = -1; render(ps); });
  };
  start();
  document.fonts && document.fonts.ready.then(() => { if (!reduce.matches) { measure(); last = -1; render(ps); } });
  addEventListener('load', () => { if (!reduce.matches) { measure(); last = -1; render(ps); } });
  // the head and the bar change height when fonts load or text wraps: refit
  if ('ResizeObserver' in window) { const ro = new ResizeObserver(() => { if (!reduce.matches && geo) { measure(); last = -1; render(ps); } }); ro.observe(stage.querySelector('.stage__head')); if (bar) ro.observe(bar); }
}

const stars = document.querySelector('[data-stars]');
if (stars) fetch('https://api.github.com/repos/NatikChhabra/boottop').then(r => r.ok ? r.json() : null)
  .then(j => { if (j && j.stargazers_count >= 25) stars.textContent = `, ${j.stargazers_count} stars on GitHub`; }).catch(() => {});
