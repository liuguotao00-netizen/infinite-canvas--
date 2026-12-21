/** 工作流插件身份与启用判断（shared 层，供 API/组件/插件注册共享）。 */
export const RUNNINGHUB_PLUGIN_ID = "runninghub-workflow-provider";

type WorkflowProvider = "runninghub";

function workflowPluginId(_provider: WorkflowProvider) {
    return RUNNINGHUB_PLUGIN_ID;
}

export function workflowProviderPluginEnabled(statuses: Record<string, string>, provider: WorkflowProvider) {
    return statuses[workflowPluginId(provider)] === "enabled";
}
