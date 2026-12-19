// Builds an album's zip in the browser: the server only serves the originals,
// one at a time, and does no compression. Used by the download service
// worker (streamed to disk) and by the page itself when there's no service
// worker (built in memory). Uses only APIs available in both.
import { downloadZip } from "client-zip"

import type { AlbumManifest, ManifestPhoto } from "@/api/types"

/** Where the download service worker serves an album's zip. */
export const albumZipPath = (id: string) => `/download/album/${encodeURIComponent(id)}.zip`

export const ALBUM_ZIP_PATTERN = /^\/download\/album\/([^/]+)\.zip$/

export async function fetchManifest(id: string, signal?: AbortSignal): Promise<AlbumManifest> {
  const res = await fetch(`/api/albums/${encodeURIComponent(id)}/manifest`, { signal })
  if (!res.ok) throw new Error(res.status === 404 ? "album not found" : `HTTP ${res.status}`)
  return res.json()
}

/** A name that is safe as a file or folder name on every system. */
export function safeName(name: string, fallback = "Album"): string {
  const cleaned = name
    .replace(/[\u0000-\u001f<>:"/\\|?*]+/g, " ")
    .replace(/\s+/g, " ")
    .trim()
    .replace(/^\.+|\.+$/g, "")
    .slice(0, 120)
    .trim()
  return cleaned || fallback
}

export function zipFileName(m: AlbumManifest): string {
  return `${safeName(m.album.name)}.zip`
}

/** The photo's name in the zip: its position (keeps the album order, avoids clashes) and its filename. */
function entryName(p: ManifestPhoto, index: number, total: number): string {
  const seq = String(index + 1).padStart(Math.max(4, String(total).length), "0")
  return `${seq} - ${safeName(p.filename, `photo.${p.extension.replace(/^\./, "")}`)}`
}

interface Problem {
  file: string
  original_filename: string
  error: string
}

const RETRIES = 1

/**
 * Fetches one original. A failed request is retried once; a body that breaks
 * off part-way ends the entry early and is reported through onError, so one
 * bad file doesn't abort the whole download.
 */
async function openOriginal(
  p: ManifestPhoto,
  signal: AbortSignal,
  onError: (err: unknown) => void,
): Promise<ReadableStream<Uint8Array>> {
  let lastErr: unknown
  for (let attempt = 0; attempt <= RETRIES; attempt++) {
    try {
      const res = await fetch(p.original_url, { signal })
      if (!res.ok || !res.body) throw new Error(`HTTP ${res.status}`)
      const reader = res.body.getReader()
      let received = 0
      return new ReadableStream<Uint8Array>({
        async pull(ctrl) {
          try {
            const { done, value } = await reader.read()
            if (done) {
              if (received !== p.size) onError(new Error(`got ${received} of ${p.size} bytes`))
              ctrl.close()
              return
            }
            received += value.byteLength
            ctrl.enqueue(value)
          } catch (err) {
            if (signal.aborted) throw err
            onError(err)
            ctrl.close()
          }
        },
        cancel: (reason) => reader.cancel(reason),
      })
    } catch (err) {
      if (signal.aborted) throw err
      lastErr = err
    }
  }
  throw lastErr
}

/**
 * The zip's entries, produced lazily: each original is fetched only when the
 * zip stream needs it, so the server sends one photo at a time, at the pace
 * the browser writes the file. album.json and README.txt come last, so they
 * can list photos that couldn't be read.
 */
async function* albumEntries(m: AlbumManifest, signal: AbortSignal) {
  const folder = safeName(m.album.name)
  const missing: Problem[] = []
  const files: string[] = []
  const total = m.photos.length

  for (const [i, p] of m.photos.entries()) {
    const name = entryName(p, i, total)
    files.push(name)
    const problem = (err: unknown) =>
      missing.push({ file: `photos/${name}`, original_filename: p.filename, error: errorText(err) })
    let input: ReadableStream<Uint8Array>
    try {
      input = await openOriginal(p, signal, problem)
    } catch (err) {
      if (signal.aborted) throw err
      problem(err)
      continue
    }
    yield { name: `${folder}/photos/${name}`, input, lastModified: date(p.taken_at ?? p.captured_at) }
  }

  const exportedAt = new Date()
  const json = {
    album: {
      name: m.album.name,
      description: m.album.description,
      created_at: m.album.created_at,
      photo_count: total,
    },
    exported_at: exportedAt.toISOString(),
    photos: m.photos.map((p, i) => ({
      file: `photos/${files[i]}`,
      original_filename: p.filename,
      taken_at: p.taken_at,
      captured_at: p.captured_at,
      camera: [p.camera_make, p.camera_model].filter(Boolean).join(" ") || undefined,
      width: p.width,
      height: p.height,
      size: p.size,
      latitude: p.latitude,
      longitude: p.longitude,
      tags: p.tags,
    })),
    missing,
  }
  yield { name: `${folder}/album.json`, input: JSON.stringify(json, null, 2) + "\n", lastModified: exportedAt }
  yield { name: `${folder}/README.txt`, input: readme(m, exportedAt, missing), lastModified: exportedAt }
}

function readme(m: AlbumManifest, exportedAt: Date, missing: Problem[]): string {
  const lines = [m.album.name, "=".repeat(Math.min(m.album.name.length, 80)), ""]
  if (m.album.description) lines.push(m.album.description, "")
  lines.push(
    `${m.photos.length} photo${m.photos.length === 1 ? "" : "s"}, exported ${exportedAt.toISOString().slice(0, 10)}.`,
    "The photos are in the photos folder, in album order. album.json lists each",
    "photo's original name, date, camera and tags.",
  )
  if (missing.length) {
    lines.push("", `${missing.length} photo${missing.length === 1 ? "" : "s"} couldn't be read completely:`)
    for (const p of missing) lines.push(`  ${p.file} (${p.original_filename}): ${p.error}`)
  }
  return lines.join("\n") + "\n"
}

/**
 * The zip of an album as a streamed Response (uncompressed entries). Aborting
 * the signal, or cancelling the response body, stops the photo being fetched.
 */
export function albumZip(m: AlbumManifest, signal?: AbortSignal): Response {
  const ctrl = new AbortController()
  signal?.addEventListener("abort", () => ctrl.abort(signal.reason), { once: true })
  async function* entries() {
    try {
      yield* albumEntries(m, ctrl.signal)
    } finally {
      ctrl.abort() // the download was cancelled or finished: stop any fetch in flight
    }
  }
  return downloadZip(entries(), { buffersAreUTF8: true })
}

function date(s: string | null | undefined): Date | undefined {
  return s ? new Date(s) : undefined
}

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err)
}
