import type { ReactNode } from "react"

import { Chip } from "@/components/chip"
import { RetryImg } from "@/components/retry-img"
import { formatBytes, formatDay } from "@/lib/format"
import { sizeFilterCount, useFilters, type Filters } from "@/lib/search-params"

/** Describes a size range, e.g. "< 400 px" or "50 KB – 2.0 MB". */
function rangeLabel(min: string, max: string, fmt: (n: number) => string): string {
  if (min && max) return `${fmt(Number(min))} – ${fmt(Number(max))}`
  return min ? `≥ ${fmt(Number(min))}` : `< ${fmt(Number(max))}`
}

const px = (n: number) => `${n.toLocaleString()} px`
const kb = (n: number) => formatBytes(n * 1024)

/** The applied filters as removable chips, and optionally an action on all of them. */
export function ActiveFilters({ children }: { children?: ReactNode }) {
  const [f, setFilters] = useFilters()
  const empty = !f.similar && !f.tags.length && !f.from && !f.to && !sizeFilterCount(f) && f.sort === "desc"
  if (empty) return null
  const chip = (key: string, label: string, patch: Partial<Filters>, removeLabel: string) => (
    <Chip key={key} onRemove={() => setFilters(patch)} removeLabel={removeLabel}>
      {label}
    </Chip>
  )

  return (
    <div className="flex gap-1.5 overflow-x-auto px-2 pb-2 [scrollbar-width:none] md:flex-wrap md:px-4">
      {f.similar && (
        <Chip onRemove={() => setFilters({ similar: "" })} removeLabel="Stop showing similar photos" className="pl-0.5">
          <RetryImg src={`/api/photos/${f.similar}/thumbnail`} alt="" className="size-6 rounded-full object-cover" />
          Similar photos
        </Chip>
      )}
      {f.tags.map((t) => (
        <Chip key={t} onRemove={() => setFilters({ tags: f.tags.filter((x) => x !== t) })} removeLabel={`Remove ${t}`}>
          #{t}
        </Chip>
      ))}
      {f.from && (
        <Chip onRemove={() => setFilters({ from: "" })} removeLabel="Remove start date">
          From {formatDay(f.from)}
        </Chip>
      )}
      {f.to && (
        <Chip onRemove={() => setFilters({ to: "" })} removeLabel="Remove end date">
          Until {formatDay(f.to)}
        </Chip>
      )}
      {(f.minPx || f.maxPx) &&
        chip("px", rangeLabel(f.minPx, f.maxPx, px), { minPx: "", maxPx: "" }, "Remove pixel size filter")}
      {(f.minKb || f.maxKb) &&
        chip("kb", rangeLabel(f.minKb, f.maxKb, kb), { minKb: "", maxKb: "" }, "Remove file size filter")}
      {f.sort === "asc" && (
        <Chip onRemove={() => setFilters({ sort: "desc" })} removeLabel="Show newest first">
          Oldest first
        </Chip>
      )}
      {children}
    </div>
  )
}
