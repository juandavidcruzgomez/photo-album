import { useMemo, useState, type ReactNode } from "react"
import Lightbox, { type Slide } from "yet-another-react-lightbox"
import Zoom from "yet-another-react-lightbox/plugins/zoom"
import "yet-another-react-lightbox/styles.css"
import { ImageUp, Info, RotateCw, Sparkles, Trash2 } from "lucide-react"
import { toast } from "sonner"

import { usePhoto, useUpdateAlbum, type DeleteTarget } from "@/api/queries"
import type { Photo } from "@/api/types"
import { DeleteDialog } from "@/components/delete-dialog"
import { PhotoInfo } from "@/components/photo-info"
import { useOriginal, type OriginalState } from "@/hooks/use-original"

/**
 * A slide shows the thumbnail (already cached from the grid) until the
 * original has been downloaded by useOriginal, then the original. Only the
 * photo on screen downloads its original, never the neighbours.
 */
function toSlide(p: Photo, original: string | undefined): Slide {
  return {
    src: original ?? p.thumbnail_url,
    alt: p.filename,
    // The full size, so zooming works once the original is in.
    width: p.width || 1,
    height: p.height || 1,
  }
}

/** A thin bar over the bottom of the viewer while the original downloads, or a retry note. */
function OriginalStatus({ progress, failed, retry }: OriginalState) {
  if (failed) {
    return (
      <div className="fixed inset-x-0 bottom-4 z-[41] flex justify-center">
        <button
          type="button"
          onClick={retry}
          className="flex items-center gap-2 rounded-full bg-black/70 px-3 py-1.5 text-sm text-white hover:bg-black/90"
        >
          <RotateCw className="size-4" /> Couldn't load full size · Retry
        </button>
      </div>
    )
  }
  if (progress === undefined) return null
  return (
    <div
      className="fixed inset-x-0 bottom-0 z-[41] h-1 bg-white/10"
      role="progressbar"
      aria-label="Loading full size"
      aria-valuenow={progress === null ? undefined : Math.round(progress * 100)}
    >
      <div
        className={progress === null ? "h-full w-1/3 animate-pulse bg-white/70" : "h-full bg-white/70 transition-[width]"}
        style={progress === null ? undefined : { width: `${progress * 100}%` }}
      />
    </div>
  )
}

export interface ViewerProps {
  id: string
  photos: Photo[] // the loaded grid, to swipe through
  onClose: () => void
  onNavigate: (id: string) => void
  onNearEnd: () => void
  onSimilar: (id: string) => void
  /** The album being shown, if any: offers using the photo as its cover. */
  albumId?: string
}

/** Full-screen photo viewer with swipe, zoom and an info panel. */
export default function Viewer({ id, photos, onClose, onNavigate, onNearEnd, onSimilar, albumId }: ViewerProps) {
  const setCover = useUpdateAlbum(albumId ?? "")
  const [infoOpen, setInfoOpen] = useState(false)
  const [deleting, setDeleting] = useState<DeleteTarget | null>(null)
  const index = photos.findIndex((p) => p.id === id)
  const inGrid = index >= 0
  // Opened from a link: show just that photo.
  const single = usePhoto(inGrid ? undefined : id)
  const list = useMemo(() => (inGrid ? photos : single.data ? [single.data] : []), [inGrid, photos, single.data])
  const current = list.find((p) => p.id === id)
  const { loaded, state: original } = useOriginal(current)
  const slides = useMemo(() => list.map((p) => toSlide(p, loaded.get(p.id))), [list, loaded])

  if (list.length === 0) {
    return (
      <div className="fixed inset-0 z-40 grid place-items-center bg-black/90 text-white" onClick={onClose}>
        {single.isError ? "Photo not found" : "Loading…"}
      </div>
    )
  }

  // After a delete, show the next photo (or the previous one at the end).
  const afterDelete = () => {
    const i = list.findIndex((p) => p.id === id)
    const next = list[i + 1] ?? list[i - 1]
    if (next && i >= 0) onNavigate(next.id)
    else onClose()
  }

  const button = (label: string, icon: ReactNode, onClick: () => void) => (
    <button key={label} type="button" className="yarl__button" aria-label={label} title={label} onClick={onClick}>
      {icon}
    </button>
  )

  return (
    <>
      <Lightbox
        open
        close={onClose}
        index={Math.max(0, index)}
        slides={slides}
        plugins={[Zoom]}
        carousel={{ finite: true, preload: 1 }}
        controller={{ closeOnPullDown: true, closeOnBackdropClick: true }}
        zoom={{ maxZoomPixelRatio: 2, scrollToZoom: true }}
        animation={{ fade: 200, swipe: 250 }}
        on={{
          view: ({ index: i }) => {
            const p = list[i]
            if (p && p.id !== id) onNavigate(p.id)
            if (i >= list.length - 5) onNearEnd()
          },
        }}
        toolbar={{
          buttons: [
            button("More like this", <Sparkles className="yarl__icon" />, () => onSimilar(id)),
            ...(albumId
              ? [
                  button("Use as album cover", <ImageUp className="yarl__icon" />, () =>
                    setCover.mutate({ cover_photo_id: id }, { onSuccess: () => toast.success("Album cover changed") }),
                  ),
                ]
              : []),
            button("Info and tags", <Info className="yarl__icon" />, () => setInfoOpen(true)),
            button("Delete", <Trash2 className="yarl__icon" />, () => setDeleting({ ids: [id] })),
            "close",
          ],
        }}
        // Below Radix popups (z-50) so the info sheet and tag picker open on top.
        styles={{ root: { "--yarl__portal_zindex": 40 } }}
      />
      <OriginalStatus {...original} />
      <DeleteDialog target={deleting} onClose={() => setDeleting(null)} onDeleted={afterDelete} />
      <PhotoInfo
        id={id}
        open={infoOpen}
        onOpenChange={setInfoOpen}
        onSimilar={onSimilar}
        // The lightbox handles keys (Escape, arrows) only while it has focus.
        onCloseAutoFocus={(e) => {
          e.preventDefault()
          document.querySelector<HTMLElement>(".yarl__container")?.focus()
        }}
      />
    </>
  )
}
