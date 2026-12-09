import { useCallback, useEffect, useRef, useState } from "react"

/** How long a photo must stay on screen before its original is downloaded. */
const SETTLE_MS = 300
/** Downloaded originals kept as blob: URLs, so swiping back doesn't flicker. */
const KEEP = 3

export interface OriginalState {
  /** Fraction downloaded (0..1), or null when the size is unknown. Undefined when not loading. */
  progress?: number | null
  failed: boolean
  retry: () => void
}

/**
 * Downloads the original of the photo on screen, one at a time. The download
 * starts once the photo has been shown for a moment, and is aborted when
 * another photo is shown or the viewer closes, which also cancels the
 * request on the server. Finished downloads are returned as blob: URLs in
 * `loaded`, keyed by photo id, and revoked once they fall out of a small cache.
 */
export function useOriginal(current: { id: string; original_url: string } | undefined) {
  const [loaded, setLoaded] = useState<ReadonlyMap<string, string>>(new Map())
  const [progress, setProgress] = useState<number | null>()
  const [failed, setFailed] = useState(false)
  const [attempt, setAttempt] = useState(0)
  const cache = useRef(new Map<string, string>())

  const id = current?.id
  const url = current?.original_url

  useEffect(() => {
    setFailed(false)
    setProgress(undefined)
    if (!id || !url || cache.current.has(id)) return
    const ctrl = new AbortController()
    const timer = setTimeout(async () => {
      setProgress(0)
      try {
        const blob = await download(url, ctrl.signal, setProgress)
        const cached = cache.current
        cached.set(id, URL.createObjectURL(blob))
        for (const [old, oldUrl] of cached) {
          if (cached.size <= KEEP) break
          URL.revokeObjectURL(oldUrl)
          cached.delete(old)
        }
        setLoaded(new Map(cached))
        setProgress(undefined)
      } catch {
        if (ctrl.signal.aborted) return
        setProgress(undefined)
        setFailed(true)
      }
    }, SETTLE_MS)
    return () => {
      clearTimeout(timer)
      ctrl.abort()
    }
  }, [id, url, attempt])

  // Free every blob when the viewer closes.
  useEffect(() => {
    const cached = cache.current
    return () => {
      for (const u of cached.values()) URL.revokeObjectURL(u)
      cached.clear()
    }
  }, [])

  const retry = useCallback(() => setAttempt((n) => n + 1), [])
  const state: OriginalState = { progress, failed, retry }
  return { loaded, state }
}

async function download(url: string, signal: AbortSignal, onProgress: (p: number | null) => void): Promise<Blob> {
  const res = await fetch(url, { signal })
  if (!res.ok || !res.body) throw new Error(`HTTP ${res.status}`)
  const total = Number(res.headers.get("Content-Length")) || 0
  const type = res.headers.get("Content-Type") ?? ""
  const reader = res.body.getReader()
  const chunks: Uint8Array<ArrayBuffer>[] = []
  let received = 0
  onProgress(total ? 0 : null)
  for (;;) {
    const { done, value } = await reader.read()
    if (done) break
    chunks.push(value)
    received += value.byteLength
    if (total) onProgress(Math.min(1, received / total))
  }
  // A connection dropped part-way through must not show a half image.
  if (total && received !== total) throw new Error("incomplete download")
  return new Blob(chunks, { type })
}
