import {
  keepPreviousData,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
  type InfiniteData,
  type QueryClient,
} from "@tanstack/react-query"
import { toast } from "sonner"

import { filterParams, type Filters } from "@/lib/search-params"
import { api, ApiError, unwrap } from "./client"
import type { Album, PhotoDetail, PhotoList, TagRef } from "./types"

const PAGE_SIZE = 100

const fileKey = (f: File) => `${f.name}:${f.size}:${f.lastModified}`

export function photosKey(f: Filters, image: File | null) {
  const { q, similar, tags, album, from, to, minPx, maxPx, minKb, maxKb, sort } = f
  return ["photos", { q, similar, tags, album, from, to, minPx, maxPx, minKb, maxKb, sort }, image && fileKey(image)] as const
}

async function fetchPhotos(f: Filters, image: File | null, offset: number, signal: AbortSignal): Promise<PhotoList> {
  const query = {
    q: f.q || undefined,
    similar_to: f.similar || undefined,
    ...filterParams(f),
    sort: f.sort === "asc" ? ("asc" as const) : undefined,
    limit: PAGE_SIZE,
    offset,
  }
  if (!image) {
    return unwrap(api.GET("/api/photos", { params: { query }, signal }))
  }
  const body = new FormData()
  body.set("image", image)
  for (const [k, v] of Object.entries(query)) {
    if (v !== undefined) body.set(k, String(v))
  }
  const res = await fetch("/api/photos/search", { method: "POST", body, signal })
  if (!res.ok) throw await ApiError.from(res)
  return res.json()
}

/** Pages of photos for the current filters (or uploaded picture). */
export function usePhotos(f: Filters, image: File | null) {
  return useInfiniteQuery({
    queryKey: photosKey(f, image),
    queryFn: ({ pageParam, signal }) => fetchPhotos(f, image, pageParam, signal),
    initialPageParam: 0,
    getNextPageParam: (last) => last.next_offset ?? undefined,
    placeholderData: keepPreviousData,
  })
}

export function usePhoto(id: string | undefined) {
  return useQuery({
    queryKey: ["photo", id],
    queryFn: ({ signal }) => unwrap(api.GET("/api/photos/{id}", { params: { path: { id: id! } }, signal })),
    enabled: !!id,
  })
}

export function useTags() {
  return useQuery({
    queryKey: ["tags"],
    queryFn: async ({ signal }) => (await unwrap(api.GET("/api/tags", { signal }))).tags,
    staleTime: 5 * 60_000,
  })
}

/** Photo counts per year; only the tag, album and size filters apply, so every year stays reachable. */
export function useYears(f: Filters) {
  const { tags, album, min_px, max_px, min_bytes, max_bytes } = filterParams(f)
  const query = { tags, album, min_px, max_px, min_bytes, max_bytes }
  return useQuery({
    queryKey: ["years", query],
    queryFn: async ({ signal }) => (await unwrap(api.GET("/api/years", { params: { query }, signal }))).years,
    staleTime: 5 * 60_000,
  })
}

/** What this server supports; they don't change while it runs. */
export function useFeatures() {
  return useQuery({
    queryKey: ["features"],
    queryFn: ({ signal }) => unwrap(api.GET("/api/features", { signal })),
    staleTime: Infinity,
  })
}

// --- Deleting ---------------------------------------------------------------

/** Which photos to delete: these ids, or every photo matching the filters. */
export type DeleteTarget = { ids: string[] } | { filters: Filters }

function deleteBody(target: DeleteTarget) {
  if ("ids" in target) return { photo_ids: target.ids }
  const { tags, album, from, to, min_px, max_px, min_bytes, max_bytes } = filterParams(target.filters)
  return { filter: { tags, album, from, to, min_px, max_px, min_bytes, max_bytes } }
}

/** How many photos a filter delete would remove. */
export function useDeleteCount(target: DeleteTarget | null) {
  return useQuery({
    queryKey: ["delete-count", target && deleteBody(target)],
    queryFn: async () => {
      const res = await unwrap(api.POST("/api/photos/delete", { body: { ...deleteBody(target!), dry_run: true } }))
      return "count" in res ? res.count : 0
    },
    enabled: !!target && !("ids" in target),
    staleTime: 0,
    gcTime: 0,
  })
}

const plural = (n: number, word: string) => `${n} ${word}${n === 1 ? "" : "s"}`

export function useDeletePhotos() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ target, trash }: { target: DeleteTarget; trash: boolean }) => {
      const res = await unwrap(api.POST("/api/photos/delete", { body: { ...deleteBody(target), trash_sources: trash } }))
      if (!("deleted" in res)) throw new Error("unexpected response")
      return res
    },
    onSuccess: (res, { target }) => {
      const failed = new Set(res.failed.map((f) => f.id))
      // Drop deleted photos from the loaded pages right away; for filter
      // deletes the ids aren't known, so the refetch below catches them.
      if ("ids" in target) removePhotos(qc, new Set(target.ids.filter((id) => !failed.has(id))))
      qc.invalidateQueries({ queryKey: ["photos"] })
      qc.invalidateQueries({ queryKey: ["years"] })
      qc.invalidateQueries({ queryKey: ["tags"] })
      qc.invalidateQueries({ queryKey: ["albums"] })
      let msg = `Deleted ${plural(res.deleted, "photo")}`
      if (res.trashed) msg += `, moved ${plural(res.trashed, "file")} to the trash`
      if (failed.size) {
        toast.warning(`${msg}. ${plural(failed.size, "photo")} couldn't be deleted: ${res.failed[0].error}`)
      } else {
        toast.success(msg)
      }
    },
    onError: (err) => toast.error(`Couldn't delete: ${err.message}`),
  })
}

/** Removes photos from every loaded page, e.g. right after deleting them. */
export function removePhotos(qc: QueryClient, ids: Set<string>) {
  qc.setQueriesData<InfiniteData<PhotoList>>({ queryKey: ["photos"] }, (data) => {
    if (!data) return data
    return { ...data, pages: data.pages.map((page) => ({ ...page, photos: page.photos.filter((p) => !ids.has(p.id)) })) }
  })
  ids.forEach((id) => qc.removeQueries({ queryKey: ["photo", id] }))
}

// --- Tag mutations ----------------------------------------------------------

type Snapshot = [readonly unknown[], unknown][]

/** Applies fn to a photo's tags everywhere the photo is cached. */
function patchPhoto(qc: QueryClient, id: string, fn: (tags: TagRef[]) => TagRef[]) {
  qc.setQueriesData<InfiniteData<PhotoList>>({ queryKey: ["photos"] }, (data) => {
    if (!data) return data
    return {
      ...data,
      pages: data.pages.map((page) => ({
        ...page,
        photos: page.photos.map((p) => (p.id === id ? { ...p, tags: fn(p.tags) } : p)),
      })),
    }
  })
  qc.setQueryData<PhotoDetail>(["photo", id], (p) => p && { ...p, tags: fn(p.tags) })
}

/** Stops in-flight fetches that would overwrite an optimistic update, and snapshots the caches. */
async function cancelPhotoQueries(qc: QueryClient, id: string): Promise<Snapshot> {
  await Promise.all([qc.cancelQueries({ queryKey: ["photos"] }), qc.cancelQueries({ queryKey: ["photo", id] })])
  return [...qc.getQueriesData({ queryKey: ["photos"] }), ...qc.getQueriesData({ queryKey: ["photo", id] })]
}

function restore(qc: QueryClient, snapshot: Snapshot | undefined) {
  snapshot?.forEach(([key, data]) => qc.setQueryData(key, data))
}

/** Marks lists stale without refetching every loaded page right away. */
function settleTags(qc: QueryClient) {
  qc.invalidateQueries({ queryKey: ["tags"] })
  qc.invalidateQueries({ queryKey: ["years"] })
  qc.invalidateQueries({ queryKey: ["photos"], refetchType: "none" })
}

const byName = (a: TagRef, b: TagRef) => a.name.localeCompare(b.name, undefined, { sensitivity: "base" })

export function useAddTag(photoId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (name: string) =>
      unwrap(api.POST("/api/photos/{id}/tags", { params: { path: { id: photoId } }, body: { name } })),
    onMutate: async (name) => {
      const snapshot = await cancelPhotoQueries(qc, photoId)
      const lower = name.toLowerCase()
      patchPhoto(qc, photoId, (tags) =>
        tags.some((t) => t.name.toLowerCase() === lower)
          ? tags
          : [...tags, { id: -1, name, source: "user" as const }].sort(byName),
      )
      return { snapshot }
    },
    onSuccess: (tag) => {
      patchPhoto(qc, photoId, (tags) => tags.map((t) => (t.id === -1 ? tag : t)))
    },
    onError: (err, _name, ctx) => {
      restore(qc, ctx?.snapshot)
      toast.error(`Couldn't add tag: ${err.message}`)
    },
    onSettled: () => settleTags(qc),
  })
}

export function useRemoveTag(photoId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (tagId: number) =>
      unwrap(api.DELETE("/api/photos/{id}/tags/{tagID}", { params: { path: { id: photoId, tagID: tagId } } })),
    onMutate: async (tagId) => {
      const snapshot = await cancelPhotoQueries(qc, photoId)
      patchPhoto(qc, photoId, (tags) => tags.filter((t) => t.id !== tagId))
      return { snapshot }
    },
    onError: (err, _id, ctx) => {
      restore(qc, ctx?.snapshot)
      toast.error(`Couldn't remove tag: ${err.message}`)
    },
    onSettled: () => settleTags(qc),
  })
}

export function useBulkTag() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: { photo_ids: string[]; add?: string[]; remove?: number[] }) =>
      unwrap(api.POST("/api/photos/tags", { body })),
    onSuccess: (_data, { photo_ids, add }) => {
      const n = photo_ids.length
      const what = add?.length ? `Tagged ${n} photo${n === 1 ? "" : "s"}` : `Updated ${n} photo${n === 1 ? "" : "s"}`
      toast.success(what)
      qc.invalidateQueries({ queryKey: ["tags"] })
      qc.invalidateQueries({ queryKey: ["years"] })
      qc.invalidateQueries({ queryKey: ["photos"] }) // tag ids for new names are only known after a refetch
      photo_ids.forEach((id) => qc.invalidateQueries({ queryKey: ["photo", id] }))
    },
    onError: (err) => toast.error(`Couldn't update tags: ${err.message}`),
  })
}

export function useRenameTag() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, name }: { id: number; name: string }) =>
      unwrap(api.PATCH("/api/tags/{id}", { params: { path: { id } }, body: { name } })),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["tags"] })
      qc.invalidateQueries({ queryKey: ["photos"] })
      qc.invalidateQueries({ queryKey: ["photo"] })
    },
  })
}

export function useDeleteTag() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: number) => unwrap(api.DELETE("/api/tags/{id}", { params: { path: { id } } })),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["tags"] })
      qc.invalidateQueries({ queryKey: ["years"] })
      qc.invalidateQueries({ queryKey: ["photos"] })
      qc.invalidateQueries({ queryKey: ["photo"] })
    },
    onError: (err) => toast.error(`Couldn't delete tag: ${err.message}`),
  })
}

// --- Albums -----------------------------------------------------------------

export function useAlbums() {
  return useQuery({
    queryKey: ["albums"],
    queryFn: async ({ signal }) => (await unwrap(api.GET("/api/albums", { signal }))).albums,
  })
}

export function useAlbum(id: string | undefined) {
  return useQuery({
    queryKey: ["albums", id],
    queryFn: ({ signal }) => unwrap(api.GET("/api/albums/{id}", { params: { path: { id: id! } }, signal })),
    enabled: !!id,
  })
}

/** Puts a changed album in the caches, and marks the album list stale. */
function storeAlbum(qc: QueryClient, album: Album) {
  qc.setQueryData(["albums", album.id], album)
  qc.invalidateQueries({ queryKey: ["albums"], exact: true })
}

export function useCreateAlbum() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: { name: string; description?: string }) => unwrap(api.POST("/api/albums", { body })),
    onSuccess: (album) => storeAlbum(qc, album),
    onError: (err) => toast.error(`Couldn't create the album: ${err.message}`),
  })
}

export function useUpdateAlbum(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: { name?: string; description?: string; cover_photo_id?: string }) =>
      unwrap(api.PATCH("/api/albums/{id}", { params: { path: { id } }, body })),
    onSuccess: (album) => storeAlbum(qc, album),
    onError: (err) => toast.error(`Couldn't update the album: ${err.message}`),
  })
}

export function useDeleteAlbum() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => unwrap(api.DELETE("/api/albums/{id}", { params: { path: { id } } })),
    onSuccess: (_data, id) => {
      qc.removeQueries({ queryKey: ["albums", id] })
      qc.invalidateQueries({ queryKey: ["albums"] })
      qc.invalidateQueries({ queryKey: ["photo"] })
    },
    onError: (err) => toast.error(`Couldn't delete the album: ${err.message}`),
  })
}

/** Which photos to add to an album: these ids, or every photo matching the filters. */
export type AlbumTarget = { ids: string[] } | { filters: Filters }

export function useAddToAlbum() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ albumId, target }: { albumId: string; target: AlbumTarget }) => {
      const body = "ids" in target ? { photo_ids: target.ids } : deleteBody(target)
      return unwrap(api.POST("/api/albums/{id}/photos", { params: { path: { id: albumId } }, body }))
    },
    onSuccess: (res, { target }) => {
      storeAlbum(qc, res.album)
      qc.invalidateQueries({ queryKey: ["photos"], refetchType: "none" })
      if ("ids" in target) target.ids.forEach((id) => qc.invalidateQueries({ queryKey: ["photo", id] }))
      const skipped = "ids" in target ? target.ids.length - res.added : 0
      toast.success(
        `Added ${plural(res.added, "photo")} to ${res.album.name}` + (skipped ? ` (${skipped} already in it)` : ""),
      )
    },
    onError: (err) => toast.error(`Couldn't add to the album: ${err.message}`),
  })
}

export function useRemoveFromAlbum(albumId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (ids: string[]) =>
      unwrap(api.POST("/api/albums/{id}/photos/remove", { params: { path: { id: albumId } }, body: { photo_ids: ids } })),
    onSuccess: (res, ids) => {
      storeAlbum(qc, res.album)
      qc.invalidateQueries({ queryKey: ["photos"] })
      qc.invalidateQueries({ queryKey: ["years"] })
      ids.forEach((id) => qc.invalidateQueries({ queryKey: ["photo", id] }))
      toast.success(`Removed ${plural(res.removed, "photo")} from ${res.album.name}`)
    },
    onError: (err) => toast.error(`Couldn't remove from the album: ${err.message}`),
  })
}
