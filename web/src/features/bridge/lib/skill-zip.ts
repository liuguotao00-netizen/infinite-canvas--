import { saveAs } from "file-saver";

import { apiGet } from "@/shared/api/client";
import { createZip } from "@/shared/lib/zip";
import type { BridgeSkillBundlePayload } from "./types";

const SKILL_BUNDLE_ENDPOINT = "/api/bridge/download/skill-bundle.json";

/**
 * 从后端权威单源端点拉取 mfn-bridge 多文件 Skill Pack（含动态注入当前站点 Origin 的 SKILL.md 与 references/*.md）。
 */
export async function fetchBridgeSkillBundle(signal?: AbortSignal): Promise<BridgeSkillBundlePayload> {
    return apiGet<BridgeSkillBundlePayload>(SKILL_BUNDLE_ENDPOINT, undefined, signal);
}

/**
 * 从后端 Skill Pack 负载中提取主入口 `SKILL.md` 文本（供在线预览与复制）。
 */
export function extractBridgeSkillMarkdown(bundle: BridgeSkillBundlePayload | null | undefined): string {
    if (!bundle?.files?.length) return "";
    const exact = bundle.files.find((file) => file.path === "SKILL.md");
    return exact?.content ?? bundle.files[0]?.content ?? "";
}

/**
 * 将后端权威 Skill Pack 负载转换为 ZIP 打包条目列表（补齐 `.version` 便于离线校验）。
 */
export function buildBridgeSkillZipEntries(bundle: BridgeSkillBundlePayload): Array<{ name: string; data: string }> {
    const rootName = (bundle.name || "mfn-bridge").trim().replace(/^\/+|\/+$/g, "") || "mfn-bridge";
    const entries: Array<{ name: string; data: string }> = [];
    let hasVersionFile = false;

    for (const file of bundle.files || []) {
        const cleanPath = String(file.path || "").trim().replace(/^\/+/, "");
        if (!cleanPath || cleanPath.includes("..")) continue;
        if (cleanPath === ".version") hasVersionFile = true;
        entries.push({
            name: `${rootName}/${cleanPath}`,
            data: String(file.content ?? ""),
        });
    }

    if (!hasVersionFile && bundle.version) {
        entries.push({
            name: `${rootName}/.version`,
            data: `${bundle.version}\n`,
        });
    }

    return entries;
}

/**
 * 从后端权威端点 `GET /api/bridge/download/skill-bundle.json` 动态拉取并打包 `mfn-bridge-skill.zip` 触发下载。
 */
export async function downloadBridgeSkillZip(signal?: AbortSignal): Promise<BridgeSkillBundlePayload> {
    const bundle = await fetchBridgeSkillBundle(signal);
    const entries = buildBridgeSkillZipEntries(bundle);
    if (entries.length === 0) {
        throw new Error("技能包内容为空，无法生成压缩包");
    }
    const blob = await createZip(entries);
    saveAs(blob, "mfn-bridge-skill.zip");
    return bundle;
}
