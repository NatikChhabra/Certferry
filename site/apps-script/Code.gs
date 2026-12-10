// boottop waitlist: Google Apps Script web app bound to a Google Sheet.
// Setup (once, signed in as the outreach Google account):
// 1. Create a Sheet named "boottop waitlist". Extensions > Apps Script. Paste this file.
// 2. Deploy > New deployment > Web app. Execute as: Me. Who has access: Anyone.
// 3. Copy the /exec URL into ENDPOINT in site/join.js and into SELF_URL below.
// Rows: time, email, company, devices, page, status (pending/confirmed), token, confirmed_at.

const SELF_URL = ""; // the /exec URL, used to build the confirm link
const SHEET_ID = ""; // set when the script is not bound to the sheet (the live one is standalone: openById)
const SHEET = "signups";
const EVENTS = "events";
const EVENT_NAMES = ["cta_view", "cta_click", "check_copy", "submit"];

function book_() {
  return SHEET_ID ? SpreadsheetApp.openById(SHEET_ID) : SpreadsheetApp.getActiveSpreadsheet();
}

// Funnel counts: one row per day, page and event, no personal data (no email, no IP, no user agent).
function logEvent_(name, page) {
  const ss = book_();
  let sh = ss.getSheetByName(EVENTS);
  if (!sh) { sh = ss.insertSheet(EVENTS); sh.appendRow(["day", "page", "event", "count"]); }
  const day = Utilities.formatDate(new Date(), "UTC", "yyyy-MM-dd");
  const lock = LockService.getScriptLock();
  lock.waitLock(10000);
  try {
    const rows = sh.getDataRange().getValues();
    for (let i = rows.length - 1; i >= 1; i--) {
      const d = rows[i][0] instanceof Date ? Utilities.formatDate(rows[i][0], "UTC", "yyyy-MM-dd") : String(rows[i][0]);
      if (d === day && rows[i][1] === page && rows[i][2] === name) { sh.getRange(i + 1, 4).setValue(Number(rows[i][3]) + 1); return; }
      if (d < day) break;
    }
    sh.appendRow([day, page, name, 1]);
  } finally {
    lock.releaseLock();
  }
}

function sheet_() {
  const ss = book_();
  let sh = ss.getSheetByName(SHEET);
  if (!sh) {
    sh = ss.insertSheet(SHEET);
    sh.appendRow(["time", "email", "company", "devices", "page", "status", "token", "confirmed_at"]);
  }
  return sh;
}

function clean_(v, max) {
  return String(v || "").replace(/[\r\n\t]/g, " ").replace(/^[=+\-@]/, "'").trim().slice(0, max);
}

// Test signups (the e2e tests, manual checks) never reach the sheet or send mail.
function isTest_(email) {
  return /@boottop-test\.invalid$/.test(email) || /\+sitetest@/.test(email);
}

// Run once by hand, or on a daily time trigger: removes any test rows that got in before this guard existed.
function cleanTestRows() {
  const sh = sheet_();
  const rows = sh.getDataRange().getValues();
  for (let i = rows.length - 1; i >= 1; i--) {
    if (isTest_(String(rows[i][1]).toLowerCase())) sh.deleteRow(i + 1);
  }
}

function doPost(e) {
  const p = (e && e.parameter) || {};
  if (p.event) {
    if (EVENT_NAMES.indexOf(p.event) >= 0) logEvent_(p.event, clean_(p.page, 40));
    return out_("ok");
  }
  const email = clean_(p.email, 254).toLowerCase();
  if (!/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(email)) return out_("bad email");
  if (isTest_(email)) return out_("ok");
  const lock = LockService.getScriptLock();
  lock.waitLock(10000);
  try {
    const sh = sheet_();
    const rows = sh.getDataRange().getValues();
    for (let i = 1; i < rows.length; i++) {
      if (rows[i][1] === email) return out_("already");
    }
    const token = Utilities.getUuid();
    sh.appendRow([new Date(), email, clean_(p.company, 120), clean_(p.devices, 300), clean_(p.page, 60), "pending", token, ""]);
    const link = (SELF_URL || ScriptApp.getService().getUrl()) + "?confirm=" + encodeURIComponent(token);
    MailApp.sendEmail({
      to: email,
      subject: "One click to get the boottop Windows build first",
      name: "Natik Chhabra",
      body:
        "Hi,\n\nConfirm here and you get the Windows build before it is public:\n" + link +
        "\n\nWhile you wait, see which of your hosts break first. It runs on your machine and sends nothing:\n" +
        "  go install github.com/natikchhabra/boottop/cmd/boottop@latest\n  boottop check your-host:443\n" +
        "\nReply to this email with the machine you'd want covered first (IIS, RD Gateway, a Java app, a firewall). I read every reply.\n" +
        "\nIf you didn't sign up, ignore this and nothing else will arrive.\n\nNatik\nhttps://github.com/NatikChhabra/boottop",
    });
  } finally {
    lock.releaseLock();
  }
  return out_("ok");
}

function doGet(e) {
  const token = e && e.parameter && e.parameter.confirm;
  if (!token) return HtmlService.createHtmlOutput("boottop waitlist");
  const sh = sheet_();
  const rows = sh.getDataRange().getValues();
  for (let i = 1; i < rows.length; i++) {
    if (rows[i][6] === token) {
      sh.getRange(i + 1, 6).setValue("confirmed");
      sh.getRange(i + 1, 8).setValue(new Date());
      return HtmlService.createHtmlOutput("<p style='font:18px system-ui;padding:2rem'>Confirmed. You get the boottop Windows build before it is public. Reply to the email with the machine you want covered first.</p><p style='font:16px system-ui;padding:0 2rem'><a href='https://boottop.pages.dev/#check'>Run the free check now</a></p>");
    }
  }
  return HtmlService.createHtmlOutput("<p style='font:18px system-ui;padding:2rem'>That link didn't match a signup. Try signing up again.</p>");
}

function out_(msg) {
  return ContentService.createTextOutput(msg);
}
