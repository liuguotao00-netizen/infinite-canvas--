import { NODE_REFERENCE_FIELDS, NODE_REFERENCE_MENTION_PATTERN } from "./generation-contract.generated";

export type NodeReferencePurpose = "all" | "delete" | "dependency";

type ReferenceField = (typeof NODE_REFERENCE_FIELDS)[number];

type NodeWithMetadata = { id?: string; metadata?: unknown };

function matchesPurpose(field: ReferenceField, purpose: NodeReferencePurpose) {
    if (purpose === "all") return true;
    if (purpose === "delete") return field.blocksDelete;
    return field.dependsOn;
}

function pathValue(node: unknown, path: string): unknown {
    let current: unknown = node;
    for (const segment of path.split(".")) {
        if (!current || typeof current !== "object" || Array.isArray(current)) return undefined;
        current = (current as Record<string, unknown>)[segment];
    }
    return current;
}

function fieldKeys(field: ReferenceField): readonly string[] {
    return "keys" in field && Array.isArray(field.keys) ? field.keys : [];
}

function mentionIds(text: string): string[] {
    const ids: string[] = [];
    for (const match of text.matchAll(new RegExp(NODE_REFERENCE_MENTION_PATTERN, "g"))) {
        if (match[1]) ids.push(match[1]);
    }
    return ids;
}

function fieldIds(value: unknown, field: ReferenceField): string[] {
    if (field.shape === "value") return typeof value === "string" && value ? [value] : [];
    if (field.shape === "list") {
        return Array.isArray(value) ? value.filter((item): item is string => typeof item === "string" && item.length > 0) : [];
    }
    if (field.shape === "records") {
        if (!Array.isArray(value)) return [];
        const keys = fieldKeys(field);
        return value.flatMap((item) => {
            if (!item || typeof item !== "object" || Array.isArray(item)) return [];
            const record = item as Record<string, unknown>;
            return keys.flatMap((key) => (typeof record[key] === "string" && record[key] ? [record[key] as string] : []));
        });
    }
    if (field.shape === "mentions") return typeof value === "string" ? mentionIds(value) : [];
    return [];
}

function jsonContainsString(value: unknown, targetId: string): boolean {
    if (typeof value === "string") return value === targetId;
    if (Array.isArray(value)) return value.some((item) => jsonContainsString(item, targetId));
    if (value && typeof value === "object") return Object.values(value as Record<string, unknown>).some((item) => jsonContainsString(item, targetId));
    return false;
}

/** 按统一节点引用契约提取引用节点 ID（字段与出现顺序去重）；jsonContains 仅参与目标匹配。 */
export function nodeReferencedIds(node: NodeWithMetadata, purpose: NodeReferencePurpose = "all"): string[] {
    const ids: string[] = [];
    const seen = new Set<string>();
    for (const field of NODE_REFERENCE_FIELDS) {
        if (!matchesPurpose(field, purpose) || field.shape === "jsonContains") continue;
        for (const id of fieldIds(pathValue(node, field.path), field)) {
            if (!id || seen.has(id)) continue;
            seen.add(id);
            ids.push(id);
        }
    }
    return ids;
}

/** 判断节点是否在指定用途下引用了 targetId；删除保护、历史保护与依赖分析共用同一契约。 */
export function nodeReferencesNode(node: NodeWithMetadata, targetId: string, purpose: NodeReferencePurpose = "all"): boolean {
    if (!targetId) return false;
    for (const field of NODE_REFERENCE_FIELDS) {
        if (!matchesPurpose(field, purpose)) continue;
        const value = pathValue(node, field.path);
        if (value === undefined) continue;
        if (field.shape === "jsonContains") {
            if (jsonContainsString(value, targetId)) return true;
            continue;
        }
        if (fieldIds(value, field).includes(targetId)) return true;
    }
    return false;
}
