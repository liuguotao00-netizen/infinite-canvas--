import { registerPlugin } from "../plugin-registry";
import { PLUGIN_API_VERSION, type PluginManifest, type RegisteredPlugin } from "@/shared/types/plugin-types";
import { RUNNINGHUB_PLUGIN_ID } from "@/shared/lib/workflow-plugin";



function workflowContributions(providerId: string, label: string) {
    return (["image", "video", "audio"] as const).map((capability) => ({
        id: `${providerId}-${capability}`,
        label: `${label} · ${{ image: "图片", video: "视频", audio: "音频" }[capability]}`,
        providerId,
        capability,
        parameters: [],
    }));
}

const runningHubManifest: PluginManifest = {
        id: RUNNINGHUB_PLUGIN_ID,
        name: "RunningHub 工作流",
        version: "1.0.0",
        publishedAt: "2026-08-25",
        updatedAt: "2026-08-25",
        apiVersion: PLUGIN_API_VERSION,
        description: "在画布中拉取并执行 RunningHub Workflow 与 App，按工作流字段生成图片、视频和音频。",
        documentation:
            "# RunningHub 工作流\n\n该插件把 RunningHub 的 Workflow / App 接入画布工作流节点。API Key、工作流参数和字段映射由宿主安全保存并提交，插件本身不接触密钥。\n\n工作流节点选择 RunningHub 渠道后，所需的 API Key 在管理端「渠道」中配置，工作流参数在画布工作流节点内填写并提交。",
        author: "内置工作流",
        surfaces: ["node"],
        permissions: ["generation.run", "external.open"],
        trusted: true,
        runtime: { backend: "trusted-backend", web: "trusted-backend" },
        contributes: { workflows: workflowContributions(RUNNINGHUB_PLUGIN_ID, "RunningHub") },
};

/** 显式注册 RunningHub 工作流内置插件（由 registerBuiltinPlugins 统一调用）。 */
export function registerRunningHubPlugin() {
    registerPlugin({ manifest: runningHubManifest } satisfies RegisteredPlugin);
}
