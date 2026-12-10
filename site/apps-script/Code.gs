// boottop waitlist: Google Apps Script web app bound to a Google Sheet.
// Setup (once, signed in as the outreach Google account):
// 1. Create a Sheet named "boottop waitlist". Extensions > Apps Script. Paste this file.
// 2. Deploy > New deployment > Web app. Execute as: Me. Who has access: Anyone.
// 3. Copy the /exec URL into ENDPOINT in site/join.js. SELF_URL can stay empty: the script finds its own URL.
// Rows: time, email, company, devices, page, status (pending/confirmed), token, confirmed_at.

const SELF_URL = ""; // the /exec URL, used to build the confirm link
const SHEET = "signups";
const SHEET_ID = ""; // the Sheet id; needed when the script is not bound to the Sheet

function sheet_() {
  const ss = SHEET_ID ? SpreadsheetApp.openById(SHEET_ID) : SpreadsheetApp.getActiveSpreadsheet();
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

function doPost(e) {
  const p = (e && e.parameter) || {};
  const email = clean_(p.email, 254).toLowerCase();
  if (!/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(email)) return out_("bad email");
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
      subject: "Confirm your boottop waitlist spot",
      name: "Natik Chhabra",
      body:
        "Hi,\n\nClick this to confirm you want the boottop release email:\n" + link +
        "\n\nIf you didn't sign up, ignore this and nothing else will arrive.\n\nNatik\nhttps://github.com/NatikChhabra/boottop",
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
      return HtmlService.createHtmlOutput("<p style='font:18px system-ui;padding:2rem'>You're on the boottop waitlist. One email when your machines are covered.</p>");
    }
  }
  return HtmlService.createHtmlOutput("<p style='font:18px system-ui;padding:2rem'>That link didn't match a signup. Try signing up again.</p>");
}

function out_(msg) {
  return ContentService.createTextOutput(msg);
}
