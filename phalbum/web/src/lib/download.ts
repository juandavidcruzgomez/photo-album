import { toast } from "sonner"

import type { Album } from "@/api/types"
import { albumZip, albumZipPath, fetchManifest, zipFileName } from "@/lib/album-zip"
import { formatBytes } from "@/lib/format"

/**
 * Registers the service worker that streams album zips to disk. Browsers
 * only allow service workers over HTTPS (or on localhost); elsewhere,
 * downloads fall back to building the zip in memory.
 */
export function registerDownloadWorker() {
  if (!import.meta.env.PROD || !window.isSecureContext || !("serviceWorker" in navigator)) return
  navigator.serviceWorker.register("/download-sw.js").catch((err) => console.warn("download worker:", err))
}

/** Whether album downloads stream to disk through the service worker. */
export function canStreamDownloads(): boolean {
  return !!navigator.serviceWorker?.controller
}

/** The largest album built in memory when downloads can't stream. */
export function memoryLimit(): number {
  return window.matchMedia("(pointer: coarse)").matches ? 300 * 1024 ** 2 : 1024 ** 3
}

/** Whether this album can be downloaded here at all. */
export function canDownload(album: Album): boolean {
  return canStreamDownloads() || album.bytes <= memoryLimit()
}

/**
 * Downloads an album as a zip built in the browser. Streamed to disk by the
 * service worker when it's active (the browser's download list shows the
 * progress and can cancel it); otherwise built in memory, with progress and
 * cancel in a toast.
 */
export async function downloadAlbum(album: Album) {
  if (canStreamDownloads()) {
    // A navigation, answered by the service worker with an attachment: the
    // page stays, and the browser saves the file as it arrives.
    window.location.assign(albumZipPath(album.id))
    toast.success(`Downloading ${album.name}`, { description: "Follow it in your browser's downloads." })
    return
  }
  if (album.bytes > memoryLimit()) {
    toast.error(`${album.name} is too big to download here (${formatBytes(album.bytes)})`, {
      description: "Large albums need the app over HTTPS, so the zip can be saved as it's built.",
    })
    return
  }

  const ctrl = new AbortController()
  const id = toast.loading(`Preparing ${album.name}…`, {
    action: { label: "Cancel", onClick: () => ctrl.abort() },
    duration: Infinity,
  })
  try {
    const manifest = await fetchManifest(album.id, ctrl.signal)
    const res = albumZip(manifest, ctrl.signal)
    const reader = res.body!.getReader()
    const chunks: Uint8Array<ArrayBuffer>[] = []
    let received = 0
    let shown = 0
    for (;;) {
      const { done, value } = await reader.read()
      if (done) break
      chunks.push(value as Uint8Array<ArrayBuffer>)
      received += value.byteLength
      const pct = album.bytes ? Math.min(99, Math.floor((received / album.bytes) * 100)) : 0
      if (pct !== shown) {
        shown = pct
        toast.loading(`Preparing ${album.name}… ${pct}%`, { id })
      }
    }
    const url = URL.createObjectURL(new Blob(chunks, { type: "application/zip" }))
    const a = document.createElement("a")
    a.href = url
    a.download = zipFileName(manifest)
    a.click()
    setTimeout(() => URL.revokeObjectURL(url), 60_000)
    toast.success(`Downloaded ${album.name}`, { id, duration: 4000, action: undefined })
  } catch (err) {
    if (ctrl.signal.aborted) {
      toast.dismiss(id)
      return
    }
    toast.error(`Couldn't download ${album.name}: ${err instanceof Error ? err.message : err}`, {
      id,
      duration: 6000,
      action: undefined,
    })
  }
}
