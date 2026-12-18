export function teamIdFromPath(pathname: string) {
    const match = pathname.match(/^\/teams\/([^/]+)(?:\/|$)/);
    return match?.[1] ? decodeURIComponent(match[1]) : undefined;
}

/** 当前页团队 ID；SPA 切换时按 location 即时读取。 */
export function currentWorkspaceTeamId(pathname?: string) {
    const path = pathname ?? (typeof window === "undefined" ? "" : window.location.pathname);
    return teamIdFromPath(path);
}

export function workspacePath(path: string, teamId = currentWorkspaceTeamId()) {
    return teamId ? `/teams/${encodeURIComponent(teamId)}${path}` : path;
}

export function workspacePagePath(pathname: string) {
    return pathname.replace(/^\/teams\/[^/]+(?=\/|$)/, "") || "/";
}

export function workspaceApiPath(path: string, teamId = currentWorkspaceTeamId(), method = "get") {
    if (!teamId) return path;
    const prefix = path.startsWith("/api/v1") ? "/api/v1" : "";
    const rest = prefix ? path.slice("/api/v1".length) || "/" : path;
    if (/^\/(?:teams|team-invitations|auth|site-traffic|diagnostics)(?:\/|$)/.test(rest)) return path;
    if (method.toLowerCase() === "get" && /^\/(?:features|(?:public\/)?appearance|model-catalog|channels\/system|announcements|settings\/prompt-templates|plugins(?:\/catalog|\/status)?|workbench\/tools)(?:\?|$)/.test(rest)) return path;
    if (method.toLowerCase() === "post" && /^\/(?:model-catalog|models\/[^/]+)\/quote$/.test(rest)) return path;
    if (/^\/(?:canvas-projects|user-data)(?:\/|\?|$)/.test(rest)) return `${prefix}/teams/${encodeURIComponent(teamId)}/workspace${rest}`;
    if (/^\/(?:assets|asset-folders|resources|tasks)(?:\/|\?|$)/.test(rest)) throw new Error("此功能尚未在当前团队空间开放");
    return path;
}

export function isSpatialWorkbenchPath(pathname: string) {
    const canvasEditor = /^\/canvas\/[^/]+(?:\/|$)/.test(workspacePagePath(pathname));
    return !canvasEditor && !pathname.startsWith("/admin");
}
