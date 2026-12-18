import assert from "node:assert/strict";
import test from "node:test";

import { currentWorkspaceTeamId, workspaceApiPath } from "./workspace-routes";

test("workspaceApiPath leaves personal canvas paths unchanged", () => {
    assert.equal(workspaceApiPath("/api/v1/canvas-projects/demo", undefined), "/api/v1/canvas-projects/demo");
    assert.equal(workspaceApiPath("/canvas-projects/demo/realtime", undefined), "/canvas-projects/demo/realtime");
});

test("workspaceApiPath rewrites canvas-projects for a team and rejects personal resources", () => {
    assert.equal(workspaceApiPath("/api/v1/canvas-projects/demo/operations", "team-1", "patch"), "/api/v1/teams/team-1/workspace/canvas-projects/demo/operations");
    assert.equal(workspaceApiPath("/canvas-projects/demo/realtime", "team-1"), "/teams/team-1/workspace/canvas-projects/demo/realtime");
    assert.equal(workspaceApiPath("/api/v1/user-data/snapshot", "team-1"), "/api/v1/teams/team-1/workspace/user-data/snapshot");
    assert.throws(() => workspaceApiPath("/api/v1/assets", "team-1"), /尚未在当前团队空间开放/);
});

test("currentWorkspaceTeamId reads team routes and ignores personal canvas", () => {
    assert.equal(currentWorkspaceTeamId("/teams/team-1/canvas/demo"), "team-1");
    assert.equal(currentWorkspaceTeamId("/canvas/demo"), undefined);
});
