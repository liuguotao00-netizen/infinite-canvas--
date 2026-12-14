import { apiGet } from "@/services/api/request";
import { AUTH_TOKEN_KEY } from "@/services/api/auth";
import { useUserStore } from "@/stores/use-user-store";
import { RUNNINGHUB_PLUGIN_ID } from "@/lib/plugins/builtin/workflows";
import type { AdminChannelModelBindableProtocol } from "@/services/api/channel-models";
import { fetchPluginRuntimeState } from "@/services/api/plugins";

export const ADMIN_SYSTEM_CHANNEL_SCOPE = "admin.system-channel";
export const USER_CUSTOM_CHANNEL_SCOPE = "user.custom-channel";

export type PluginProviderCatalogRelease = {
    pluginId?: string;
    version?: string;
    sha256?: string;
    current?: boolean;
    create?: string;
    poll?: string;
    imageParameters?: AdminChannelModelBindableProtocol["imageParameters"];
    videoModes?: AdminChannelModelBindableProtocol["videoModes"];
    videoOutputs?: AdminChannelModelBindableProtocol["videoOutputs"];
};

export type PluginProviderCatalogItem = {
    id: string;
    version?: string;
    name: string;
    vendor?: string;
    categories: string[];
    scopes?: string[];
    create?: string;
    poll?: string;
    contentType?: string;
    enabled: boolean;
    unavailableReason?: string;
    imageParameters?: AdminChannelModelBindableProtocol["imageParameters"];
    videoModes?: AdminChannelModelBindableProtocol["videoModes"];
    videoOutputs?: AdminChannelModelBindableProtocol["videoOutputs"];
    textWire?: string;
    releases?: PluginProviderCatalogRelease[];
};

function resolveToken(token?: string) {
    return token || useUserStore.getState().token || (typeof localStorage !== "undefined" ? localStorage.getItem(AUTH_TOKEN_KEY) : "") || "";
}

/** 影策同构：统一插件协议目录。 */
export async function fetchPluginProviderCatalog(scope: string, capability?: string, token?: string) {
    const auth = resolveToken(token);
    const result = await apiGet<{ providers: PluginProviderCatalogItem[] }>(
        "/api/plugins/catalog",
        { scope, ...(capability ? { capability } : {}) },
        auth,
    );
    return result.providers || [];
}

function catalogCurrentRelease(item: PluginProviderCatalogItem) {
    const releases = item.releases || [];
    return releases.find((entry) => entry.current) || releases[0];
}

export function catalogItemToBindableProtocol(item: PluginProviderCatalogItem): AdminChannelModelBindableProtocol {
    const release = catalogCurrentRelease(item);
    return {
        providerId: item.id,
        pluginId: release?.pluginId || item.id,
        label: item.name || item.id,
        capabilities: (item.categories || []).map(String),
        enabled: item.enabled === true && !item.unavailableReason,
        version: release?.version || item.version,
        unavailableReason: item.unavailableReason,
        imageParameters: release?.imageParameters || item.imageParameters,
        videoModes: release?.videoModes || item.videoModes,
        videoOutputs: release?.videoOutputs || item.videoOutputs,
    };
}

function workflowBindableProtocols(statuses: Record<string, string>): AdminChannelModelBindableProtocol[] {
    const rhEnabled = statuses[RUNNINGHUB_PLUGIN_ID] === "enabled";
    const rhReason = rhEnabled ? undefined : "RunningHub 工作流插件未启用";
    return [
        { providerId: "runninghub-workflow-image", pluginId: RUNNINGHUB_PLUGIN_ID, label: "RunningHub 图片工作流", capabilities: ["image"], enabled: rhEnabled, unavailableReason: rhReason },
        { providerId: "runninghub-workflow-video", pluginId: RUNNINGHUB_PLUGIN_ID, label: "RunningHub 视频工作流", capabilities: ["video"], enabled: rhEnabled, unavailableReason: rhReason },
        { providerId: "runninghub-workflow-audio", pluginId: RUNNINGHUB_PLUGIN_ID, label: "RunningHub 音频工作流", capabilities: ["audio"], enabled: rhEnabled, unavailableReason: rhReason },
        { providerId: "comfyui-workflow-image", pluginId: "", label: "ComfyUI 图片工作流", capabilities: ["image"], enabled: true },
        { providerId: "comfyui-workflow-video", pluginId: "", label: "ComfyUI 视频工作流", capabilities: ["video"], enabled: true },
        { providerId: "comfyui-workflow-audio", pluginId: "", label: "ComfyUI 音频工作流", capabilities: ["audio"], enabled: true },
    ];
}

let adminProtocolCatalogRequest: Promise<AdminChannelModelBindableProtocol[]> | undefined;

/**
 * 管理端模型编辑器协议列表：影策同构，会话内只拉一次 catalog；失败不缓存。
 */
export function loadAdminChannelModelProtocols(token?: string) {
    adminProtocolCatalogRequest ??= (async () => {
        const [providers, runtime] = await Promise.all([
            fetchPluginProviderCatalog(ADMIN_SYSTEM_CHANNEL_SCOPE, undefined, token),
            fetchPluginRuntimeState(token),
        ]);
        const fromCatalog = providers
            .filter((item) => item.enabled && !item.unavailableReason)
            .map(catalogItemToBindableProtocol);
        return [...fromCatalog, ...workflowBindableProtocols(runtime.statuses || {})];
    })().catch((error: unknown) => {
        adminProtocolCatalogRequest = undefined;
        throw error;
    });
    return adminProtocolCatalogRequest;
}

export function clearAdminChannelModelProtocolCache() {
    adminProtocolCatalogRequest = undefined;
}
