import { Button, Image, Input, Select, Switch, Tag } from "antd";
import { AlertCircle, ArrowDown, ArrowUp, CheckCircle2, Copy, Download, Edit3, FilePlus2, LoaderCircle, Play, Send, Trash2 } from "lucide-react";




import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";

import { formatBytes, formatDuration } from "@/shared/lib/image-utils";
import { type WorkflowCatalog } from "@/shared/lib/workflow-catalog";

import { formatDate, type WorkflowRunResult, type WorkflowTask } from "@/features/workflows/lib/workflow-workspace";


import { type CreativeWorkflow, type SeriesPromptDraft, type WorkflowVariable } from "@/features/workflows/lib/workflow-model";


/** 工作流工作台展示组件：卡片、任务卡、系列草稿与编辑弹窗。 */





export function WorkflowCard({
    workflow,
    catalogTab,
    browseCatalog,
    onRun,
    onEdit,
    onCopy,
    onDelete,
    onSubmit,
}: {
    workflow: CreativeWorkflow;
    catalogTab: WorkflowCatalog;
    browseCatalog?: boolean;
    onRun: () => void;
    onEdit: () => void;
    onCopy: () => void;
    onDelete: () => void;
    onSubmit: () => void;
}) {
    const editable = workflow.editable !== false;
    const isBrowseCatalog = browseCatalog ?? (catalogTab === "official" || catalogTab === "community");
    const delisted = workflow.enabled === false;
    const authorLabel = catalogTab === "community" ? workflow.ownerDisplayName?.trim() || (workflow.ownerUserId ? `用户 ${workflow.ownerUserId.slice(0, 8)}` : "") : "";
    const publishTag =
        workflow.catalog === "personal" && workflow.publishStatus === "pending" ? (
            <Tag className="m-0" color="processing">
                审核中
            </Tag>
        ) : workflow.catalog === "personal" && workflow.publishStatus === "approved" ? (
            <Tag className="m-0" color="success">
                已发布
            </Tag>
        ) : workflow.catalog === "personal" && workflow.publishStatus === "rejected" ? (
            <Tag className="m-0" color="error">
                已驳回
            </Tag>
        ) : workflow.catalog === "official" ? (
            <Tag className="m-0" color="blue">
                官方
            </Tag>
        ) : workflow.catalog === "community" ? (
            <Tag className="m-0" color="geekblue">
                社区
            </Tag>
        ) : null;
    return (
        <article
            className={`group flex min-h-[220px] flex-col overflow-hidden rounded-lg border border-zinc-200 bg-white shadow-sm transition dark:border-zinc-800 dark:bg-zinc-900 ${
                delisted
                    ? "opacity-55 saturate-50 hover:border-zinc-200 hover:shadow-sm dark:hover:border-zinc-800"
                    : "hover:-translate-y-0.5 hover:border-zinc-300 hover:shadow-xl dark:hover:border-zinc-700"
            }`}
        >
            <div className="h-1 bg-gradient-to-r from-zinc-900 via-zinc-500 to-zinc-300 opacity-80 dark:from-zinc-100 dark:via-zinc-500 dark:to-zinc-800" />
            <div className="flex flex-1 flex-col p-3.5">
            <div className="flex items-start justify-between gap-3">
                <div className="min-w-0">
                    <div className="line-clamp-1 text-base font-semibold">{workflow.name}</div>
                    <div className="mt-1 flex flex-wrap gap-1">
                        <Tag className="m-0">{workflow.category || "未分类"}</Tag>
                        <Tag className="m-0" color={workflow.mode === "multi_image_series" ? "purple" : undefined}>
                            {workflow.mode === "multi_image_series" ? "多图" : "单图"}
                        </Tag>
                        <Tag className="m-0">{workflow.variables.length} 个变量</Tag>
                        {publishTag}
                        {delisted ? (
                            <Tag className="m-0" color="default">
                                已下架
                            </Tag>
                        ) : null}
                    </div>
                    {authorLabel ? <div className="mt-1 text-xs text-zinc-500 dark:text-zinc-400">作者：{authorLabel}</div> : null}
                </div>
                <Button type="primary" size="small" disabled={delisted} icon={<Play className="size-3.5" />} onClick={onRun}>
                    运行
                </Button>
            </div>
            <p className="mt-3 line-clamp-2 min-h-10 text-sm text-zinc-500 dark:text-zinc-400">{workflow.description || "暂无描述"}</p>
            <div className="mt-3 rounded-md bg-zinc-100/80 p-3 text-xs text-zinc-600 dark:bg-zinc-950/80 dark:text-zinc-300">
                <div className="line-clamp-5 whitespace-pre-wrap">{workflow.config.promptTemplate}</div>
            </div>
            <div className="mt-auto flex items-center justify-between gap-2 pt-4 text-xs text-zinc-500">
                <span>{workflow.lastRunAt ? `最近运行 ${formatDate(workflow.lastRunAt)}` : `创建于 ${formatDate(workflow.createdAt)}`}</span>
                <div className="flex flex-wrap justify-end gap-1">
                    {isBrowseCatalog ? (
                        <Button size="small" disabled={delisted} icon={<FilePlus2 className="size-3.5" />} onClick={onCopy}>
                            添加到我的
                        </Button>
                    ) : (
                        <>
                            <Button size="small" disabled={!editable || workflow.publishStatus === "pending"} icon={<Send className="size-3.5" />} onClick={onSubmit}>
                                {workflow.publishedWorkflowId ? "更新提报" : "提报社区"}
                            </Button>
                            <Button size="small" disabled={!editable} icon={<Edit3 className="size-3.5" />} onClick={onEdit} />
                            <Button size="small" icon={<FilePlus2 className="size-3.5" />} onClick={onCopy} title="创建副本" />
                            <Button size="small" disabled={!editable} danger icon={<Trash2 className="size-3.5" />} onClick={onDelete} />
                        </>
                    )}
                </div>
            </div>
            {workflow.publishStatus === "rejected" && workflow.publishNote ? <p className="mt-2 text-xs text-red-500">驳回原因：{workflow.publishNote}</p> : null}
            </div>
        </article>
    );
}

export function WorkflowResultImage({ result, alt, className }: { result: WorkflowRunResult; alt: string; className?: string }) {
    const src = useResourceAccessUrl(result.storageKey, result.imageUrl);
    return <Image src={src || undefined} preview={{ src }} alt={alt} className={className} />;
}

export function WorkflowTaskCard({ task, now, onCopyPrompt, onDownload }: { task: WorkflowTask; now: number; onCopyPrompt: () => void; onDownload: (image: WorkflowRunResult, index: number) => void }) {
    const elapsedMs = task.status === "running" ? now - task.startedAt : task.durationMs || (task.endedAt || task.startedAt) - task.startedAt;
    const statusView = {
        running: { label: "运行中", color: "processing", icon: <LoaderCircle className="size-4 animate-spin" /> },
        success: { label: "成功", color: "success", icon: <CheckCircle2 className="size-4" /> },
        failed: { label: "失败", color: "error", icon: <AlertCircle className="size-4" /> },
    }[task.status];

    return (
        <article className="overflow-hidden rounded-lg border border-zinc-200 bg-white dark:border-zinc-800 dark:bg-zinc-900">
            <div className="flex items-start justify-between gap-3 border-b border-zinc-200 p-3 dark:border-zinc-800">
                <div className="min-w-0">
                    <div className="flex items-center gap-2">
                        <span className="shrink-0 text-zinc-500 dark:text-zinc-400">{statusView.icon}</span>
                        <div className="truncate font-medium">{task.workflowName}</div>
                    </div>
                    <div className="mt-1 flex flex-wrap gap-1">
                        <Tag className="m-0" color={statusView.color}>
                            {statusView.label}
                        </Tag>
                        <Tag className="m-0">{formatDuration(elapsedMs)}</Tag>
                        <Tag className="m-0">{formatDate(task.startedAt)}</Tag>
                    </div>
                </div>
                <Button size="small" icon={<Copy className="size-3.5" />} onClick={onCopyPrompt}>
                    复制提示词
                </Button>
            </div>
            <div className="space-y-3 p-3">
                <div className="line-clamp-2 whitespace-pre-wrap text-sm text-zinc-600 dark:text-zinc-300">{task.prompt}</div>
                <div className="flex flex-wrap gap-1">
                    <Tag className="m-0 text-[10px]">{task.model}</Tag>
                    <Tag className="m-0 text-[10px]">{task.config.size || "auto"}</Tag>
                    <Tag className="m-0 text-[10px]">{task.config.quality || "auto"}</Tag>
                    <Tag className="m-0 text-[10px]">{task.count} 张</Tag>
                </div>
                {Object.keys(task.inputs).length ? (
                    <div className="flex flex-wrap gap-1">
                        {Object.entries(task.inputs)
                            .filter(([, value]) => String(value).trim())
                            .slice(0, 6)
                            .map(([key, value]) => (
                                <Tag key={key} className="m-0 max-w-full text-[10px]">
                                    <span className="font-medium">{key}</span>: <span className="inline-block max-w-48 truncate align-bottom">{String(value)}</span>
                                </Tag>
                            ))}
                    </div>
                ) : null}
                {task.error ? <div className="rounded-md bg-red-100 px-2.5 py-2 text-xs text-red-600 dark:bg-red-950/40 dark:text-red-300">{task.error}</div> : null}
                {task.images.length ? (
                    <div className="grid grid-cols-2 gap-2 md:grid-cols-3">
                        {task.images.map((image, index) => (
                            <div key={image.id} className="overflow-hidden rounded-md border border-zinc-200 bg-zinc-100 dark:border-zinc-800 dark:bg-zinc-950">
                                <WorkflowResultImage result={image} alt={`${task.workflowName} ${index + 1}`} className="aspect-[4/3] object-cover" />
                                <div className="flex items-center justify-between gap-2 px-2 py-1.5 text-[10px] text-zinc-500">
                                    <span className="truncate">
                                        {image.width}x{image.height} · {formatBytes(image.bytes)}
                                    </span>
                                    <Button size="small" icon={<Download className="size-3.5" />} onClick={() => onDownload(image, index)} />
                                </div>
                            </div>
                        ))}
                    </div>
                ) : task.status === "running" ? (
                    <div className="flex h-28 items-center justify-center rounded-md border border-dashed border-zinc-300 text-sm text-zinc-500 dark:border-zinc-800">生成中 {formatDuration(elapsedMs)}</div>
                ) : null}
            </div>
        </article>
    );
}

export function SeriesPromptDraftCard({
    draft,
    index,
    isFirst,
    isLast,
    onChange,
    onGenerate,
    onCopy,
    onMoveUp,
    onMoveDown,
    onDelete,
}: {
    draft: SeriesPromptDraft;
    index: number;
    isFirst: boolean;
    isLast: boolean;
    onChange: (patch: Partial<SeriesPromptDraft>) => void;
    onGenerate: () => void;
    onCopy: () => void;
    onMoveUp: () => void;
    onMoveDown: () => void;
    onDelete: () => void;
}) {
    const statusView = {
        draft: { label: "待生成", color: undefined },
        running: { label: "生成中", color: "processing" },
        success: { label: "已完成", color: "success" },
        failed: { label: "失败", color: "error" },
    }[draft.status];
    return (
        <article className="rounded-lg border border-zinc-200 bg-zinc-50 p-3 dark:border-zinc-800 dark:bg-zinc-950">
            <div className="mb-2 flex items-center justify-between gap-2">
                <Input value={draft.title} className="max-w-[280px]" placeholder={`第 ${index + 1} 张标题`} onChange={(event) => onChange({ title: event.target.value })} />
                <div className="flex shrink-0 items-center gap-1">
                    <Tag className="m-0" color={statusView.color}>{statusView.label}</Tag>
                    <Button size="small" icon={<Copy className="size-3.5" />} onClick={onCopy} />
                    <Button size="small" disabled={isFirst} icon={<ArrowUp className="size-3.5" />} onClick={onMoveUp} />
                    <Button size="small" disabled={isLast} icon={<ArrowDown className="size-3.5" />} onClick={onMoveDown} />
                    <Button size="small" danger icon={<Trash2 className="size-3.5" />} onClick={onDelete} />
                    <Button size="small" type="primary" loading={draft.status === "running"} disabled={draft.status === "success"} icon={<Play className="size-3.5" />} onClick={onGenerate}>
                        生成
                    </Button>
                </div>
            </div>
            <Input.TextArea value={draft.prompt} autoSize={{ minRows: 3, maxRows: 7 }} onChange={(event) => onChange({ prompt: event.target.value, status: draft.status === "success" ? "draft" : draft.status })} />
            {draft.error ? <div className="mt-2 rounded-md bg-red-100 px-2.5 py-1.5 text-xs text-red-600 dark:bg-red-950/40 dark:text-red-300">{draft.error}</div> : null}
        </article>
    );
}


export { WorkflowEditorModal } from "./creative-workflow-editor-modal";


export function WorkflowVariableInput({ variable, value, onChange }: { variable: WorkflowVariable; value: string; onChange: (value: string) => void }) {
    return (
        <label className="block space-y-1.5 text-sm">
            <span className="flex items-center gap-1 font-medium">
                {variable.label || variable.key}
                {variable.required ? <span className="text-red-500">*</span> : null}
            </span>
            {variable.type === "textarea" ? (
                <Input.TextArea autoSize={{ minRows: 3, maxRows: 6 }} value={value} placeholder={variable.placeholder || variable.defaultValue} onChange={(event) => onChange(event.target.value)} />
            ) : variable.type === "select" ? (
                <Select className="w-full" value={value || undefined} placeholder={variable.placeholder || "请选择"} options={variable.options.map((item) => ({ value: item, label: item }))} onChange={onChange} />
            ) : variable.type === "boolean" ? (
                <Switch checked={value === "true"} onChange={(checked) => onChange(String(checked))} />
            ) : (
                <Input type={variable.type === "number" ? "number" : "text"} value={value} placeholder={variable.placeholder || variable.defaultValue} onChange={(event) => onChange(event.target.value)} />
            )}
        </label>
    );
}

export function InfoPill({ label, value }: { label: string; value: string }) {
    return (
        <div className="rounded-md bg-zinc-100 px-3 py-2 dark:bg-zinc-950">
            <div>{label}</div>
            <div className="mt-1 truncate text-zinc-900 dark:text-zinc-100">{value}</div>
        </div>
    );
}