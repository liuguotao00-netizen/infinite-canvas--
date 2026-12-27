import { Errors } from "typebox/schema";

const MAX_VALIDATION_ISSUES = 8;

function decodePointerSegment(segment) {
    return segment.replace(/~1/g, "/").replace(/~0/g, "~");
}

function pointerToFieldPath(instancePath) {
    if (!instancePath || instancePath === "/") return "";
    const parts = String(instancePath).split("/").slice(1).map(decodePointerSegment);
    let out = "";
    for (const part of parts) {
        if (/^\d+$/.test(part)) {
            out += `[${part}]`;
        } else {
            out = out ? `${out}.${part}` : part;
        }
    }
    return out;
}

function joinFieldPath(base, key) {
    return base ? `${base}.${key}` : key;
}

function mapSchemaError(err) {
    const keyword = String(err?.keyword || "");
    const schemaPath = String(err?.schemaPath || "");
    // typebox/schema 对 additionalProperties: false 同时产出 boolean 子错与父级 additionalProperties 错，跳过冗余子错。
    if (keyword === "boolean" && schemaPath.endsWith("/additionalProperties")) {
        return [];
    }
    const baseField = pointerToFieldPath(err?.instancePath || "");
    const params = err?.params && typeof err.params === "object" ? err.params : {};
    const message = String(err?.message || "参数不符合 Schema 约束");

    switch (keyword) {
        case "required": {
            const missing = Array.isArray(params.requiredProperties) ? params.requiredProperties : [];
            return missing.map((prop) => {
                const field = joinFieldPath(baseField, String(prop));
                return {
                    field,
                    issue: "missing_required",
                    expected: "必填字段",
                    guidance: `请补充 ${field} 后重试`,
                };
            });
        }
        case "additionalProperties": {
            const extras = Array.isArray(params.additionalProperties) ? params.additionalProperties : [];
            return extras.map((prop) => {
                const field = joinFieldPath(baseField, String(prop));
                return {
                    field,
                    issue: "unknown_property",
                    expected: "仅允许 Schema 声明的属性",
                    guidance: `请移除未声明字段 ${field} 后重试`,
                };
            });
        }
        case "type":
            return [{
                field: baseField || "arguments",
                issue: "invalid_type",
                expected: Array.isArray(params.type) ? params.type.join(" | ") : String(params.type || ""),
                guidance: "请按期望类型提供参数",
            }];
        case "enum":
            return [{
                field: baseField || "arguments",
                issue: "invalid_enum",
                expected: Array.isArray(params.allowedValues) ? params.allowedValues.join(" | ") : message,
                guidance: "只能使用列出的允许值",
            }];
        case "const":
            return [{
                field: baseField || "arguments",
                issue: "invalid_value",
                expected: JSON.stringify(params.constValue),
                guidance: "取值必须固定",
            }];
        case "minLength":
            return [{
                field: baseField || "arguments",
                issue: "too_short",
                expected: `至少 ${params.limit} 个字符`,
                guidance: "请补充内容",
            }];
        case "maxLength":
            return [{
                field: baseField || "arguments",
                issue: "too_long",
                expected: `最多 ${params.limit} 个字符`,
                guidance: "请缩短内容",
            }];
        case "minItems":
            return [{
                field: baseField || "arguments",
                issue: "too_few_items",
                expected: `至少 ${params.limit} 项`,
                guidance: "请补充条目",
            }];
        case "maxItems":
            return [{
                field: baseField || "arguments",
                issue: "too_many_items",
                expected: `最多 ${params.limit} 项`,
                guidance: "请拆分或减少条目",
            }];
        case "minimum":
        case "exclusiveMinimum":
        case "maximum":
        case "exclusiveMaximum":
            return [{
                field: baseField || "arguments",
                issue: "invalid_value",
                expected: `${params.comparison || ""} ${params.limit ?? ""}`.trim() || message,
                guidance: "请按取值范围调整数值",
            }];
        default:
            return [{
                field: baseField || "arguments",
                issue: "invalid_value",
                expected: message,
                guidance: message,
            }];
    }
}

// 基于标准 typebox/schema 校验工具 JSON Schema 参数，无手写残缺校验器与硬编码字段特例。
export function validateToolArguments(tool, params) {
    if (params === null || typeof params !== "object" || Array.isArray(params)) {
        return [{ field: "arguments", issue: "invalid_type", expected: "object", guidance: "工具参数必须是 JSON 对象" }];
    }
    const schema = tool?.parameters && typeof tool.parameters === "object"
        ? tool.parameters
        : { type: "object", properties: {} };
    const [ok, rawErrors] = Errors(schema, params);
    if (ok) return [];

    const issues = [];
    const seen = new Set();
    for (const err of rawErrors || []) {
        for (const mapped of mapSchemaError(err)) {
            const key = `${mapped.field}|${mapped.issue}|${mapped.expected}`;
            if (seen.has(key)) continue;
            seen.add(key);
            issues.push(mapped);
            if (issues.length >= MAX_VALIDATION_ISSUES) return issues;
        }
    }
    if (issues.length === 0) {
        issues.push({ field: "arguments", issue: "invalid_arguments", expected: "合法工具参数", guidance: "请按工具 Schema 修正参数" });
    }
    return issues;
}
