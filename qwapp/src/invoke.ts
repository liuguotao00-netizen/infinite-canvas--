import { randomUUID } from "node:crypto"
import type { AppMainUiPublisher, AppToolContext } from "@qwenwork/app-sdk/main"
import type { CanvasAppContract } from "./contracts.js"
import type { ActionRequest } from "./schemas.js"

declare const qw: import("@qwenwork/app-sdk/api").QwenWorkAppApi<"main">

const READ_TIMEOUT_MS = 30_000
const WRITE_TIMEOUT_MS = 60_000
const GENERATE_TIMEOUT_MS = 300_000

type Pending = {
  request: ActionRequest
  resolve: (value: Record<string, unknown>) => void
  reject: (error: Error) => void
  timer: ReturnType<typeof setTimeout>
}

const pending = new Map<string, Pending>()
const actionQueue: string[] = []
let uiPublisher: AppMainUiPublisher<typeof CanvasAppContract.events> | undefined
let canvasProjectId: string | undefined
let lastCanvasSummary = ""

export function setUiPublisher(publisher: AppMainUiPublisher<typeof CanvasAppContract.events> | undefined): void {
  uiPublisher = publisher
}

export function markCanvasReady(projectId: string): void {
  canvasProjectId = projectId
}

export function markCanvasUnready(): void {
  canvasProjectId = undefined
}

export function cacheCanvasSummary(text: string): void {
  lastCanvasSummary = text
}

export function readCachedCanvasSummary(): string {
  return lastCanvasSummary
}

function removeQueuedRequest(requestId: string): void {
  const index = actionQueue.indexOf(requestId)
  if (index >= 0) actionQueue.splice(index, 1)
}

export function dequeueAction(): {
  pending: boolean
  requestId?: string
  token?: string
  name?: string
  arguments?: Record<string, unknown>
} {
  for (const requestId of actionQueue) {
    const item = pending.get(requestId)
    if (!item) continue
    return {
      pending: true,
      requestId: item.request.requestId,
      token: item.request.token,
      name: item.request.name,
      arguments: item.request.arguments,
    }
  }
  return { pending: false }
}

export function resolvePending(report: {
  requestId: string
  token: string
  ok: boolean
  payload?: Record<string, unknown>
  error?: string
}): void {
  const item = pending.get(report.requestId)
  if (!item) return
  if (item.request.token !== report.token) {
    qw.logger.warn("Canvas action result token mismatch", { requestId: report.requestId })
    return
  }
  pending.delete(report.requestId)
  removeQueuedRequest(report.requestId)
  clearTimeout(item.timer)
  if (!report.ok) {
    item.reject(new Error(report.error || (typeof report.payload?.message === "string" ? report.payload.message : "画布工具执行失败")))
    return
  }
  const payload = report.payload ?? { ok: true }
  item.resolve(payload)
}

function timeoutMs(kind: "read" | "write" | "generate"): number {
  if (kind === "generate") return GENERATE_TIMEOUT_MS
  if (kind === "write") return WRITE_TIMEOUT_MS
  return READ_TIMEOUT_MS
}

export async function invokeCanvasTool(
  name: string,
  args: Record<string, unknown>,
  kind: "read" | "write" | "generate",
  context: AppToolContext,
): Promise<Record<string, unknown>> {
  if (context.session === undefined) {
    throw new Error("这个 Tool 只能由绑定工作台的 Chat 调用。")
  }
  if (!canvasProjectId) {
    throw new Error("当前没有打开的画布。请先在应用里打开一张画布，再让我操作。")
  }
  context.signal.throwIfAborted()
  const requestId = randomUUID()
  const request: ActionRequest = { requestId, token: randomUUID(), name, arguments: args }
  const wait = new Promise<Record<string, unknown>>((resolve, reject) => {
    const timer = setTimeout(() => {
      pending.delete(requestId)
      removeQueuedRequest(requestId)
      reject(new Error("等待画布工具结果超时"))
    }, timeoutMs(kind))
    pending.set(requestId, { request, resolve, reject, timer })
    actionQueue.push(requestId)
    context.signal.addEventListener("abort", () => {
      const item = pending.get(requestId)
      if (!item) return
      pending.delete(requestId)
      removeQueuedRequest(requestId)
      clearTimeout(item.timer)
      item.reject(new Error("画布工具已取消"))
    }, { once: true })
  })
  if (uiPublisher) {
    void uiPublisher.emit("actionRequested", request).catch((error: unknown) => {
      qw.logger.warn("Canvas action event emit failed", {
        name,
        error: error instanceof Error ? error.message : String(error),
      })
    })
  }
  const result = await wait
  if (name === "get_canvas_summary") {
    try {
      cacheCanvasSummary(JSON.stringify(result))
    } catch {
      /* ignore */
    }
  }
  qw.logger.info("Canvas tool finished", {
    name,
    succeeded: result.ok === true,
    projectId: canvasProjectId,
  })
  return result
}
