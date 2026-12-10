// node --test: the /film/ byte-range function (sitefn/film-range.js).
import test from "node:test";
import assert from "node:assert/strict";
import { parseRange, withRanges } from "../../sitefn/film-range.js";

const file = new Uint8Array(1000).map((_, i) => i % 251);
const asset = () => new Response(file.slice(), { status: 200, headers: { "content-type": "video/mp4", "content-length": "1000" } });
const get = (range, method = "GET") => new Request("https://x.test/film/a.mp4", { method, headers: range ? { range } : {} });

test("parseRange forms", () => {
  assert.deepEqual(parseRange("bytes=0-99", 1000), { start: 0, end: 99 });
  assert.deepEqual(parseRange("bytes=900-", 1000), { start: 900, end: 999 });
  assert.deepEqual(parseRange("bytes=-100", 1000), { start: 900, end: 999 });
  assert.deepEqual(parseRange("bytes=990-5000", 1000), { start: 990, end: 999 });
  assert.equal(parseRange("bytes=1000-", 1000), "bad");
  assert.equal(parseRange("bytes=50-10", 1000), "bad");
  assert.equal(parseRange("bytes=-0", 1000), "bad");
  assert.equal(parseRange("bytes=0-1,5-9", 1000), null);
  assert.equal(parseRange("items=0-1", 1000), null);
});

test("a range gets 206 with the exact bytes", async () => {
  const res = await withRanges(get("bytes=100-199"), asset());
  assert.equal(res.status, 206);
  assert.equal(res.headers.get("content-range"), "bytes 100-199/1000");
  assert.equal(res.headers.get("content-length"), "100");
  assert.equal(res.headers.get("content-type"), "video/mp4");
  assert.deepEqual(new Uint8Array(await res.arrayBuffer()), file.slice(100, 200));
});

test("Safari's first probe bytes=0-1 gets 2 bytes", async () => {
  const res = await withRanges(get("bytes=0-1"), asset());
  assert.equal(res.status, 206);
  assert.equal((await res.arrayBuffer()).byteLength, 2);
});

test("no range: whole file, advertises ranges", async () => {
  const res = await withRanges(get(), asset());
  assert.equal(res.status, 200);
  assert.equal(res.headers.get("accept-ranges"), "bytes");
  assert.equal((await res.arrayBuffer()).byteLength, 1000);
});

test("past the end: 416", async () => {
  const res = await withRanges(get("bytes=5000-"), asset());
  assert.equal(res.status, 416);
  assert.equal(res.headers.get("content-range"), "bytes */1000");
});

test("a 404 passes through untouched", async () => {
  const res = await withRanges(get("bytes=0-1"), new Response("nope", { status: 404 }));
  assert.equal(res.status, 404);
});

test("HEAD with a range: 206 headers, no body", async () => {
  const res = await withRanges(get("bytes=0-9", "HEAD"), asset());
  assert.equal(res.status, 206);
  assert.equal(res.headers.get("content-length"), "10");
});
