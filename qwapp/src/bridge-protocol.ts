/** 生产站点 origin（勿带尾斜杠），与千问 `frameDomains` 一致。 */
export const PRODUCTION_SITE_ORIGIN = "https://ai.meifannao.cn"

/** QWAPP View iframe 默认加载的生产地址。本地联调请临时改回 `http://127.0.0.1:3000` 后重打 `.qwapp`。 */
export const SITE_ORIGIN = PRODUCTION_SITE_ORIGIN
export const SITE_URL = `${SITE_ORIGIN}/?embed=1`

/** 只接受当前构建声明的站点 origin。 */
export function isAllowedSiteOrigin(origin: string): boolean {
  if (origin === SITE_ORIGIN) return true
  try {
    return new URL(origin).origin === SITE_ORIGIN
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
