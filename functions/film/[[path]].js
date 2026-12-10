import { withRanges } from "../../sitefn/film-range.js";

// Every request under /film/ goes through here so video byte ranges work (see sitefn/film-range.js).
export async function onRequest({ request, env }) {
  if (request.method !== "GET" && request.method !== "HEAD") return new Response(null, { status: 405, headers: { allow: "GET, HEAD" } });
  const plain = new Request(request.url, { method: "GET" });
  return withRanges(request, await env.ASSETS.fetch(plain));
}
