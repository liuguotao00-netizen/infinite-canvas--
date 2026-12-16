/**
 * 团队空间路由预留（对齐影策 workspaceTeamId）。
 * 未接入团队 UI 前恒为 undefined，getActiveUserScope 保持个人空间。
 */
export const workspaceTeamId: string | undefined = undefined;

export function workspacePath(path: string, teamId = workspaceTeamId) {
    return teamId ? `/teams/${encodeURIComponent(teamId)}${path}` : path;
}
