import { useState } from "react"
import { Link, useLocation } from "wouter"
import { BookImage, Loader2, Plus } from "lucide-react"

import { useAlbums } from "@/api/queries"
import { AlbumDialog } from "@/components/album-dialog"
import { RetryImg } from "@/components/retry-img"
import { Button } from "@/components/ui/button"
import { formatBytes } from "@/lib/format"

/** All albums as cards; opening one shows its photos in the library. */
export default function AlbumsPage() {
  const { data: albums, isPending, error } = useAlbums()
  const [creating, setCreating] = useState(false)
  const [, navigate] = useLocation()

  return (
    <div className="mx-auto flex max-w-5xl flex-col gap-4 px-4 py-4 pb-16">
      <div className="flex items-center justify-between gap-4">
        <h1 className="text-2xl font-semibold tracking-tight">Albums</h1>
        <Button size="sm" onClick={() => setCreating(true)}>
          <Plus /> New album
        </Button>
      </div>

      {isPending && <Loader2 className="mx-auto my-12 size-6 animate-spin text-muted-foreground" />}
      {error && <p className="text-sm text-destructive">Couldn't load albums: {error.message}</p>}
      {albums?.length === 0 && (
        <div className="flex flex-col items-center gap-2 py-16 text-center">
          <BookImage className="size-10 text-muted-foreground" />
          <h2 className="text-lg font-medium">No albums yet</h2>
          <p className="max-w-sm text-sm text-muted-foreground">
            Create one here, or select photos in the library and choose <strong>Add to album</strong>.
          </p>
        </div>
      )}

      <ul className="grid grid-cols-2 gap-x-3 gap-y-5 sm:grid-cols-3 lg:grid-cols-4">
        {albums?.map((a) => (
          <li key={a.id}>
            <Link href={`/?album=${a.id}`} className="group flex flex-col gap-1.5">
              <div className="aspect-square overflow-hidden rounded-xl bg-muted">
                {a.cover_url ? (
                  <RetryImg
                    src={a.cover_url}
                    alt=""
                    loading="lazy"
                    className="size-full object-cover transition-transform group-hover:scale-[1.03]"
                  />
                ) : (
                  <div className="grid size-full place-items-center text-muted-foreground">
                    <BookImage className="size-8" />
                  </div>
                )}
              </div>
              <div className="min-w-0">
                <h2 className="truncate font-medium group-hover:underline">{a.name}</h2>
                <p className="text-xs text-muted-foreground">
                  {a.photos.toLocaleString()} photo{a.photos === 1 ? "" : "s"}
                  {a.photos > 0 && ` · ${formatBytes(a.bytes)}`}
                </p>
                {a.description && <p className="line-clamp-2 text-xs text-muted-foreground">{a.description}</p>}
              </div>
            </Link>
          </li>
        ))}
      </ul>

      {creating && (
        <AlbumDialog onClose={() => setCreating(false)} onSaved={(a) => navigate(`/?album=${a.id}`)} />
      )}
    </div>
  )
}
