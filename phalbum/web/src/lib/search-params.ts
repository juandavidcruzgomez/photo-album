import { useCallback } from "react"
import { useLocation, useSearch } from "wouter"

export type Sort = "desc" | "asc"

/** What the library shows; it all lives in the URL query string. */
export interface Filters {
  q: string
  similar: string // photo id for "more like this"
  tags: string[]
  album: string // album id: only its photos
  from: string // YYYY-MM-DD
  to: string
  // Size bounds, as typed (digits) or "": the longest side in pixels and
  // the file size in KB. Mins are inclusive, maxes exclusive.
  minPx: string
  maxPx: string
  minKb: string
  maxKb: string
  sort: Sort
}

const SIZE_KEYS = [
  ["minPx", "min_px"],
  ["maxPx", "max_px"],
  ["minKb", "min_kb"],
  ["maxKb", "max_kb"],
] as const

/** A positive whole number as typed, or "". */
function count(v: string | null): string {
  const n = Number(v)
  return v && Number.isInteger(n) && n > 0 ? String(n) : ""
}

export function parseFilters(search: string): Filters {
  const p = new URLSearchParams(search)
  return {
    q: p.get("q") ?? "",
    similar: p.get("similar_to") ?? "",
    tags: (p.get("tags") ?? "")
      .split(",")
      .map((t) => t.trim())
      .filter(Boolean),
    album: p.get("album") ?? "",
    from: p.get("from") ?? "",
    to: p.get("to") ?? "",
    minPx: count(p.get("min_px")),
    maxPx: count(p.get("max_px")),
    minKb: count(p.get("min_kb")),
    maxKb: count(p.get("max_kb")),
    sort: p.get("sort") === "asc" ? "asc" : "desc",
  }
}

/** Returns "" or "?…" for the non-default filters. */
export function filtersToSearch(f: Filters): string {
  const p = new URLSearchParams()
  if (f.q) p.set("q", f.q)
  if (f.similar) p.set("similar_to", f.similar)
  if (f.album) p.set("album", f.album)
  if (f.tags.length) p.set("tags", f.tags.join(","))
  if (f.from) p.set("from", f.from)
  if (f.to) p.set("to", f.to)
  for (const [key, param] of SIZE_KEYS) if (f[key]) p.set(param, f[key])
  if (f.sort === "asc") p.set("sort", "asc")
  const s = p.toString()
  return s ? `?${s}` : ""
}

export const noSize = { minPx: "", maxPx: "", minKb: "", maxKb: "" } satisfies Partial<Filters>

/** How many size bounds are set. */
export function sizeFilterCount(f: Filters): number {
  return SIZE_KEYS.filter(([key]) => f[key]).length
}

/** Whether any tag, album, date or size filter is set (what a filter delete needs). */
export function hasFilters(f: Filters): boolean {
  return f.tags.length > 0 || !!f.album || !!f.from || !!f.to || sizeFilterCount(f) > 0
}

/** The tag, album, date and size filters as API parameters (sizes in bytes). */
export function filterParams(f: Filters) {
  const n = (v: string, scale = 1) => (v ? Number(v) * scale : undefined)
  return {
    tags: f.tags.length ? f.tags.join(",") : undefined,
    album: f.album || undefined,
    from: f.from || undefined,
    to: f.to || undefined,
    min_px: n(f.minPx),
    max_px: n(f.maxPx),
    min_bytes: n(f.minKb, 1024),
    max_bytes: n(f.maxKb, 1024),
  }
}

/** Whether results are ranked by similarity rather than listed by date. */
export function isSimilaritySearch(f: Filters, hasImage: boolean): boolean {
  return hasImage || f.q !== "" || f.similar !== ""
}

/**
 * The current filters, and a function that changes some of them. Changing
 * filters always goes back to the library ("/"), closing the photo viewer.
 */
export function useFilters(): [Filters, (patch: Partial<Filters>, opts?: { replace?: boolean }) => void] {
  const search = useSearch()
  const [, navigate] = useLocation()
  const filters = parseFilters(search)
  const update = useCallback(
    (patch: Partial<Filters>, opts?: { replace?: boolean }) => {
      const next = { ...parseFilters(window.location.search), ...patch }
      navigate(`/${filtersToSearch(next)}`, { replace: opts?.replace })
    },
    [navigate],
  )
  return [filters, update]
}
