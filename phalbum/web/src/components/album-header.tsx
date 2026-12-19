import { useState } from "react"
import { Link, useLocation } from "wouter"
import { ChevronLeft, Download, MoreHorizontal, Pencil, Trash2 } from "lucide-react"

import { useAlbum, useDeleteAlbum } from "@/api/queries"
import { AlbumDialog } from "@/components/album-dialog"
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { canDownload, canStreamDownloads, downloadAlbum, memoryLimit } from "@/lib/download"
import { formatBytes } from "@/lib/format"

/** The album being shown in the library: name, description and album actions. */
export function AlbumHeader({ id }: { id: string }) {
  const { data: album, error } = useAlbum(id)
  const del = useDeleteAlbum()
  const [, navigate] = useLocation()
  const [editing, setEditing] = useState(false)
  const [deleting, setDeleting] = useState(false)

  const back = (
    <Button variant="ghost" size="sm" className="-ml-2 self-start text-muted-foreground" asChild>
      <Link href="/albums">
        <ChevronLeft /> Albums
      </Link>
    </Button>
  )

  if (error) {
    return (
      <div className="flex flex-col gap-1 px-4 pb-3">
        {back}
        <p className="text-sm text-destructive">Couldn't load the album: {error.message}</p>
      </div>
    )
  }
  if (!album) return <div className="h-24" />

  const tooBig = !canDownload(album)
  const count = `${album.photos.toLocaleString()} photo${album.photos === 1 ? "" : "s"}`

  return (
    <div className="flex flex-col gap-1 px-2 pb-3 sm:px-4">
      {back}
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1">
          <h1 className="truncate text-2xl font-semibold tracking-tight">{album.name}</h1>
          <p className="text-sm text-muted-foreground">
            {count}
            {album.photos > 0 && ` · ${formatBytes(album.bytes)}`}
          </p>
        </div>
        <Button
          size="sm"
          disabled={album.photos === 0 || tooBig}
          title={
            tooBig
              ? `Over ${formatBytes(memoryLimit())}: downloading large albums needs the app over HTTPS`
              : canStreamDownloads()
                ? "Download as a zip, saved as it's built"
                : "Download as a zip"
          }
          onClick={() => downloadAlbum(album)}
        >
          <Download /> <span className="hidden sm:inline">Download</span>
        </Button>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="ghost" size="icon" aria-label="Album actions">
              <MoreHorizontal />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuItem onSelect={() => setEditing(true)}>
              <Pencil /> Edit name and description
            </DropdownMenuItem>
            <DropdownMenuItem variant="destructive" onSelect={() => setDeleting(true)}>
              <Trash2 /> Delete album
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
      {album.description ? (
        <p className="max-w-3xl text-sm whitespace-pre-line">{album.description}</p>
      ) : (
        <button
          type="button"
          onClick={() => setEditing(true)}
          className="self-start text-sm text-muted-foreground hover:underline"
        >
          Add a description
        </button>
      )}

      {editing && <AlbumDialog album={album} onClose={() => setEditing(false)} />}
      <AlertDialog open={deleting} onOpenChange={setDeleting}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete “{album.name}”?</AlertDialogTitle>
            <AlertDialogDescription>
              Only the album is deleted. Its {count} stay in the library.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-white hover:bg-destructive/90"
              onClick={() => del.mutate(album.id, { onSuccess: () => navigate("/albums", { replace: true }) })}
            >
              Delete album
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
