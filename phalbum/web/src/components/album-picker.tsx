import { useState, type ReactNode } from "react"
import { Plus } from "lucide-react"

import { useAlbums, useCreateAlbum } from "@/api/queries"
import type { Album } from "@/api/types"
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/ui/command"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"

interface AlbumPickerProps {
  children: ReactNode // the trigger
  onPick: (album: Album) => void
  /** Album left out of the list, e.g. the one being shown. */
  exclude?: string
  align?: "start" | "center" | "end"
  side?: "top" | "bottom"
}

/** A searchable album list in a popover, with "Create …" for a new album. */
export function AlbumPicker({ children, onPick, exclude, align = "start", side }: AlbumPickerProps) {
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState("")
  const { data: albums = [], isPending } = useAlbums()
  const create = useCreateAlbum()

  const name = search.trim()
  const exists = albums.some((a) => a.name.toLowerCase() === name.toLowerCase())

  const pick = (a: Album) => {
    onPick(a)
    setSearch("")
    setOpen(false)
  }

  return (
    <Popover
      open={open}
      onOpenChange={(o) => {
        setOpen(o)
        if (!o) setSearch("")
      }}
    >
      <PopoverTrigger asChild>{children}</PopoverTrigger>
      <PopoverContent className="w-72 p-0" align={align} side={side}>
        <Command>
          <CommandInput value={search} onValueChange={setSearch} placeholder="Find or create an album…" />
          <CommandList>
            <CommandEmpty>{isPending ? "Loading…" : "Type a name to create an album"}</CommandEmpty>
            {name && !exists && (
              <CommandGroup>
                <CommandItem
                  value={`create ${name}`}
                  disabled={create.isPending}
                  onSelect={() => create.mutate({ name }, { onSuccess: pick })}
                >
                  <Plus />
                  New album “{name}”
                </CommandItem>
              </CommandGroup>
            )}
            <CommandGroup>
              {albums
                .filter((a) => a.id !== exclude)
                .map((a) => (
                  <CommandItem key={a.id} value={`${a.name} ${a.id}`} onSelect={() => pick(a)}>
                    {a.cover_url ? (
                      <img src={a.cover_url} alt="" className="size-7 shrink-0 rounded object-cover" />
                    ) : (
                      <span className="size-7 shrink-0 rounded bg-muted" />
                    )}
                    <span className="truncate">{a.name}</span>
                    <span className="ml-auto text-xs text-muted-foreground">{a.photos}</span>
                  </CommandItem>
                ))}
            </CommandGroup>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  )
}
