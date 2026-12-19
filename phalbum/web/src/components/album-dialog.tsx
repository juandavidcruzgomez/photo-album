import { useState } from "react"

import { useCreateAlbum, useUpdateAlbum } from "@/api/queries"
import type { Album } from "@/api/types"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"

interface AlbumDialogProps {
  /** The album to edit; without one, a new album is created. */
  album?: Album
  onClose: () => void
  onSaved?: (album: Album) => void
}

/** Creates an album, or edits an album's name and description. Mount it to open it. */
export function AlbumDialog({ album, onClose, onSaved }: AlbumDialogProps) {
  const create = useCreateAlbum()
  const update = useUpdateAlbum(album?.id ?? "")
  const [name, setName] = useState(album?.name ?? "")
  const [description, setDescription] = useState(album?.description ?? "")
  const pending = create.isPending || update.isPending

  const submit = () => {
    const body = { name: name.trim(), description: description.trim() }
    if (!body.name) return
    const done = { onSuccess: (a: Album) => (onSaved?.(a), onClose()) }
    if (album) update.mutate(body, done)
    else create.mutate(body, done)
  }

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            submit()
          }}
        >
          <DialogHeader>
            <DialogTitle>{album ? "Edit album" : "New album"}</DialogTitle>
            <DialogDescription>
              The description is shown on the album and included when you download it.
            </DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-2">
            <Label htmlFor="album-name">Name</Label>
            <Input id="album-name" value={name} onChange={(e) => setName(e.target.value)} autoFocus required />
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor="album-description">Description</Label>
            <textarea
              id="album-description"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              rows={4}
              placeholder="Where, when, who…"
              className="w-full min-w-0 resize-y rounded-md border border-input bg-transparent px-3 py-2 text-base shadow-xs outline-none placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 md:text-sm dark:bg-input/30"
            />
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" disabled={pending || !name.trim()}>
              {album ? "Save" : "Create"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
