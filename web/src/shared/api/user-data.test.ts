import { afterAll, afterEach, beforeAll, describe, expect, it } from "vitest";
import { HttpResponse, http } from "msw";
import { setupServer } from "msw/node";

import { renameRemoteCanvasProject } from "./user-data";

const server = setupServer();
const project = {
    id: "p1",
    title: "新名称",
    revision: 2,
    createdAt: "2026-12-20T00:00:00Z",
    updatedAt: "2026-12-20T00:00:00Z",
    nodes: [],
    connections: [],
    chatSessions: [],
    activeChatId: null,
    agentConfig: null,
    autoTitlePending: false,
    backgroundMode: "lines",
    showImageInfo: true,
    viewport: { x: 0, y: 0, k: 1 },
    sidePanel: { open: false, width: 280 },
    agentPanel: { open: false, width: 390 },
};

describe("shared/api/user-data 画布重命名", () => {
    beforeAll(() => server.listen());
    afterAll(() => server.close());
    afterEach(() => server.resetHandlers());

    it("按约定直接 PATCH /api/v1/canvas-projects/:id { title }", async () => {
        let method = "";
        let body: unknown;
        server.use(
            http.patch("*/api/v1/canvas-projects/p1", async ({ request }) => {
                method = request.method;
                body = await request.json();
                return HttpResponse.json({ code: 0, data: { project } });
            }),
        );

        const result = await renameRemoteCanvasProject("p1", " 新名称 ");
        expect(method).toBe("PATCH");
        expect(body).toEqual({ title: "新名称" });
        expect(result.title).toBe("新名称");
    });

    it("拒绝空白标题且不发起请求", async () => {
        await expect(renameRemoteCanvasProject("p1", "   ")).rejects.toMatchObject({ status: 400 });
    });
});
