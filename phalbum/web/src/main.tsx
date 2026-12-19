import { StrictMode } from "react"
import { createRoot } from "react-dom/client"

import { App } from "./app"
import { registerDownloadWorker } from "./lib/download"
import "./index.css"

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
)

registerDownloadWorker()
