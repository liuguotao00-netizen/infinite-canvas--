import { useRef, useState, type MutableRefObject } from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

const { resolveResourceDisplayUrlMock } = vi.hoisted(() => ({
    resolveResourceDisplayUrlMock: vi.fn<(storageKey: string, fallback?: string) => Promise<string | undefined>>(),
}));

vi.mock("@/shared/api/resource-access", () => ({
    resolveResourceDisplayUrl: resolveResourceDisplayUrlMock,
}));

vi.mock("@/shared/hooks/use-resource-access-url", () => ({
    useResourceAccessUrl: (_storageKey?: string, fallbackUrl?: string) => fallbackUrl || "",
}));

vi.mock("@/features/canvas/services/canvas-video-preview", () => ({
    peekCanvasVideoPreview: () => undefined,
    hydrateCanvasVideoPreview: vi.fn(async () => undefined),
}));

import type { CanvasResourceReference } from "../utils/canvas-resource-references";
import { CanvasPromptChipInput, type CanvasPromptChipInputActions } from "./canvas-prompt-chip-input";
import { useAgentSkillStore } from "@/shared/stores/use-agent-skill-store";
import { useKnowledgeStore } from "@/shared/stores/use-knowledge-store";
import { dismissReferenceChipHoverPreview } from "../primitives/canvas-mention-hover-preview";
import { placeCaretAtEnd, serializePromptEditor } from "./canvas-prompt-chip-parts";

const IMAGE_REF: CanvasResourceReference = {
    id: "img-1",
    nodeId: "node-img-1",
    kind: "image",
    label: "图片1",
    title: "夕阳海港",
    previewUrl: "data:image/jpeg;base64,img1",
    storageKey: "resource:img-1",
    active: true,
};

const REGION_REF_1: CanvasResourceReference = {
    id: "region-1",
    nodeId: "",
    kind: "image",
    label: "区域1",
    mentionToken: "@区域1",
    title: "区域1 · 200×160",
    previewUrl: "data:image/jpeg;base64,region1",
    active: true,
};

const REGION_REF_2: CanvasResourceReference = {
    id: "region-2",
    nodeId: "",
    kind: "image",
    label: "区域2",
    mentionToken: "@区域2",
    title: "区域2 · 180×120",
    previewUrl: "data:image/jpeg;base64,region2",
    active: true,
};

const VIDEO_WITH_POSTER_REF: CanvasResourceReference = {
    id: "vid-1",
    nodeId: "node-vid-1",
    kind: "video",
    label: "视频1",
    title: "航拍镜头",
    previewUrl: "data:image/jpeg;base64,video-poster-1",
    active: true,
};

const VIDEO_NO_POSTER_REF: CanvasResourceReference = {
    id: "vid-2",
    nodeId: "node-vid-2",
    kind: "video",
    label: "视频2",
    title: "无封面视频",
    active: true,
};

function setEditorPlainTextWithCaretAtEnd(editor: HTMLElement, text: string) {
    editor.focus();
    editor.textContent = text;
    placeCaretAtEnd(editor);
    fireEvent.input(editor);
}

function ControlledChipInput({
    initialValue = "",
    references,
    enableSkillSlash,
    enableKnowledgeHash,
    actionsRef,
    onSubmit,
    onReferenceIdsChange,
    sendOnEnter,
    mentionMenuTitle,
    focusEndTrigger,
    ariaLabel = "提示词输入框",
}: {
    initialValue?: string;
    references: CanvasResourceReference[];
    enableSkillSlash?: boolean;
    enableKnowledgeHash?: boolean;
    actionsRef?: MutableRefObject<CanvasPromptChipInputActions | null>;
    onSubmit?: (value?: string, referenceIds?: string[]) => void;
    onReferenceIdsChange?: (nodeIds: string[]) => void;
    sendOnEnter?: boolean;
    mentionMenuTitle?: string;
    focusEndTrigger?: number;
    ariaLabel?: string;
}) {
    const [value, setValue] = useState(initialValue);
    return (
        <div>
            <CanvasPromptChipInput
                value={value}
                references={references}
                enableSkillSlash={enableSkillSlash}
                enableKnowledgeHash={enableKnowledgeHash}
                actionsRef={actionsRef}
                onChange={setValue}
                onSubmit={onSubmit}
                onReferenceIdsChange={onReferenceIdsChange}
                sendOnEnter={sendOnEnter}
                mentionMenuTitle={mentionMenuTitle}
                focusEndTrigger={focusEndTrigger}
                ariaLabel={ariaLabel}
                placeholder="输入提示词"
            />
            <output data-testid="serialized-value">{value}</output>
        </div>
    );
}

beforeEach(() => {
    resolveResourceDisplayUrlMock.mockReset();
    resolveResourceDisplayUrlMock.mockResolvedValue(undefined);
});

afterEach(() => {
    dismissReferenceChipHoverPreview();
    vi.useRealTimers();
});

describe("CanvasPromptChipInput", () => {
    test("@区域1 与 @图片1 胶囊均渲染文字标签 + 18x18 内联缩略图，且支持 storageKey 异步刷新", async () => {
        resolveResourceDisplayUrlMock.mockResolvedValue("https://cdn.example/img1-signed.png");

        render(
            <CanvasPromptChipInput
                value="@图片1 保留背景，@区域1 换成红裙"
                references={[IMAGE_REF, REGION_REF_1]}
                onChange={vi.fn()}
                ariaLabel="提示词输入框"
            />,
        );

        const textbox = screen.getByRole("textbox", { name: "提示词输入框" });
        const chips = Array.from(textbox.querySelectorAll<HTMLElement>("[data-canvas-ref-chip='true']"));
        expect(chips).toHaveLength(2);

        // 文字标签在前、18x18 缩略图 <img> 在后
        expect(chips[0].dataset.refLabel).toBe("@图片1");
        expect(chips[0].firstElementChild?.textContent).toBe("@图片1");
        const img1Thumb = chips[0].querySelector<HTMLImageElement>("img[data-canvas-ref-thumb='true']");
        expect(img1Thumb).toBeTruthy();
        expect(img1Thumb?.getAttribute("src")).toBe("data:image/jpeg;base64,img1");
        expect(chips[0].lastElementChild).toBe(img1Thumb);

        expect(chips[1].dataset.refLabel).toBe("@区域1");
        expect(chips[1].firstElementChild?.textContent).toBe("@区域1");
        const regionThumb = chips[1].querySelector<HTMLImageElement>("img[data-canvas-ref-thumb='true']");
        expect(regionThumb).toBeTruthy();
        expect(regionThumb?.getAttribute("src")).toBe("data:image/jpeg;base64,region1");

        // storageKey 异步解析后自动刷新 src
        await waitFor(() => {
            expect(img1Thumb?.getAttribute("src")).toBe("https://cdn.example/img1-signed.png");
        });
    });

    test("视频引用有封面时渲染 @视频1 + 封面缩略图，无封面时仅显示标签胶囊", () => {
        render(
            <CanvasPromptChipInput
                value="@视频1 衔接 @视频2"
                references={[VIDEO_WITH_POSTER_REF, VIDEO_NO_POSTER_REF]}
                onChange={vi.fn()}
                ariaLabel="提示词输入框"
            />,
        );

        const textbox = screen.getByRole("textbox", { name: "提示词输入框" });
        const chips = Array.from(textbox.querySelectorAll<HTMLElement>("[data-canvas-ref-chip='true']"));
        expect(chips).toHaveLength(2);

        expect(chips[0].dataset.refLabel).toBe("@视频1");
        expect(chips[0].querySelector("img[data-canvas-ref-thumb='true']")?.getAttribute("src")).toBe("data:image/jpeg;base64,video-poster-1");

        expect(chips[1].dataset.refLabel).toBe("@视频2");
        expect(chips[1].querySelector("img[data-canvas-ref-thumb='true']")).toBeNull();
    });

    test("输入 @（含汉字后）弹出带标题与缩略图的菜单，选中插入芯片；邮箱 a@b 不误触", async () => {
        const onReferenceIdsChange = vi.fn();
        render(
            <ControlledChipInput
                references={[REGION_REF_1, IMAGE_REF]}
                mentionMenuTitle="插入已选区域"
                onReferenceIdsChange={onReferenceIdsChange}
            />,
        );

        const textbox = screen.getByRole("textbox", { name: "提示词输入框" });

        // 邮箱地址不触发菜单
        setEditorPlainTextWithCaretAtEnd(textbox, "test@example");
        expect(document.querySelector('[data-canvas-resource-mention-menu="true"]')).toBeNull();

        // 汉字后直接输入 @ 立刻弹出带标题与缩略图的候选菜单
        setEditorPlainTextWithCaretAtEnd(textbox, "把主体@");
        const menu = document.querySelector<HTMLElement>('[data-canvas-resource-mention-menu="true"]');
        expect(menu).toBeTruthy();
        expect(menu?.className).toContain("z-[1300]");
        expect(screen.getByText("插入已选区域")).toBeInTheDocument();
        expect(menu?.querySelectorAll("img").length).toBeGreaterThanOrEqual(2);

        // 回车选中第一项 @区域1，插入带缩略图的芯片
        fireEvent.keyDown(textbox, { key: "Enter" });
        expect(document.querySelector('[data-canvas-resource-mention-menu="true"]')).toBeNull();
        expect(screen.getByTestId("serialized-value")).toHaveTextContent("把主体 @区域1");
        const insertedChip = textbox.querySelector<HTMLElement>('[data-ref-label="@区域1"]');
        expect(insertedChip).toBeTruthy();
        expect(insertedChip?.querySelector("img[data-canvas-ref-thumb='true']")?.getAttribute("src")).toBe("data:image/jpeg;base64,region1");

        // 光标位于芯片末尾时不会因为芯片内部含 "@区域1" 文字而误弹菜单
        fireEvent.pointerUp(textbox);
        expect(document.querySelector('[data-canvas-resource-mention-menu="true"]')).toBeNull();
    });

    test("悬停图片芯片延迟 180ms 弹出预览浮层，移出、滚动或卸载时彻底销毁无孤儿 DOM", () => {
        vi.useFakeTimers();
        const { unmount } = render(
            <CanvasPromptChipInput
                value="@区域1 改为红裙"
                references={[REGION_REF_1]}
                onChange={vi.fn()}
                ariaLabel="提示词输入框"
            />,
        );

        const textbox = screen.getByRole("textbox", { name: "提示词输入框" });
        const chip = textbox.querySelector<HTMLElement>('[data-ref-label="@区域1"]')!;
        expect(chip).toBeTruthy();

        // 悬停未满 180ms 不显示
        fireEvent.mouseEnter(chip);
        act(() => {
            vi.advanceTimersByTime(120);
        });
        expect(document.querySelector('[data-canvas-ref-hover-preview="true"]')).toBeNull();

        // 满 180ms 弹出浮层（pointer-events-none + z-[1400] + 完整图）
        act(() => {
            vi.advanceTimersByTime(70);
        });
        const overlay = document.querySelector<HTMLElement>('[data-canvas-ref-hover-preview="true"]');
        expect(overlay).toBeTruthy();
        expect(overlay?.className).toContain("pointer-events-none");
        expect(overlay?.className).toContain("z-[1400]");
        expect(overlay?.querySelector("img")?.getAttribute("src")).toBe("data:image/jpeg;base64,region1");
        expect(overlay?.textContent).toContain("@区域1 · 200×160");

        // mouseleave 立即销毁
        fireEvent.mouseLeave(chip);
        expect(document.querySelector('[data-canvas-ref-hover-preview="true"]')).toBeNull();

        // 再次悬停弹出，滚动时销毁
        fireEvent.mouseEnter(chip);
        act(() => {
            vi.advanceTimersByTime(200);
        });
        expect(document.querySelector('[data-canvas-ref-hover-preview="true"]')).toBeTruthy();
        fireEvent.scroll(window);
        expect(document.querySelector('[data-canvas-ref-hover-preview="true"]')).toBeNull();

        // 再次悬停弹出，组件卸载时同步销毁
        fireEvent.mouseEnter(chip);
        act(() => {
            vi.advanceTimersByTime(200);
        });
        expect(document.querySelector('[data-canvas-ref-hover-preview="true"]')).toBeTruthy();
        unmount();
        expect(document.querySelector('[data-canvas-ref-hover-preview="true"]')).toBeNull();
    });

    test("相邻胶囊在 400ms 热切换窗口内即时切图、点击后同胶囊抑制重弹、文本与视频胶囊均展示对应预览卡", async () => {
        vi.useFakeTimers();
        const TEXT_REF: CanvasResourceReference = {
            id: "txt-1",
            nodeId: "node-txt-1",
            kind: "text",
            label: "文本1",
            title: "分镜脚本",
            text: "第一幕：雨夜霓虹街道，镜头从高空缓缓俯冲。",
            active: true,
        };
        render(
            <CanvasPromptChipInput
                value="@区域1 对比 @视频1 参考 @文本1"
                references={[REGION_REF_1, VIDEO_WITH_POSTER_REF, TEXT_REF]}
                onChange={vi.fn()}
                ariaLabel="热切换测试输入"
            />,
        );

        const textbox = screen.getByRole("textbox", { name: "热切换测试输入" });
        const chipRegion = textbox.querySelector<HTMLElement>('[data-ref-label="@区域1"]')!;
        const chipVideo = textbox.querySelector<HTMLElement>('[data-ref-label="@视频1"]')!;
        const chipText = textbox.querySelector<HTMLElement>('[data-ref-label="@文本1"]')!;

        // 1) 冷启动悬停 @区域1，180ms 后弹出
        fireEvent.mouseEnter(chipRegion);
        act(() => {
            vi.advanceTimersByTime(190);
        });
        expect(document.querySelector('[data-canvas-ref-hover-preview="true"] img')?.getAttribute("src")).toBe("data:image/jpeg;base64,region1");

        // 2) 移出并在 400ms 热切换窗口内移入 @视频1：无需再等 180ms，0ms 即时切换且带「视频封面」角标
        fireEvent.mouseLeave(chipRegion);
        act(() => {
            vi.advanceTimersByTime(100);
        });
        fireEvent.mouseEnter(chipVideo);
        const videoOverlay = document.querySelector<HTMLElement>('[data-canvas-ref-hover-preview="true"]');
        expect(videoOverlay).toBeTruthy();
        expect(videoOverlay?.dataset.canvasRefHoverKind).toBe("video");
        expect(videoOverlay?.querySelector("img")?.getAttribute("src")).toBe("data:image/jpeg;base64,video-poster-1");
        expect(videoOverlay?.textContent).toContain("视频封面");

        // 3) 立即热切换到 @文本1：展示文本摘要预览卡
        fireEvent.mouseLeave(chipVideo);
        fireEvent.mouseEnter(chipText);
        const textOverlay = document.querySelector<HTMLElement>('[data-canvas-ref-hover-preview="true"]');
        expect(textOverlay).toBeTruthy();
        expect(textOverlay?.dataset.canvasRefHoverKind).toBe("text");
        expect(textOverlay?.querySelector('[data-canvas-ref-hover-text="true"]')?.textContent).toContain("雨夜霓虹街道");

        // 4) 按下指针抑制当前胶囊：离开前再次 mouseenter 不重弹
        fireEvent.pointerDown(chipText);
        expect(document.querySelector('[data-canvas-ref-hover-preview="true"]')).toBeNull();
        fireEvent.mouseEnter(chipText);
        act(() => {
            vi.advanceTimersByTime(300);
        });
        expect(document.querySelector('[data-canvas-ref-hover-preview="true"]')).toBeNull();

        // 5) 离开并超过热切换窗口后，再次悬停需要完整冷启动延迟，且锚点从 DOM 脱离后由 MutationObserver 自动清理
        fireEvent.mouseLeave(chipText);
        act(() => {
            vi.advanceTimersByTime(500);
        });
        fireEvent.mouseEnter(chipText);
        act(() => {
            vi.advanceTimersByTime(100);
        });
        expect(document.querySelector('[data-canvas-ref-hover-preview="true"]')).toBeNull();
        act(() => {
            vi.advanceTimersByTime(100);
        });
        expect(document.querySelector('[data-canvas-ref-hover-preview="true"]')).toBeTruthy();

        chipText.remove();
        await act(async () => {
            await Promise.resolve();
        });
        expect(document.querySelector('[data-canvas-ref-hover-preview="true"]')).toBeNull();
    });

    test("多行文本与芯片无损往返序列化（覆盖 \\n 文本节点、<div>、<p>、<br>）", () => {
        const multiline = "@区域1 改红裙\n@区域2 改蓝天";
        render(
            <CanvasPromptChipInput
                value={multiline}
                references={[REGION_REF_1, REGION_REF_2]}
                onChange={vi.fn()}
                ariaLabel="提示词输入框"
            />,
        );

        const textbox = screen.getByRole("textbox", { name: "提示词输入框" });
        expect(serializePromptEditor(textbox)).toBe(multiline);

        // 模拟浏览器 contenteditable 生成 <div>/<br> 多行 DOM
        const mockEditor = document.createElement("div");
        const line1 = document.createElement("div");
        const chip1 = document.createElement("span");
        chip1.dataset.refLabel = "@区域1";
        line1.append(chip1, document.createTextNode(" 改红裙"));
        const line2 = document.createElement("div");
        const chip2 = document.createElement("span");
        chip2.dataset.refLabel = "@区域2";
        line2.append(chip2, document.createTextNode(" 改蓝天"));
        mockEditor.append(line1, line2);
        expect(serializePromptEditor(mockEditor)).toBe(multiline);

        // 模拟 <p> 与 <br> 混合且包含末尾撑行哨兵 BR
        const pEditor = document.createElement("div");
        const p1 = document.createElement("p");
        p1.textContent = "第一行";
        const p2 = document.createElement("p");
        p2.append(document.createElement("br"));
        const p3 = document.createElement("p");
        p3.textContent = "第三行";
        const sentinel = document.createElement("br");
        sentinel.dataset.trailingBr = "true";
        pEditor.append(p1, p2, p3, sentinel);
        expect(serializePromptEditor(pEditor)).toBe("第一行\n\n第三行");
    });

    test("sendOnEnter={false} 时普通 Enter 插入换行，Mod+Enter 提交；默认 sendOnEnter={true} 时普通 Enter 提交", () => {
        const onSubmitMulti = vi.fn();
        render(
            <ControlledChipInput
                initialValue="@区域1 改红裙"
                references={[REGION_REF_1]}
                sendOnEnter={false}
                onSubmit={onSubmitMulti}
                ariaLabel="多行芯片输入"
            />,
        );

        const multiBox = screen.getByRole("textbox", { name: "多行芯片输入" });
        multiBox.focus();
        placeCaretAtEnd(multiBox);

        fireEvent.keyDown(multiBox, { key: "Enter" });
        expect(onSubmitMulti).not.toHaveBeenCalled();
        expect(serializePromptEditor(multiBox)).toBe("@区域1 改红裙\n");

        fireEvent.keyDown(multiBox, { key: "Enter", metaKey: true });
        expect(onSubmitMulti).toHaveBeenCalledTimes(1);
        expect(onSubmitMulti).toHaveBeenCalledWith("@区域1 改红裙\n", []);

        // 默认 sendOnEnter={true} 保持原行为
        const onSubmitSingle = vi.fn();
        render(
            <ControlledChipInput
                initialValue="@图片1 夜景"
                references={[IMAGE_REF]}
                onSubmit={onSubmitSingle}
                ariaLabel="单行提交输入"
            />,
        );
        const singleBox = screen.getByRole("textbox", { name: "单行提交输入" });
        fireEvent.keyDown(singleBox, { key: "Enter" });
        expect(onSubmitSingle).toHaveBeenCalledTimes(1);
        expect(onSubmitSingle).toHaveBeenCalledWith("@图片1 夜景", ["node-img-1"]);
    });

    test("focusEndTrigger 递增时自动聚焦并将光标定位到末尾", () => {
        const { rerender } = render(
            <CanvasPromptChipInput
                value="@区域1 "
                references={[REGION_REF_1]}
                onChange={vi.fn()}
                focusEndTrigger={0}
                ariaLabel="提示词输入框"
            />,
        );

        const textbox = screen.getByRole("textbox", { name: "提示词输入框" });
        expect(document.activeElement).not.toBe(textbox);

        rerender(
            <CanvasPromptChipInput
                value="@区域1 "
                references={[REGION_REF_1]}
                onChange={vi.fn()}
                focusEndTrigger={1}
                ariaLabel="提示词输入框"
            />,
        );

        expect(document.activeElement).toBe(textbox);
        const selection = window.getSelection();
        expect(selection?.rangeCount).toBe(1);
        expect(textbox.contains(selection!.getRangeAt(0).startContainer)).toBe(true);
    });

    test("点击图片芯片立即关闭悬停浮层并弹出全屏大图预览", async () => {
        vi.useFakeTimers();
        render(
            <CanvasPromptChipInput
                value="@区域1 替换为灯塔"
                references={[REGION_REF_1]}
                onChange={vi.fn()}
                ariaLabel="提示词输入框"
            />,
        );

        const textbox = screen.getByRole("textbox", { name: "提示词输入框" });
        const chip = textbox.querySelector<HTMLElement>('[data-ref-label="@区域1"]')!;

        // 先触发悬停浮层
        fireEvent.mouseEnter(chip);
        act(() => {
            vi.advanceTimersByTime(200);
        });
        expect(document.querySelector('[data-canvas-ref-hover-preview="true"]')).toBeTruthy();

        // 点击芯片：悬停浮层关闭，Antd 全屏大图预览挂载且展示原图
        fireEvent.click(chip);
        expect(document.querySelector('[data-canvas-ref-hover-preview="true"]')).toBeNull();
        vi.useRealTimers();
        await waitFor(() => {
            const previewImg = document.querySelector<HTMLImageElement>(".ant-image-preview-img");
            expect(previewImg?.getAttribute("src")).toBe("data:image/jpeg;base64,region1");
        });
    });

    test("正文内 @[skill:id] 渲染为技能名芯片，未知/已删除技能硬兜底显示「技能包」且零裸 ID 泄露", () => {
        useAgentSkillStore.setState({
            systemSkills: [{
                id: "skill-1",
                ownerUserId: "",
                source: "system",
                name: "电影调色",
                description: "影视级光影调色指南",
                coverUrl: "",
                coverStorageKey: "",
                content: "# 电影调色",
                enabled: true,
                sort: 0,
                createdAt: "",
                updatedAt: "",
            }],
            userSkills: [],
            isLoading: false,
        });
        const onSubmit = vi.fn();
        const onChange = vi.fn();
        render(
            <CanvasPromptChipInput
                value="@[skill:skill-1] @[skill:deleted-skill-999] @图片1 风格迁移"
                references={[IMAGE_REF]}
                onChange={onChange}
                onSubmit={onSubmit}
                readOnly
                ariaLabel="只读消息气泡"
            />,
        );

        const textbox = screen.getByRole("textbox", { name: "只读消息气泡" });
        expect(textbox.getAttribute("aria-readonly")).toBe("true");
        expect(textbox.querySelector('[data-skill-mention-id="skill-1"]')?.textContent).toContain("电影调色");
        expect(textbox.querySelector('[data-skill-mention-id="deleted-skill-999"]')?.textContent).toContain("技能包");
        expect(textbox.textContent).not.toContain("@[skill:");
        expect(textbox.querySelector('[data-ref-label="@图片1"]')).toBeTruthy();

        // 序列化精确还原为原始 @[skill:<id>]，确保编辑态与发送文本双向无损
        expect(serializePromptEditor(textbox)).toBe("@[skill:skill-1] @[skill:deleted-skill-999] @图片1 风格迁移");

        // readOnly 状态下按 Enter 不触发提交
        fireEvent.keyDown(textbox, { key: "Enter" });
        expect(onSubmit).not.toHaveBeenCalled();
        expect(onChange).not.toHaveBeenCalled();
    });

    test("removableChips 开启时支持点击芯片内移除键一键删除引用并同步更新文本", () => {
        const onChange = vi.fn();
        const onReferenceIdsChange = vi.fn();
        render(
            <CanvasPromptChipInput
                value="@图片1 夜景氛围"
                references={[IMAGE_REF]}
                removableChips
                onChange={onChange}
                onReferenceIdsChange={onReferenceIdsChange}
                ariaLabel="可移除芯片输入"
            />,
        );

        const removeBtn = screen.getByRole("button", { name: "移除引用 @图片1" });
        fireEvent.click(removeBtn);
        expect(onChange).toHaveBeenCalledWith("夜景氛围");
        expect(onReferenceIdsChange).toHaveBeenCalledWith([]);
    });

    test("开启 enableSkillSlash 后支持点击技能芯片移除键从正文移除点名", () => {
        useAgentSkillStore.setState({
            systemSkills: [{
                id: "agent-skill-default-b5bd0221ed3448bb",
                ownerUserId: "",
                source: "system",
                name: "电商多模型镜头提示词",
                description: "电商主图与视频提示词方法论",
                coverUrl: "",
                coverStorageKey: "",
                content: "# 电商",
                enabled: true,
                sort: 0,
                createdAt: "",
                updatedAt: "",
            }],
            userSkills: [],
            isLoading: false,
        });
        const onChange = vi.fn();
        render(
            <CanvasPromptChipInput
                value="@[skill:agent-skill-default-b5bd0221ed3448bb] @图片1 生成5秒视频"
                references={[IMAGE_REF]}
                enableSkillSlash
                removableChips
                onChange={onChange}
                ariaLabel="可移除技能点名输入"
            />,
        );

        const textbox = screen.getByRole("textbox", { name: "可移除技能点名输入" });
        expect(textbox.querySelector('[data-skill-mention-id="agent-skill-default-b5bd0221ed3448bb"]')?.textContent).toContain("电商多模型镜头提示词");
        expect(textbox.textContent).not.toContain("@[skill:");
        const removeSkillBtn = screen.getByRole("button", { name: "移除技能 电商多模型镜头提示词" });
        fireEvent.click(removeSkillBtn);
        expect(onChange).toHaveBeenCalledWith("@图片1 生成5秒视频");
    });

    test("开启 enableSkillSlash 后键入 / 或 、 弹出技能候选菜单并支持方向键与回车插入芯片", async () => {
        useAgentSkillStore.setState({
            systemSkills: [
                {
                    id: "skill-storyboard",
                    ownerUserId: "",
                    source: "system",
                    name: "分镜设计大师",
                    description: "影视级镜头拆解",
                    coverUrl: "",
                    coverStorageKey: "",
                    content: "# 分镜",
                    enabled: true,
                    sort: 0,
                    createdAt: "",
                    updatedAt: "",
                },
                {
                    id: "skill-ecom",
                    ownerUserId: "",
                    source: "system",
                    name: "分镜电商短片",
                    description: "商品卖点视觉脚本",
                    coverUrl: "",
                    coverStorageKey: "",
                    content: "# 电商",
                    enabled: true,
                    sort: 1,
                    createdAt: "",
                    updatedAt: "",
                },
            ],
            userSkills: [],
            isLoading: false,
        });

        render(<ControlledChipInput references={[IMAGE_REF]} enableSkillSlash ariaLabel="斜杠点名输入框" />);
        const textbox = screen.getByRole("textbox", { name: "斜杠点名输入框" });

        // 1. 键入 /分 弹出 2 个候选，按 ArrowDown + Enter 选中第二项
        setEditorPlainTextWithCaretAtEnd(textbox, "/分");
        await waitFor(() => {
            expect(document.querySelector('[data-canvas-skill-slash-menu="true"]')).toBeTruthy();
        });
        fireEvent.keyDown(textbox, { key: "ArrowDown" });
        fireEvent.keyDown(textbox, { key: "Enter" });
        expect(textbox.querySelector('[data-skill-mention-id="skill-ecom"]')?.textContent).toContain("分镜电商短片");
        expect(screen.getByTestId("serialized-value").textContent).toBe("@[skill:skill-ecom] ");
        expect(document.querySelector('[data-canvas-skill-slash-menu="true"]')).toBeNull();

        // 2. 中文输入法顿号 、 同样可触发并回车选中
        setEditorPlainTextWithCaretAtEnd(textbox, "请用 、设计");
        await waitFor(() => {
            expect(document.querySelector('[data-canvas-skill-slash-menu="true"]')).toBeTruthy();
        });
        fireEvent.keyDown(textbox, { key: "Enter" });
        expect(textbox.querySelector('[data-skill-mention-id="skill-storyboard"]')?.textContent).toContain("分镜设计大师");
        expect(screen.getByTestId("serialized-value").textContent).toBe("请用 @[skill:skill-storyboard] ");
    });

    test("正文内 @[knowledge:id] 渲染为 # 名称 芯片，未知源 ID 兜底显示 # 知识库且零裸 ID 泄露", () => {
        useKnowledgeStore.setState({
            userSources: [
                {
                    id: "kb-vi",
                    scope: "user",
                    name: "声学品牌 VI 手册",
                    description: "字体与留白规范",
                    domain: "品牌设计",
                    sourceType: "manual",
                    status: "active",
                    duplicateCount: 0,
                    entryCount: 3,
                    createdAt: "",
                    updatedAt: "",
                },
            ],
            loadSources: vi.fn().mockResolvedValue(undefined),
        });

        render(
            <CanvasPromptChipInput
                value="按 @[knowledge:kb-vi] 与 @[knowledge:deleted-kb-999] @图片1 生成主图"
                references={[IMAGE_REF]}
                onChange={() => undefined}
                readOnly
                ariaLabel="知识库只读气泡"
            />,
        );

        const textbox = screen.getByRole("textbox", { name: "知识库只读气泡" });
        expect(textbox.querySelector('[data-knowledge-mention-id="kb-vi"]')?.textContent).toBe("# 声学品牌 VI 手册");
        expect(textbox.querySelector('[data-knowledge-mention-id="deleted-kb-999"]')?.textContent).toBe("# 知识库");
        expect(textbox.textContent).not.toContain("@[knowledge:");
        expect(textbox.textContent).not.toContain("deleted-kb-999");
        expect(serializePromptEditor(textbox)).toBe("按 @[knowledge:kb-vi] 与 @[knowledge:deleted-kb-999] @图片1 生成主图");
    });

    test("开启 enableKnowledgeHash 后键入 # 弹出知识库点名菜单并支持键盘选择与命令式 insertKnowledge", async () => {
        useKnowledgeStore.setState({
            userSources: [
                {
                    id: "kb-vi",
                    scope: "user",
                    name: "声学品牌 VI 手册",
                    description: "品牌规范",
                    domain: "品牌设计",
                    sourceType: "manual",
                    status: "active",
                    duplicateCount: 0,
                    entryCount: 3,
                    createdAt: "",
                    updatedAt: "",
                },
                {
                    id: "kb-sku",
                    scope: "user",
                    name: "声学耳机 SKU 参数表",
                    description: "商品事实",
                    domain: "商品事实",
                    sourceType: "manual",
                    status: "active",
                    duplicateCount: 0,
                    entryCount: 5,
                    createdAt: "",
                    updatedAt: "",
                },
            ],
            loadSources: vi.fn().mockResolvedValue(undefined),
        });

        let capturedActions: CanvasPromptChipInputActions | null = null;
        function Wrapper() {
            const ref = useRef<CanvasPromptChipInputActions | null>(null);
            capturedActions = ref.current;
            return (
                <ControlledChipInput
                    references={[IMAGE_REF]}
                    enableKnowledgeHash
                    actionsRef={ref}
                    ariaLabel="知识库点名输入框"
                />
            );
        }

        const { rerender } = render(<Wrapper />);
        const textbox = screen.getByRole("textbox", { name: "知识库点名输入框" });

        // 1. 键入 #声学 弹出 2 项，ArrowDown + Enter 选中第二项
        setEditorPlainTextWithCaretAtEnd(textbox, "#声学");
        await waitFor(() => {
            expect(document.querySelector('[data-canvas-knowledge-hash-menu="true"]')).toBeTruthy();
        });
        fireEvent.keyDown(textbox, { key: "ArrowDown" });
        fireEvent.keyDown(textbox, { key: "Enter" });
        expect(textbox.querySelector('[data-knowledge-mention-id="kb-sku"]')?.textContent).toContain("# 声学耳机 SKU 参数表");
        expect(screen.getByTestId("serialized-value").textContent).toBe("@[knowledge:kb-sku] ");
        expect(document.querySelector('[data-canvas-knowledge-hash-menu="true"]')).toBeNull();

        // 2. 命令式调用 insertKnowledge 插入另一份知识库
        rerender(<Wrapper />);
        act(() => {
            capturedActions?.insertKnowledge("kb-vi");
        });
        expect(screen.getByTestId("serialized-value").textContent).toContain("@[knowledge:kb-vi]");
    });
});
