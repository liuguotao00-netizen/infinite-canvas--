import { provideAgent, provideAgentContext } from "./agent-definition.js"
import { defineAppMain } from "@qwenwork/app-sdk/main"
import { CanvasAppContract } from "./contracts.js"
import { canvasTools } from "./canvas-tools.js"
import {
  dequeueAction,
  markCanvasReady,
  markCanvasUnready,
  resolvePending,
  setUiPublisher,
} from "./invoke.js"

declare const qw: import("@qwenwork/app-sdk/api").QwenWorkAppApi<"main">

export default defineAppMain({
  provideAgent,
  provideAgentContext,
  contract: CanvasAppContract,
  tools: canvasTools,
  commands: {
    async reportActionResult(input) {
      resolvePending(input)
      return { ok: true as const }
    },
    async dequeueAction() {
      return dequeueAction()
    },
    async canvasReady(input) {
      markCanvasReady(input.projectId)
      qw.logger.info("Canvas iframe ready", { projectId: input.projectId })
      return { ok: true as const }
    },
    async canvasUnready() {
      markCanvasUnready()
      return { ok: true as const }
    },
  },
  onActivate(context) {
    setUiPublisher(context.ui)
    context.logger.info("MfnCanvas App Main activated", {
      mainInstanceId: context.identity.mainInstanceId,
    })
  },
  onDeactivate(context) {
    setUiPublisher(undefined)
    markCanvasUnready()
    context.logger.info("MfnCanvas App Main deactivated", {
      mainInstanceId: context.identity.mainInstanceId,
      reason: context.reason,
    })
  },
})
