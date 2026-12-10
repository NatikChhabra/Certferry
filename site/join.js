// The waitlist goes to a Google Apps Script web app. Its /exec answers with a redirect that a browser may not let a
// page read across origins, so the form is sent with mode no-cors as plain form fields (which doPost reads from
// e.parameter). The kit has already checked the fields: a bad form never reaches here. A network failure still shows
// the failed line; the confirm email is the real proof, and the script ignores a second signup with the same email.
const ENDPOINT = 'https://script.google.com/macros/s/AKfycbxEbh38JOIvCHl1Arqj8xeVVEyB4PjSFv5o1u5YUrKxZss14Tq-VDViIOSqA3mOntWhZg/exec';
// funnel counts (no personal data): the waitlist script tallies them per day and page
const ping = (event) => { if (!ENDPOINT || navigator.webdriver) return; try { navigator.sendBeacon(ENDPOINT, new URLSearchParams({ event, page: location.pathname.includes('report') ? 'report' : 'home' })); } catch {} };
const seen = new Set();
const io = 'IntersectionObserver' in window ? new IntersectionObserver(es => es.forEach(x => { if (x.isIntersecting && !seen.has('v')) { seen.add('v'); ping('cta_view'); } }), { threshold: .6 }) : null;
if (io) document.querySelectorAll('form[data-waitlist]:not(.joinbar__form)').forEach(f => io.observe(f));
document.addEventListener('click', (e) => { if (e.target.closest('.btn-dip')) ping('cta_click'); });
document.addEventListener('copy', (e) => { if (e.target.closest && (e.target.closest('.check__install') || e.target.closest('.doc__code'))) ping('check_copy'); });
// the label is drawn twice: ink above the waterline, white below it, so a hover splits it like the wordmark
document.querySelectorAll('.btn-dip').forEach(b => { const inner = b.innerHTML; b.innerHTML = `<span class="dip__dry">${inner}</span><span class="dip__wet" aria-hidden="true">${inner}</span>`; });
document.addEventListener('submit', async (e) => {
  const form = e.target.closest('form[data-waitlist]');
  if (!form || e.defaultPrevented || !ENDPOINT) return;
  e.preventDefault();
  const email = form.querySelector('[name=email]');
  const st = form.querySelector('[data-form-status]');
  if (email && !/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(email.value.trim())) { if (st) st.textContent = 'Write an email address with an @, like you@company.com.'; email.focus(); return; }
  const status = form.querySelector('[data-form-status]');
  const button = form.querySelector('[type="submit"]');
  const say = (t) => { if (status) status.textContent = t; };
  const wait = setTimeout(() => say('Sending'), 300);
  if (button) { button.disabled = true; button.setAttribute('aria-busy', 'true'); }
  try {
    ping('submit');
    await fetch(ENDPOINT, { method: 'POST', mode: 'no-cors', body: new URLSearchParams(new FormData(form)) });
    clearTimeout(wait); form.reset(); say(form.dataset.sent); if (status) { const a = document.createElement('a'); a.href = location.pathname.includes('report') ? '/#check' : '#check'; a.textContent = 'While you wait, run the free check on your own hosts'; status.append(' ', a); } if (status) { status.classList.remove('is-sent'); void status.offsetWidth; status.classList.add('is-sent'); } if (button) { button.classList.remove('is-paint'); void button.offsetWidth; button.classList.add('is-paint'); }
  } catch {
    clearTimeout(wait); say('Not sent: the connection failed. Your words are still here; try again.');
  } finally {
    if (button) { button.disabled = false; button.removeAttribute('aria-busy'); }
  }
});
