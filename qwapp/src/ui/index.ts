import type { QwenWorkUiApi } from "@qwenwork/app-sdk/ui"
import { CanvasAppContract } from "../contracts.js"
import {
  QWAPP_ACTION_TYPE,
  QWAPP_PING_TYPE,
  QWAPP_PONG_TYPE,
  QWAPP_READY_TYPE,
  QWAPP_RESULT_TYPE,
  QWAPP_UNREADY_TYPE,
  SITE_URL,
  isAllowedSiteOrigin,
} from "../bridge-protocol.js"

declare const qw: QwenWorkUiApi

const POLL_MS = 250
const UNREADY_DEBOUNCE_MS = 500
const PING_TIMEOUT_MS = 2_000

const status = document.getElementById("status")
const frame = document.getElementById("site") as HTMLIFrameElement
frame.src = SITE_URL

let openProjectId: string | undefined
let unreadyTimer: number | undefined
let pingTimer: number | undefined
let bridgeOk = false

function setStatus(text: string): void {
  if (status) status.textContent = text
}

function dispatchToFrame(request: { requestId: string; name: string; arguments?: Record<string, unknown> }): void {
  const win = frame.contentWindow
  if (!win) {
    qw.logger.warn("Canvas iframe has no contentWindow", { name: request.name, requestId: request.requestId })
    return
  }
  const args = request.arguments && typeof request.arguments === "object" && !Array.isArray(request.arguments)
    ? request.arguments
    : {}
  setStatus(`正在执行 ${request.name}`)
  win.postMessage({
    type: QWAPP_ACTION_TYPE,
    requestId: request.requestId,
    name: request.name,
    arguments: args,
  }, "*")
}

function pingFrame(): void {
  const win = frame.contentWindow
  if (!win) return
  bridgeOk = false
  win.postMessage({ type: QWAPP_PING_TYPE }, "*")
  window.clearTimeout(pingTimer)
  pingTimer = window.setTimeout(() => {
    if (bridgeOk || !openProjectId) return
    setStatus("画布已打开，但父页面无法把工具发给站点（桥未通）")
    qw.logger.error("Canvas iframe did not pong tool ping")
  }, PING_TIMEOUT_MS)
}

void (async () => {
  const controller = new AbortController()
  const applyTheme = (theme: "light" | "dark") => {
    document.documentElement.dataset.theme = theme
  }
  applyTheme(qw.ui.theme.get())
  const unsubscribeTheme = qw.ui.theme.onChange(applyTheme)

  try {
    const client = await qw.app.connect(CanvasAppContract, { signal: controller.signal })
    setStatus("已连接应用，等待打开画布")

    const subscription = await client.events.on("actionRequested", request => {
      dispatchToFrame(request)
    }, { signal: controller.signal })

    qw.ui.ready()

    const poll = window.setInterval(() => {
      if (controller.signal.aborted) return
      void client.commands.dequeueAction({}).then(next => {
        if (!next.pending || !next.requestId || !next.name) return
        dispatchToFrame({
          requestId: next.requestId,
          name: next.name,
          arguments: next.arguments,
        })
      }).catch((error: unknown) => {
        qw.logger.warn("dequeueAction failed", {
          error: error instanceof Error ? error.message : String(error),
        })
      })
    }, POLL_MS)

    window.addEventListener("message", event => {
      if (!isAllowedSiteOrigin(event.origin)) return
      const data = event.data as {
        type?: string
        requestId?: string
        ok?: boolean
        payload?: Record<string, unknown>
        error?: string
        projectId?: string
      }
      if (data.type === QWAPP_PONG_TYPE) {
        bridgeOk = true
        window.clearTimeout(pingTimer)
        setStatus("画布已打开")
        return
      }
      if (data.type === QWAPP_READY_TYPE && typeof data.projectId === "string") {
        window.clearTimeout(unreadyTimer)
        unreadyTimer = undefined
        openProjectId = data.projectId
        setStatus("画布已打开")
        void client.commands.canvasReady({ projectId: data.projectId })
        pingFrame()
        return
      }
      if (data.type === QWAPP_UNREADY_TYPE) {
        if (data.projectId && openProjectId && data.projectId !== openProjectId) return
        window.clearTimeout(unreadyTimer)
        unreadyTimer = window.setTimeout(() => {
          openProjectId = undefined
          bridgeOk = false
          setStatus("当前没有打开的画布")
          void client.commands.canvasUnready({})
        }, UNREADY_DEBOUNCE_MS)
        return
      }
      if (data.type === QWAPP_RESULT_TYPE && typeof data.requestId === "string" && typeof data.ok === "boolean") {
        void client.commands.reportActionResult({
          requestId: data.requestId,
          ok: data.ok,
          ...(data.payload ? { payload: data.payload } : {}),
          ...(data.error ? { error: data.error } : {}),
        })
      }
    })

    window.addEventListener("pagehide", () => {
      window.clearInterval(poll)
      window.clearTimeout(unreadyTimer)
      window.clearTimeout(pingTimer)
      void subscription.close()
      unsubscribeTheme()
      client.close()
    }, { once: true })
  } catch (error) {
    setStatus(error instanceof Error ? error.message : "连接失败")
    qw.logger.error("Unable to connect MfnCanvas view", {
      error: error instanceof Error ? error.message : String(error),
    })
  }
})()
