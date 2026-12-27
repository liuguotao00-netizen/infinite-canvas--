import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import { buildImageToolsConfig, PLAIN_TEXT_MODEL } from "../../media/domain/image-tools-test-fixture";
import { CanvasNodeTextEditDialog } from "./canvas-node-text-edit-dialog";

const lines = [
    { original: "旧标题", location: "顶部", text: "旧标题" },
    { original: "副标题", location: "底部", text: "副标题" },
];

test("文字模型未配置识图能力时禁用识别并提示原因", () => {
    const onDetect = vi.fn();
    render(
        <CanvasNodeTextEditDialog
            dataUrl="https://cdn.example/a.png"
            open
            config={buildImageToolsConfig({ textModel: PLAIN_TEXT_MODEL })}
            onClose={vi.fn()}
            onDetect={onDetect}
            onConfirm={vi.fn()}
        />,
    );
    expect(screen.getByText("所选文字模型未配置识图能力，无法识别图片文字")).toBeInTheDocument();
    const button = screen.getByRole("button", { name: /识别文字/ });
    expect(button).toBeDisabled();
    fireEvent.click(button);
    expect(onDetect).not.toHaveBeenCalled();
});

test("识别后展示文字列表，仅在有修改时允许生成修改结果", async () => {
    const onDetect = vi.fn(async () => lines);
    const onConfirm = vi.fn();
    render(
        <CanvasNodeTextEditDialog
            dataUrl="https://cdn.example/a.png"
            open
            config={buildImageToolsConfig()}
            onClose={vi.fn()}
            onDetect={onDetect}
            onConfirm={onConfirm}
        />,
    );
    expect(screen.getByText(/识别会调用文字模型/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /识别文字/ }));
    const input = await screen.findByLabelText("第 1 行文字");
    expect(screen.getByText(/第 1 行 · 顶部/)).toBeInTheDocument();
    const submit = screen.getByRole("button", { name: /生成修改结果/ });
    expect(submit).toBeDisabled();

    fireEvent.change(input, { target: { value: "新标题" } });
    expect(submit).toBeEnabled();
    fireEvent.click(submit);
    expect(onConfirm).toHaveBeenCalledWith({
        lines: [
            { original: "旧标题", location: "顶部", text: "新标题" },
            { original: "副标题", location: "底部", text: "副标题" },
        ],
    });
});

test("识别失败显示错误并可重试，空结果明确提示且不提交", async () => {
    const onDetect = vi
        .fn()
        .mockRejectedValueOnce(new Error("上游暂时不可用"))
        .mockResolvedValueOnce(lines);
    const onConfirm = vi.fn();
    render(
        <CanvasNodeTextEditDialog
            dataUrl="https://cdn.example/a.png"
            open
            config={buildImageToolsConfig()}
            onClose={vi.fn()}
            onDetect={onDetect}
            onConfirm={onConfirm}
        />,
    );
    fireEvent.click(screen.getByRole("button", { name: /识别文字/ }));
    expect(await screen.findByText("上游暂时不可用")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /生成修改结果/ })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: /重\s*试/ }));
    await waitFor(() => expect(screen.getByLabelText("第 1 行文字")).toBeInTheDocument());
    expect(onDetect).toHaveBeenCalledTimes(2);
    expect(screen.getByRole("button", { name: /生成修改结果/ })).toBeDisabled();
});

test("没有识别到文字时展示空态并禁止提交", async () => {
    const onDetect = vi.fn(async () => []);
    render(
        <CanvasNodeTextEditDialog
            dataUrl="https://cdn.example/a.png"
            open
            config={buildImageToolsConfig()}
            onClose={vi.fn()}
            onDetect={onDetect}
            onConfirm={vi.fn()}
        />,
    );
    fireEvent.click(screen.getByRole("button", { name: /识别文字/ }));
    expect(await screen.findByText("没有识别到可编辑文字")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /生成修改结果/ })).toBeDisabled();
});
