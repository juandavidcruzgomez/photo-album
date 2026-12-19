import path from "node:path"
import { defineConfig } from "vite"

// The download service worker, bundled into one classic script at the root
// of dist/ (no hash: the browser finds it by a fixed URL, and embed.go serves
// root files with Cache-Control: no-cache). Runs after the app's build.
export default defineConfig({
  resolve: { alias: { "@": path.resolve(import.meta.dirname, "src") } },
  publicDir: false,
  build: {
    emptyOutDir: false,
    copyPublicDir: false,
    lib: {
      entry: path.resolve(import.meta.dirname, "src/sw/download-sw.ts"),
      formats: ["iife"],
      name: "downloadSw",
      fileName: () => "download-sw.js",
    },
  },
})
