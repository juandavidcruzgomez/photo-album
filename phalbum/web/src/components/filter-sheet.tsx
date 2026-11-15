import { Plus } from "lucide-react"

import { Chip } from "@/components/chip"
import { TagPicker } from "@/components/tag-picker"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet"
import { useIsDesktop } from "@/hooks/use-media-query"
import { useImageSearch } from "@/lib/image-search"
import {
  isSimilaritySearch,
  noSize,
  sizeFilterCount,
  useFilters,
  type Filters,
  type Sort,
} from "@/lib/search-params"
import { cn } from "@/lib/utils"

type SizeKey = "minPx" | "maxPx" | "minKb" | "maxKb"

const presets: { label: string; patch: Partial<Filters> }[] = [
  { label: "Icons (< 400 px)", patch: { ...noSize, maxPx: "400" } },
  { label: "Tiny files (< 50 KB)", patch: { ...noSize, maxKb: "50" } },
  { label: "Photos (≥ 1000 px)", patch: { ...noSize, minPx: "1000" } },
]

/** Tag, date, size and sort filters: a bottom sheet on phones, a side panel on larger screens. */
export default function FilterSheet({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const [filters, setFilters] = useFilters()
  const { image } = useImageSearch()
  const desktop = useIsDesktop()
  const active =
    filters.tags.length +
    (filters.from ? 1 : 0) +
    (filters.to ? 1 : 0) +
    sizeFilterCount(filters) +
    (filters.sort === "asc" ? 1 : 0)
  const ranked = isSimilaritySearch(filters, !!image)

  const toggleTag = (name: string) => {
    const has = filters.tags.some((t) => t.toLowerCase() === name.toLowerCase())
    setFilters({
      tags: has ? filters.tags.filter((t) => t.toLowerCase() !== name.toLowerCase()) : [...filters.tags, name],
    })
  }

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent side={desktop ? "right" : "bottom"} className={cn(!desktop && "max-h-[85dvh] rounded-t-xl")}>
        <SheetHeader>
          <SheetTitle>Filters</SheetTitle>
          <SheetDescription className="sr-only">
            Filter photos by tags, dates and size, and choose the order.
          </SheetDescription>
        </SheetHeader>

        <div className="flex flex-col gap-6 overflow-y-auto px-4">
          <section className="flex flex-col gap-2">
            <Label>Tags</Label>
            <p className="text-xs text-muted-foreground">Photos must have all of these tags.</p>
            <div className="flex flex-wrap gap-1.5">
              {filters.tags.map((t) => (
                <Chip key={t} onRemove={() => toggleTag(t)} removeLabel={`Remove ${t}`}>
                  {t}
                </Chip>
              ))}
              <TagPicker onPick={toggleTag} selected={filters.tags} allowCreate={false}>
                <Button variant="outline" size="sm" className="h-7 rounded-full">
                  <Plus /> Add tag
                </Button>
              </TagPicker>
            </div>
          </section>

          <section className="flex flex-col gap-2">
            <Label>Dates</Label>
            <div className="grid grid-cols-2 gap-2">
              <label className="flex flex-col gap-1 text-xs text-muted-foreground">
                From
                <Input
                  type="date"
                  value={filters.from}
                  max={filters.to || undefined}
                  onChange={(e) => setFilters({ from: e.target.value }, { replace: true })}
                />
              </label>
              <label className="flex flex-col gap-1 text-xs text-muted-foreground">
                To
                <Input
                  type="date"
                  value={filters.to}
                  min={filters.from || undefined}
                  onChange={(e) => setFilters({ to: e.target.value }, { replace: true })}
                />
              </label>
            </div>
          </section>

          <section className="flex flex-col gap-2">
            <Label>Size</Label>
            <div className="flex flex-wrap gap-1.5">
              {presets.map(({ label, patch }) => {
                const on = (Object.keys(noSize) as SizeKey[]).every((k) => filters[k] === (patch[k] ?? ""))
                return (
                  <button
                    key={label}
                    type="button"
                    aria-pressed={on}
                    onClick={() => setFilters(on ? noSize : patch, { replace: true })}
                    className={cn(
                      "h-7 rounded-full border px-3 text-xs transition-colors",
                      on ? "border-primary bg-primary text-primary-foreground" : "hover:bg-muted",
                    )}
                  >
                    {label}
                  </button>
                )
              })}
            </div>
            <SizeRange
              label="Longest side (px)"
              min={filters.minPx}
              max={filters.maxPx}
              onChange={(minPx, maxPx) => setFilters({ minPx, maxPx }, { replace: true })}
            />
            <SizeRange
              label="File size (KB)"
              min={filters.minKb}
              max={filters.maxKb}
              onChange={(minKb, maxKb) => setFilters({ minKb, maxKb }, { replace: true })}
            />
            <p className="text-xs text-muted-foreground">From is included, To is not.</p>
          </section>

          <section className="flex flex-col gap-2">
            <Label>Order</Label>
            <div className="grid grid-cols-2 gap-1 rounded-lg bg-muted p-1" role="radiogroup">
              {(
                [
                  ["desc", "Newest first"],
                  ["asc", "Oldest first"],
                ] as [Sort, string][]
              ).map(([value, label]) => (
                <button
                  key={value}
                  type="button"
                  role="radio"
                  aria-checked={filters.sort === value}
                  onClick={() => setFilters({ sort: value }, { replace: true })}
                  className={cn(
                    "h-8 rounded-md text-sm transition-colors",
                    filters.sort === value ? "bg-background shadow-sm" : "text-muted-foreground hover:text-foreground",
                  )}
                >
                  {label}
                </button>
              ))}
            </div>
            {ranked && <p className="text-xs text-muted-foreground">Searches are ordered by similarity.</p>}
          </section>
        </div>

        <SheetFooter>
          <Button
            variant="outline"
            disabled={active === 0}
            onClick={() => setFilters({ tags: [], from: "", to: "", ...noSize, sort: "desc" })}
          >
            Clear filters
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  )
}

function SizeRange({
  label,
  min,
  max,
  onChange,
}: {
  label: string
  min: string
  max: string
  onChange: (min: string, max: string) => void
}) {
  const digits = (v: string) => v.replace(/\D/g, "").replace(/^0+/, "")
  return (
    <fieldset className="grid grid-cols-2 gap-2">
      <legend className="col-span-2 mb-1 text-xs text-muted-foreground">{label}</legend>
      <Input
        inputMode="numeric"
        placeholder="From"
        aria-label={`${label}, from`}
        value={min}
        onChange={(e) => onChange(digits(e.target.value), max)}
      />
      <Input
        inputMode="numeric"
        placeholder="To"
        aria-label={`${label}, to`}
        value={max}
        onChange={(e) => onChange(min, digits(e.target.value))}
      />
    </fieldset>
  )
}
