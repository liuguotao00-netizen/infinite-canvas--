// @vitest-environment jsdom
import { cloneElement, type ReactElement, type ReactNode } from "react";
import { afterEach, describe, expect, test, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";

vi.mock("antd", async () => {
    const actual = await vi.importActual<typeof import("antd")>("antd");
    return {
        ...actual,
        Popover: ({
            open,
            onOpenChange,
            content,
            children,
        }: {
            open?: boolean;
            onOpenChange?: (next: boolean) => void;
            content?: ReactNode;
            children: ReactElement<{ onClick?: (event: unknown) => void }>;
        }) => (
            <div>
                {cloneElement(children, {
                    onClick: (event: unknown) => {
                        children.props.onClick?.(event);
                        onOpenChange?.(!open);
                    },
                })}
                {open ? content : null}
            </div>
        ),
    };
});

import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { CanvasNodeType } from "@/shared/types/canvas";
import { CanvasFloatingNav } from "./canvas-floating-nav";
import { CanvasModelThinkingMenu } from "./canvas-model-thinking-menu";

afterEach(cleanup);

describe("CanvasModelThinkingMenu 与 CanvasFloatingNav 交互收口", () => {
    test("无可用文本模型且传入失效 model key 时，不裸显失效标识并展示「暂无可用模型」", () => {
        const prevStatus = useConfigStore.getState().catalogStatus;
        const prevLoading = useConfigStore.getState().isPublicSettingsLoading;
        useConfigStore.setState({ catalogStatus: "ready", isPublicSettingsLoading: false });
        try {
            const emptyConfig: AiConfig = { ...defaultConfig, publicChannels: [], models: [], textModels: [] };
            render(
                <CanvasModelThinkingMenu
                    config={emptyConfig}
                    value="gpt-5.5"
                    thinkingOptions={[]}
                    thinkingValue=""
                    onModelChange={vi.fn()}
                    onThinkingChange={vi.fn()}
                />,
            );

            const trigger = screen.getByRole("button", { name: "暂无可用模型" });
            expect(trigger).not.toHaveTextContent("gpt-5.5");
            fireEvent.click(trigger);
            expect(screen.getByText("暂无可用文本模型")).toBeInTheDocument();
        } finally {
            useConfigStore.setState({ catalogStatus: prevStatus, isPublicSettingsLoading: prevLoading });
        }
    });

    test("左侧悬浮导航栏顶部提供显性「添加节点」按钮，点击后弹出统一分组菜单并可触发创建与上传", () => {
        const onCreateNode = vi.fn();
        const onUpload = vi.fn();
        const onOpenAssetLibrary = vi.fn();
        render(
            <CanvasFloatingNav
                activeTab="canvas"
                panelOpen={false}
                onSelectTab={vi.fn()}
                onCreateNode={onCreateNode}
                onUpload={onUpload}
                onOpenAssetLibrary={onOpenAssetLibrary}
            />,
        );

        fireEvent.click(screen.getByRole("button", { name: "添加节点" }));
        expect(screen.getByText("生成")).toBeInTheDocument();
        expect(screen.getByText("资源")).toBeInTheDocument();

        fireEvent.click(screen.getByRole("button", { name: /图片/ }));
        expect(onCreateNode).toHaveBeenCalledWith(CanvasNodeType.Image);

        fireEvent.click(screen.getByRole("button", { name: "添加节点" }));
        fireEvent.click(screen.getByRole("button", { name: /上传/ }));
        expect(onUpload).toHaveBeenCalledTimes(1);
    });
});
