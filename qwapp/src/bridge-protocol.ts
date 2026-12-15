export const SITE_ORIGIN = "http://127.0.0.1:3000"
export const SITE_URL = `${SITE_ORIGIN}/?embed=1`

/** Dev iframe may resolve to localhost even when opened via 127.0.0.1. */
export function isAllowedSiteOrigin(origin: string): boolean {
  if (origin === SITE_ORIGIN || origin === "http://localhost:3000") return true
  try {
    const url = new URL(origin)
    return (url.hostname === "127.0.0.1" || url.hostname === "localhost") && url.protocol === "http:" && (url.port === "3000" || url.port === "")
  } catch {
    return false
  }
}

export const QWAPP_ACTION_TYPE = "mfn/canvas-action"
export const QWAPP_RESULT_TYPE = "mfn/canvas-result"
export const QWAPP_READY_TYPE = "mfn/canvas-ready"
export const QWAPP_UNREADY_TYPE = "mfn/canvas-unready"
export const QWAPP_PING_TYPE = "mfn/canvas-ping"
export const QWAPP_PONG_TYPE = "mfn/canvas-pong"
