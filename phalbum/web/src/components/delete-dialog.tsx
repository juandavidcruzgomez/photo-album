import { useEffect, useState } from "react"
import { Loader2 } from "lucide-react"

import { useDeleteCount, useDeletePhotos, useFeatures, type DeleteTarget } from "@/api/queries"
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"

export interface DeleteDialogProps {
  /** What to delete; null keeps the dialog closed. */
  target: DeleteTarget | null
  onClose: () => void
  onDeleted?: () => void
}

/** Confirms deleting photos, optionally moving their source files to the trash. */
export function DeleteDialog({ target, onClose, onDeleted }: DeleteDialogProps) {
  const features = useFeatures()
  const count = useDeleteCount(target)
  const del = useDeletePhotos()
  const [trash, setTrash] = useState(false)
  useEffect(() => {
    if (target) setTrash(false) // always start from the safer choice
  }, [target])

  const n = target && "ids" in target ? target.ids.length : count.data
  const canTrash = features.data?.source_delete ?? false
  const trashDir = features.data?.trash_dir ?? ".phalbum-trash"
  const what = n === undefined ? "the matching photos" : n === 1 ? "1 photo" : `${n.toLocaleString()} photos`

  const confirm = () => {
    if (!target) return
    del.mutate(
      { target, trash: canTrash && trash },
      {
        onSuccess: () => {
          onClose()
          onDeleted?.()
        },
      },
    )
  }

  return (
    <AlertDialog open={!!target} onOpenChange={(open) => !open && !del.isPending && onClose()}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Delete {what}?</AlertDialogTitle>
          <AlertDialogDescription>
            {count.isError
              ? `Couldn't count the photos: ${count.error.message}`
              : "They're removed from the library with their tags and thumbnails, and the crawler won't add them back."}
          </AlertDialogDescription>
        </AlertDialogHeader>

        {canTrash && (
          <label className="flex items-start gap-3 rounded-lg border p-3 text-sm">
            <input
              type="checkbox"
              className="mt-0.5 size-4 accent-destructive"
              checked={trash}
              onChange={(e) => setTrash(e.target.checked)}
              disabled={del.isPending}
            />
            <span>
              Also move the original files to the trash
              <span className="mt-1 block text-xs text-muted-foreground">
                They go to the <code>{trashDir}</code> folder on the photos drive, keeping their folders. Empty
                it yourself to free the space, or move a file back to restore it.
              </span>
            </span>
          </label>
        )}

        <AlertDialogFooter>
          <AlertDialogCancel disabled={del.isPending}>Cancel</AlertDialogCancel>
          <Button variant="destructive" onClick={confirm} disabled={del.isPending || n === 0 || n === undefined}>
            {del.isPending && <Loader2 className="animate-spin" />}
            {del.isPending ? "Deleting…" : trash && canTrash ? "Delete and move to trash" : "Delete"}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
