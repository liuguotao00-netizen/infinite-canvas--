import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, test, vi } from "vitest";

import { CanvasInteractionForm } from "./canvas-interaction-form";

describe("CanvasInteractionForm", () => {
    test("结构化输入按字段 ID 提交答案", async () => {
        const onSubmit = vi.fn();
        render(<CanvasInteractionForm
            projectId="p1"
            form={{ id: "f1", version: 1, state: "waiting_input", expires: "2030-01-01T00:00:00Z", fields: [{ id: "title", label: "标题", kind: "text" }] }}
            pending={false}
            onSubmit={onSubmit}
            onReject={vi.fn()}
        />);
        fireEvent.change(screen.getByRole("textbox"), { target: { value: "洗衣粉广告" } });
        fireEvent.click(screen.getByRole("button", { name: "提交回答" }));
        await waitFor(() => expect(onSubmit).toHaveBeenCalledWith({ title: "洗衣粉广告" }));
    });

    test("选择题渲染题目与选项并提交单选字段", async () => {
        const onSubmit = vi.fn();
        render(<CanvasInteractionForm
            projectId="p1"
            form={{ id: "f1", version: 1, state: "waiting_input", expires: "2030-01-01T00:00:00Z", fields: [{ id: "selling_point", label: "主打哪个卖点？", kind: "single", options: ["强力去渍", "长效留香"] }] }}
            pending={false}
            onSubmit={onSubmit}
            onReject={vi.fn()}
        />);
        expect(screen.getByText("主打哪个卖点？")).toBeTruthy();
        expect(screen.getByText("强力去渍")).toBeTruthy();
        expect(screen.getByText("长效留香")).toBeTruthy();
    });

    test("选择题支持自由输入自定义回答", async () => {
        const onSubmit = vi.fn();
        render(<CanvasInteractionForm
            projectId="p1"
            form={{ id: "f1", version: 1, state: "waiting_input", expires: "2030-01-01T00:00:00Z", fields: [{ id: "style", label: "选择视觉风格", kind: "single", options: ["极简科技", "温暖家居"] }] }}
            pending={false}
            onSubmit={onSubmit}
            onReject={vi.fn()}
        />);
        fireEvent.click(screen.getByRole("button", { name: "其他，我想自己输入…" }));
        fireEvent.change(screen.getByRole("textbox", { name: "自定义回答" }), { target: { value: "赛博霓虹夜景" } });
        fireEvent.click(screen.getByRole("button", { name: "提交回答" }));
        await waitFor(() => expect(onSubmit).toHaveBeenCalledWith({ style: "赛博霓虹夜景" }));
    });

    test("混合表单统一采用分步流并支持时长通栏预设与跨步回改", async () => {
        const onSubmit = vi.fn();
        const { container } = render(<CanvasInteractionForm
            projectId="p1"
            form={{
                id: "f2",
                version: 1,
                state: "waiting_input",
                expires: "2030-01-01T00:00:00Z",
                fields: [
                    { id: "duration", label: "成片目标时长（秒）", kind: "number", min: 5, max: 120 },
                    { id: "title", label: "主题", kind: "text" },
                    { id: "tags", label: "卖点标签", kind: "multiple", options: ["护眼", "长续航"] },
                ],
            }}
            pending={false}
            onSubmit={onSubmit}
            onReject={vi.fn()}
        />);
        expect(container.querySelector("select")).toBeNull();
        expect(container.querySelector("fieldset")).toBeNull();

        // 第 1 步：时长数值题渲染通栏选项行，点击 30 秒自动推进到第 2 步
        fireEvent.click(screen.getByRole("button", { name: /30 秒/ }));
        expect(screen.getByText("第 2 / 3 步")).toBeTruthy();
        expect(screen.getByRole("button", { name: "30 秒" })).toBeTruthy();

        // 第 2 步：填写文本并点击「下一步」进入第 3 步
        fireEvent.change(screen.getByRole("textbox", { name: "主题" }), { target: { value: "感应灯" } });
        fireEvent.click(screen.getByRole("button", { name: "下一步" }));
        expect(screen.getByText("第 3 / 3 步")).toBeTruthy();

        // 第 3 步：多选并提交
        fireEvent.click(screen.getByRole("button", { name: /护眼/ }));
        fireEvent.click(screen.getByRole("button", { name: /长续航/ }));
        fireEvent.click(screen.getByRole("button", { name: "提交回答" }));
        await waitFor(() => expect(onSubmit).toHaveBeenCalledWith({ duration: 30, title: "感应灯", tags: ["护眼", "长续航"] }));
    });

    test("数值题支持解析带单位的预设选项字符串（如 15秒 / 30 s）并提交纯数值", async () => {
        const onSubmit = vi.fn();
        render(<CanvasInteractionForm
            projectId="p1"
            form={{
                id: "f-unit",
                version: 1,
                state: "waiting_input",
                expires: "2030-01-01T00:00:00Z",
                fields: [{ id: "len", label: "视频长度", kind: "number", options: ["15秒", "30 s"] }],
            }}
            pending={false}
            onSubmit={onSubmit}
            onReject={vi.fn()}
        />);
        fireEvent.click(screen.getByRole("button", { name: /30 s/ }));
        await waitFor(() => expect(onSubmit).toHaveBeenCalledWith({ len: 30 }));
    });
});
