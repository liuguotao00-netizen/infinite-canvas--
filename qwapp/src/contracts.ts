import {
  defineAppContract,
  defineCommand,
  defineEvent,
} from "@qwenwork/app-sdk/contract"

import {
  actionReport,
  actionRequest,
  canvasReadyInput,
  dequeueOutput,
  emptyInput,
  okOutput,
} from "./schemas.js"

export const CanvasAppContract = defineAppContract({
  id: "com.mfncanvas.infinite-canvas",
  version: "1.0.0",
  commands: {
    reportActionResult: defineCommand({
      summary: "把 iframe 画布工具执行结果回传给 App Main。",
      input: actionReport,
      output: okOutput,
    }),
    dequeueAction: defineCommand({
      summary: "取出下一条待执行的画布工具请求。没有任务时 pending 为 false。",
      input: emptyInput,
      output: dequeueOutput,
    }),
    canvasReady: defineCommand({
      summary: "当前 iframe 已打开一张画布，可以执行工具。",
      input: canvasReadyInput,
      output: okOutput,
    }),
    canvasUnready: defineCommand({
      summary: "当前 iframe 离开画布页，工具暂时不可用。",
      input: emptyInput,
      output: okOutput,
    }),
  },
  events: {
    actionRequested: defineEvent({
      summary: "千问 Agent 请求在当前打开的画布上执行工具。",
      payload: actionRequest,
    }),
  },
})
