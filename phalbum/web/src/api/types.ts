import type { components } from "./schema"

type Schemas = components["schemas"]
export type Photo = Schemas["Photo"]
export type PhotoDetail = Schemas["PhotoDetail"]
export type PhotoList = Schemas["PhotoList"]
export type Tag = Schemas["Tag"]
export type TagRef = Schemas["TagRef"]
export type YearCount = Schemas["YearCount"]
export type Album = Schemas["Album"]
export type AlbumRef = Schemas["AlbumRef"]
export type AlbumManifest = Schemas["AlbumManifest"]
export type ManifestPhoto = Schemas["ManifestPhoto"]
