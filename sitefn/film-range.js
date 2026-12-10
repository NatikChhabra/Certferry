// Byte ranges for the film files. Cloudflare Pages' static asset server answers a Range request with the
// whole file (200), and Safari will not play a video unless it gets 206 back, so seeking and iPhone
// playback need this. Kept outside functions/ so Pages does not route it, and pure so tests/site/range.test.mjs can check it without Cloudflare.
export function parseRange(header, size) {
  const m = /^bytes=(\d*)-(\d*)$/.exec((header || "").trim());
  if (!m || (m[1] === "" && m[2] === "")) return null;
  let start, end;
  if (m[1] === "") {
    const n = Number(m[2]);
    if (n === 0) return "bad";
    start = Math.max(0, size - n);
    end = size - 1;
  } else {
    start = Number(m[1]);
    end = m[2] === "" ? size - 1 : Math.min(Number(m[2]), size - 1);
  }
  if (start >= size || start > end) return "bad";
  return { start, end };
}

export async function withRanges(request, res) {
  const headers = new Headers(res.headers);
  headers.set("accept-ranges", "bytes");
  const range = request.headers.get("range");
  if (res.status !== 200 || !range) return new Response(res.body, { status: res.status, headers });
  const buf = await res.arrayBuffer();
  const size = buf.byteLength;
  const r = parseRange(range, size);
  if (r === null) return new Response(buf, { status: 200, headers });
  if (r === "bad") {
    headers.set("content-range", `bytes */${size}`);
    headers.delete("content-length");
    return new Response(null, { status: 416, headers });
  }
  headers.set("content-range", `bytes ${r.start}-${r.end}/${size}`);
  headers.set("content-length", String(r.end - r.start + 1));
  const body = request.method === "HEAD" ? null : new Uint8Array(buf, r.start, r.end - r.start + 1);
  return new Response(body, { status: 206, headers });
}
