/// <reference lib="webworker" />
// Service worker that streams album downloads to disk. It answers only
// /download/album/{id}.zip, building the zip in the browser from the
// album's originals; every other request goes to the network untouched.
// Built as a separate classic script (vite.sw.config.ts) and served at the
// site root, so its scope is the whole app.
import { ALBUM_ZIP_PATTERN, albumZip, fetchManifest, zipFileName } from "@/lib/album-zip"

declare const self: ServiceWorkerGlobalScope

self.addEventListener("install", () => {
  self.skipWaiting()
})

self.addEventListener("activate", (event) => {
  // Take over open pages right away, so the first download already streams.
  event.waitUntil(self.clients.claim())
})

self.addEventListener("fetch", (event) => {
  if (event.request.method !== "GET") return
  const url = new URL(event.request.url)
  if (url.origin !== self.location.origin) return
  const match = ALBUM_ZIP_PATTERN.exec(url.pathname)
  if (!match) return
  event.respondWith(download(decodeURIComponent(match[1])))
})

async function download(id: string): Promise<Response> {
  let manifest
  try {
    manifest = await fetchManifest(id)
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err)
    return new Response(`Couldn't download the album: ${msg}\n`, {
      status: msg === "album not found" ? 404 : 502,
      headers: { "Content-Type": "text/plain; charset=utf-8" },
    })
  }
  const zip = albumZip(manifest)
  const name = zipFileName(manifest)
  const ascii = name.replace(/[^\x20-\x7e]/g, "_").replace(/["\\]/g, "_")
  return new Response(zip.body, {
    headers: {
      "Content-Type": "application/zip",
      "Content-Disposition": `attachment; filename="${ascii}"; filename*=UTF-8''${encodeURIComponent(name)}`,
      "Cache-Control": "no-store",
    },
  })
}
