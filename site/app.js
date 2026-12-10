// Waitlist: posts to a Google Apps Script web app (see site/apps-script/Code.gs).
// Set ENDPOINT to the deployed /exec URL. Until then the form says it is not connected.
const ENDPOINT = "";

for (const form of document.querySelectorAll("[data-join]")) {
  const note = form.querySelector(".form-note");
  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!form.reportValidity()) return;
    const btn = form.querySelector("button");
    if (!ENDPOINT) {
      note.textContent = "Sign-up isn't connected yet. Email natikchhabra22may@gmail.com and I'll add you.";
      note.dataset.state = "error";
      return;
    }
    btn.disabled = true;
    btn.textContent = "Sending";
    try {
      const body = new URLSearchParams(new FormData(form));
      body.set("page", location.pathname);
      await fetch(ENDPOINT, { method: "POST", mode: "no-cors", body });
      form.innerHTML = '<p class="form-done">Check your inbox for a confirm link. You\'re on the list once you click it.</p>';
    } catch {
      btn.disabled = false;
      btn.textContent = "Join the waitlist";
      note.textContent = "That didn't go through. Check your connection and try again.";
      note.dataset.state = "error";
    }
  });
}

const calc = document.querySelector("[data-calc]");
if (calc) {
  const caps = { 2026: 398, 2027: 100, 2029: 47 };
  const update = () => {
    const life = Number(calc.life.value);
    const boxes = Math.max(0, Math.min(10000, Number(calc.boxes.value) || 0));
    const mins = Math.max(0, Math.min(600, Number(calc.mins.value) || 0));
    for (const [year, cap] of Object.entries(caps)) {
      const per = Math.ceil(365 / Math.min(life, cap));
      const r = per * boxes;
      document.querySelector(`[data-r="${year}"]`).textContent = r.toLocaleString("en");
      document.querySelector(`[data-h="${year}"]`).textContent = Math.round((r * mins) / 60).toLocaleString("en");
    }
  };
  calc.addEventListener("input", update);
  update();
}

// Entrances: each section's direct parts rise in once, staggered 60ms.
if (!matchMedia("(prefers-reduced-motion: reduce)").matches && "IntersectionObserver" in window) {
  const parts = document.querySelectorAll("main > section:not(.hero) > *, .num-grid > p, .cover-cols > div");
  const io = new IntersectionObserver((entries) => {
    for (const en of entries) {
      if (!en.isIntersecting) continue;
      en.target.classList.add("in");
      io.unobserve(en.target);
    }
  }, { rootMargin: "0px 0px -10% 0px" });
  parts.forEach((el, i) => {
    el.classList.add("reveal");
    el.style.transitionDelay = `${(i % 4) * 60}ms`;
    io.observe(el);
  });
}
