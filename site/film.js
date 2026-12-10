// The launch film as the hero. Wide screens with a mouse: the section is pinned, the film plays on its own at normal
// speed, and scrolling down moves it along faster (up to 4x), scrolling up rewinds it. Text beats always get a moment
// at normal speed so frozen type can be read. Phones and touch: the 4:5 cut plays inline, muted. Reduced motion: no
// autoplay, the film waits with its native controls. No JS: native controls, nothing else.
const film = document.querySelector('[data-film]');
if (film) {
  const video = film.querySelector('[data-video]');
  const frame = film.querySelector('[data-frame]');
  const join = film.querySelector('.film__join');
  const soundBtn = film.querySelector('[data-sound]');
  const acts = film.querySelector('[data-acts]');
  const actBtns = acts ? [...acts.querySelectorAll('button')] : [];
  const bar = document.querySelector('[data-joinbar]');
  const foot = document.querySelector('#contact');
  const reduce = matchMedia('(prefers-reduced-motion: reduce)');
  const wideQ = matchMedia('(min-width: 1024px) and (pointer: fine)');
  // phones stop on the end card's logo, just before the film's own button appears, so the real form under it is the only button
  const CTA = 45.97, FORM_AT = 47.2, PHONE_STOP = 46.75;
  // the moment each shot's text can be read when frozen (beats.json text_readable_from)
  const READ = [0, 2.094, 6.895, 8.478, 9.857, 12.258, 15.117, 18.489, 19.868, 21.706, 26.252, 27.835, 29.061, 31.563, 34.321, 36.313, 37.079, 39.02, 40.348, 42.2, 44.1, 48.213];
  const DWELL = 1.1; // seconds of normal speed after each readable point

  let mode = '', dur = 50, visible = false, started = false, sound = false, ctaOn = false, footOn = false, lastY = scrollY, upUntil = 0, seekAt = 0;

  const setMode = () => {
    const m = reduce.matches ? 'still' : wideQ.matches ? 'scrub' : 'inline';
    if (m === mode) return;
    mode = m;
    film.dataset.mode = m;
    const tall = m === 'inline' || (m === 'still' && !matchMedia('(min-width: 1024px)').matches);
    if (m === 'still') video.preload = 'metadata';
    const src = tall ? 'film/boottop-45.' : 'film/boottop-169.';
    // the poster is a full frame of the hook, so a slow connection still shows what the film is about
    video.poster = video.dataset[tall ? 'posterRichTall' : 'posterRichWide'];
    video.width = tall ? 1080 : 1600; video.height = tall ? 1350 : 900;
    if (!video.querySelector('source').getAttribute('src').startsWith(src)) {
      video.innerHTML = `<source src="${src}webm" type="video/webm"><source src="${src}mp4" type="video/mp4">`;
      if (started) { video.load(); }
    }
    video.controls = m === 'still';
    if (soundBtn) soundBtn.hidden = m === 'still';
    if (acts) acts.hidden = m !== 'scrub';
  };

  const start = () => {
    if (started || mode === 'still') return;
    started = true;
    video.preload = 'auto';
    video.load();
    if (visible) video.play().catch(() => {});
  };

  // the real form lands on the film's own "Join the waitlist" button at the end card
  let formOn = false;
  const syncBar = () => { if (bar) bar.classList.toggle('off', (ctaOn && visible) || footOn || (mode !== 'scrub' && formOn)); };
  const setCta = (on) => {
    if (on === ctaOn) return;
    ctaOn = on;
    film.classList.toggle('is-cta', on);
    join.inert = !on && mode === 'scrub';
    syncBar();
  };

  const actAt = (t) => { let i = 0; actBtns.forEach((b, k) => { if (t >= +b.dataset.at - 0.01) i = k; }); return i; };
  let actOn = -1;
  const paintActs = (t) => {
    if (!acts) return;
    const i = actAt(t);
    if (i !== actOn) { actBtns.forEach((b, k) => { b.classList.toggle('is-on', k === i); b.classList.toggle('is-past', k < i); b.setAttribute('aria-current', k === i ? 'step' : 'false'); }); actOn = i; }
    const a = +actBtns[i].dataset.at, b = i + 1 < actBtns.length ? +actBtns[i + 1].dataset.at : dur;
    acts.style.setProperty('--fill', ((i + Math.min(1, (t - a) / (b - a))) / actBtns.length).toFixed(4));
  };

  const inDwell = (t) => READ.some(r => t >= r && t < r + DWELL);

  // one rAF loop while the film is on screen; scroll is read here, never in a scroll listener
  let raf = 0;
  const tick = () => {
    raf = 0;
    if (!visible) return;
    const t = video.currentTime || 0;
    if (mode === 'scrub' && started && !sound) {
      const y = scrollY, dy = y - lastY; lastY = y;
      const r = film.getBoundingClientRect();
      const span = Math.max(1, film.offsetHeight - innerHeight);
      const f = Math.min(1, Math.max(0, -r.top / span));
      const target = f * dur * 1.04;
      const now = performance.now();
      if (dy < -2) upUntil = now + 260;
      if (Math.abs(dy) > 40 && !film.classList.contains('is-scrolled')) film.classList.add('is-scrolled');
      if (now < upUntil && target < t - 0.6) {
        // scrolling up rewinds: step back, at most every 90 ms so the decoder keeps up
        if (!video.paused) video.pause();
        if (now - seekAt > 90) { seekAt = now; video.currentTime = Math.max(0, target); }
      } else {
        if (video.paused && !video.ended && t < dur - 0.05) video.play().catch(() => {});
        let rate = target > t + 0.35 ? Math.min(4, 1 + (target - t) * 0.9) : 1;
        if (rate > 1 && inDwell(t)) rate = 1;
        if (Math.abs(video.playbackRate - rate) > 0.05) video.playbackRate = rate;
      }
    }
    // the web cut skips the one-second "Meet" title card: the pain cuts straight to the logo
    if (!sound && t > 4.62 && t < 5.55 && !video.seeking) video.currentTime = 5.6;
    if (mode === 'inline' && !sound && t >= PHONE_STOP && !video.paused) { video.pause(); video.currentTime = PHONE_STOP; }
    setCta(t >= (mode === 'scrub' ? FORM_AT : CTA) || video.ended);
    paintActs(t);
    window.__filmT = t;
    raf = requestAnimationFrame(tick);
  };
  const run = () => { if (!raf) raf = requestAnimationFrame(tick); };

  video.addEventListener('loadedmetadata', () => { if (isFinite(video.duration)) dur = video.duration; });
  video.addEventListener('ended', () => { setCta(true); if (sound) { sound = false; video.muted = true; film.classList.remove('is-sound'); } });
  video.addEventListener('timeupdate', () => { if (!raf) { setCta(video.currentTime >= CTA || video.ended); paintActs(video.currentTime); } });

  if (soundBtn) soundBtn.addEventListener('click', () => {
    start();
    sound = !sound;
    film.classList.toggle('is-sound', sound);
    soundBtn.querySelector('span').textContent = sound ? 'Mute' : 'Watch with sound';
    if (sound) { video.muted = false; video.playbackRate = 1; video.currentTime = 0; setCta(false); video.play().catch(() => {}); }
    else video.muted = true;
  });
  actBtns.forEach(b => b.addEventListener('click', (e) => {
    start();
    const at = +b.dataset.at;
    video.currentTime = at + 0.01;
    // keep scroll and film in step: put the page where this moment sits in the pinned scroll
    if (mode === 'scrub') { const span = film.offsetHeight - innerHeight; scrollTo({ top: film.offsetTop + span * Math.min(1, at / (dur * 1.04)), behavior: 'instant' }); lastY = scrollY; }
    video.play().catch(() => {});
    // from the keyboard, "Join" lands the focus in the email field once the form is on the film
    if (at >= CTA && e.detail === 0 && mode === 'scrub') setTimeout(() => join.querySelector('input[type=email]').focus({ preventScroll: true }), (FORM_AT - CTA) * 1000 + 450);
  }));

  new IntersectionObserver(es => {
    visible = es[0].isIntersecting && es[0].intersectionRatio > 0.25;
    if (visible) { if (started && !video.ended) video.play().catch(() => {}); run(); }
    else if (!video.paused) video.pause();
    syncBar();
  }, { threshold: [0, 0.25, 0.5] }).observe(frame);
  // the bar steps aside only once the hero form is properly on screen, never for a sliver of it
  new IntersectionObserver(es => { formOn = es[0].intersectionRatio >= 0.6; syncBar(); }, { threshold: [0, 0.6, 1] }).observe(join);
  if (foot) new IntersectionObserver(es => { footOn = es[0].isIntersecting; syncBar(); }, { threshold: 0 }).observe(foot);

  const stage = film.querySelector('.film__stage'), fbar = film.querySelector('.film__bar');
  // size the film to the room left between the head and the email bar, so the overlay lines up with the film's own pixels
  const fit = () => {
    if (bar) film.style.setProperty('--bar-h', bar.offsetHeight + 'px');
    if (mode !== 'scrub') return;
    const cs = getComputedStyle(stage);
    const room = stage.clientHeight - parseFloat(cs.paddingBottom) - fbar.offsetHeight - 12;
    const w = Math.max(320, Math.min(stage.clientWidth - parseFloat(cs.paddingLeft) - parseFloat(cs.paddingRight), 1280, room * 16 / 9));
    film.style.setProperty('--fw', Math.floor(w) + 'px');
  };
  const fitBar = () => fit();
  fitBar();
  setMode();
  fit();
  if ('ResizeObserver' in window) { const ro = new ResizeObserver(fit); if (bar) ro.observe(bar); ro.observe(stage); ro.observe(film.querySelector('.film__head')); }
  addEventListener('resize', fit);
  join.inert = mode === 'scrub';
  reduce.addEventListener('change', () => { setMode(); fit(); });
  wideQ.addEventListener('change', () => { setMode(); fit(); });
  // the film loads after the page has: the poster is the first paint, the bytes come after
  const go = () => setTimeout(start, 150);
  if (document.readyState === 'complete') go(); else addEventListener('load', go, { once: true });

  window.__filmStart = start;
  window.__filmT = 0;
  window.__filmDur = () => dur;
}
