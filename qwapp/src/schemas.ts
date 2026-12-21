import type { JsonValue } from "@qwenwork/app-sdk"
import { defineSchema } from "@qwenwork/app-sdk/contract"

function readRecord(value: unknown): Record<string, unknown> {
  if (value === null || typeof value !== "object" || Array.isArray(value)) {
    throw new TypeError("需要对象")
  }
  return value as Record<string, unknown>
}

export const emptyInput = defineSchema<Record<string, never>>({
  name: "EmptyInput",
  jsonSchema: {
    type: "object",
    properties: {},
    additionalProperties: false,
  },
  parse(value) {
    const record = readRecord(value)
    if (Object.keys(record).length !== 0) throw new TypeError("需要空对象")
    return {}
  },
})

export const objectInput = defineSchema<Record<string, unknown>>({
  name: "CanvasToolInput",
  jsonSchema: {
    type: "object",
    additionalProperties: true,
  },
  parse(value) {
    return readRecord(value)
  },
})

export const toolResult = defineSchema<Record<string, unknown>>({
  name: "CanvasToolResult",
  jsonSchema: {
    type: "object",
    properties: { ok: { type: "boolean" } },
    required: ["ok"],
    additionalProperties: true,
  } as Record<string, JsonValue>,
  parse(value) {
    const record = readRecord(value)
    if (typeof record.ok !== "boolean") throw new TypeError("结果必须包含 ok")
    return record
  },
})

export type ActionRequest = {
  requestId: string
  token: string
  name: string
  arguments: Record<string, unknown>
}

export const dequeueOutput = defineSchema<{
  pending: boolean
  requestId?: string
  token?: string
  name?: string
  arguments?: Record<string, unknown>
}>({
  name: "DequeueOutput",
  jsonSchema: {
    type: "object",
    properties: {
      pending: { type: "boolean" },
      requestId: { type: "string" },
      token: { type: "string" },
      name: { type: "string" },
      arguments: { type: "object", additionalProperties: true },
    },
    required: ["pending"],
    additionalProperties: false,
  } as Record<string, JsonValue>,
  parse(value) {
    const record = readRecord(value)
    if (typeof record.pending !== "boolean") throw new TypeError("pending 无效")
    if (!record.pending) return { pending: false }
    if (typeof record.requestId !== "string" || !record.requestId) throw new TypeError("requestId 无效")
    if (typeof record.token !== "string" || !record.token) throw new TypeError("token 无效")
    if (typeof record.name !== "string" || !record.name) throw new TypeError("name 无效")
    const args = record.arguments
    return {
      pending: true,
      requestId: record.requestId,
      token: record.token,
      name: record.name,
      arguments: args && typeof args === "object" && !Array.isArray(args) ? args as Record<string, unknown> : {},
    }
  },
})

export const actionRequest = defineSchema<ActionRequest>({
  name: "ActionRequest",
  jsonSchema: {
    type: "object",
    properties: {
      requestId: { type: "string", minLength: 1 },
      token: { type: "string", minLength: 1 },
      name: { type: "string", minLength: 1 },
      arguments: { type: "object", additionalProperties: true },
    },
    required: ["requestId", "token", "name", "arguments"],
    additionalProperties: false,
  },
  parse(value) {
    const record = readRecord(value)
    if (typeof record.requestId !== "string" || !record.requestId) throw new TypeError("requestId 无效")
    if (typeof record.token !== "string" || !record.token) throw new TypeError("token 无效")
    if (typeof record.name !== "string" || !record.name) throw new TypeError("name 无效")
    const args = record.arguments
    if (!args || typeof args !== "object" || Array.isArray(args)) throw new TypeError("arguments 必须是对象")
    return { requestId: record.requestId, token: record.token, name: record.name, arguments: args as Record<string, unknown> }
  },
})

export type ActionReport = {
  requestId: string
  token: string
  ok: boolean
  payload?: Record<string, unknown>
  error?: string
}

export const actionReport = defineSchema<ActionReport>({
  name: "ActionReport",
  jsonSchema: {
    type: "object",
    properties: {
      requestId: { type: "string", minLength: 1 },
      token: { type: "string", minLength: 1 },
      ok: { type: "boolean" },
      payload: { type: "object", additionalProperties: true },
      error: { type: "string" },
    },
    required: ["requestId", "token", "ok"],
    additionalProperties: false,
  },
  parse(value) {
    const record = readRecord(value)
    if (typeof record.requestId !== "string" || !record.requestId) throw new TypeError("requestId 无效")
    if (typeof record.token !== "string" || !record.token) throw new TypeError("token 无效")
    if (typeof record.ok !== "boolean") throw new TypeError("ok 无效")
    return {
      requestId: record.requestId,
      token: record.token,
      ok: record.ok,
      ...(record.payload && typeof record.payload === "object" && !Array.isArray(record.payload)
        ? { payload: record.payload as Record<string, unknown> } : {}),
      ...(typeof record.error === "string" ? { error: record.error } : {}),
    }
  },
})

export const canvasReadyInput = defineSchema<{ projectId: string }>({
  name: "CanvasReadyInput",
  jsonSchema: {
    type: "object",
    properties: { projectId: { type: "string", minLength: 1 } },
    required: ["projectId"],
    additionalProperties: false,
  },
  parse(value) {
    const record = readRecord(value)
    if (typeof record.projectId !== "string" || !record.projectId) throw new TypeError("projectId 无效")
    return { projectId: record.projectId }
  },
})

export const okOutput = defineSchema<{ ok: true }>({
  name: "OkOutput",
  jsonSchema: {
    type: "object",
    properties: { ok: { type: "boolean", const: true } },
    required: ["ok"],
    additionalProperties: false,
  },
  parse() {
    return { ok: true }
  },
})
