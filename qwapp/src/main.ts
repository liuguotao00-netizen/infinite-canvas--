import type {} from "@ali/qwenwork-app-desktop-sdk/globals/qw/main"
import { defineAppMain } from "@ali/qwenwork-app-desktop-sdk/main"

import { MfnCanvasContract } from "./app-contract.js"

/** Portal 壳：业务在 View iframe 内，Main 仅保持安装生命周期。 */
export default defineAppMain({
  contract: MfnCanvasContract,
  commands: {
    async "portal.ping"(_input, _context) {
      return { ok: true, appId: "com.meifannao.canvas" }
    },
  },
  onActivate(context) {
    qw.logger.info("mfncanvas portal main activated", {
      mainInstanceId: context.identity.mainInstanceId,
    })
  },
})
