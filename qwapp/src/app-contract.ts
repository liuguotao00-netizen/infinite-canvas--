import {
  defineAppContract,
  defineCommand,
  defineSchema,
} from "@ali/qwenwork-app-desktop-sdk/contract"

const emptyInput = defineSchema({
  jsonSchema: {
    type: "object",
    properties: {},
    additionalProperties: false,
  },
  parse(value: unknown) {
    if (value == null) return {}
    if (typeof value !== "object" || Array.isArray(value)) {
      throw new Error("invalid input")
    }
    return {}
  },
})

const pingOutput = defineSchema({
  jsonSchema: {
    type: "object",
    properties: {
      ok: { type: "boolean" },
      appId: { type: "string" },
    },
    required: ["ok", "appId"],
    additionalProperties: false,
  },
  parse(value: unknown) {
    if (
      !value ||
      typeof value !== "object" ||
      !("ok" in value) ||
      typeof (value as { ok: unknown }).ok !== "boolean" ||
      !("appId" in value) ||
      typeof (value as { appId: unknown }).appId !== "string"
    ) {
      throw new Error("invalid ping output")
    }
    return value as { ok: boolean; appId: string }
  },
})

export const MfnCanvasContract = defineAppContract({
  id: "com.meifannao.canvas",
  version: "1.0.0",
  commands: {
    "portal.ping": defineCommand({
      summary: "探测 Portal 壳 Main 是否就绪。",
      input: emptyInput,
      output: pingOutput,
    }),
  },
  events: {},
})
