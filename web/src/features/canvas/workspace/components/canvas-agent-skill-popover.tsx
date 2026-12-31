import { useEffect, useMemo, useRef, useState, type CSSProperties } from "react";
import { createPortal } from "react-dom";
import { Check, FileUp, Pencil, Search, Trash2, Wrench } from "lucide-react";
import { App, Button, Empty, Form, Input, Modal, Spin, Tooltip } from "antd";

import { AgentSkillCover, AgentSkillCoverEditor } from "@/shared/components/agent-skill-cover";
import { CANVAS_GLASS_BACKDROP_CLASS, canvasThemes } from "@/shared/lib/canvas-theme";
import { AGENT_SKILL_CONTENT_MAX_LENGTH, type AgentSkill } from "@/shared/api/agent-skills";
import { useAgentSkillStore } from "@/shared/stores/use-agent-skill-store";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { useUserStore } from "@/shared/stores/use-user-store";

type CanvasAgentSkillPopoverProps = {
    pinnedSkillIds?: string[];
    onTogglePin: (skillId: string) => void;
    onRemovePinned?: (skillId: string) => void;
    onInsertMention?: (skillId: string) => void;
};

/**
 * 创作技能固定与快捷点名面板（对齐渐进懒加载架构）：
 * - 勾选即固定到当前对话（携带 pinnedSkillIds，按需读取，绝不污染消息正文）；
 * - 右侧快捷按钮或输入框键入 `/` / `、` 可在本轮正文显式点名技能；
 * - 入口按钮在有固定技能时展示高亮底色与数量角标。
 */
export function CanvasAgentSkillPopover({
    pinnedSkillIds = [],
    onTogglePin,
    onRemovePinned,
    onInsertMention,
}: CanvasAgentSkillPopoverProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const isDark = colorTheme === "dark";
    const token = useUserStore((state) => state.user?.id ?? "");
    const systemSkills = useAgentSkillStore((state) => state.systemSkills);
    const userSkills = useAgentSkillStore((state) => state.userSkills);
    const isLoading = useAgentSkillStore((state) => state.isLoading);
    const loadSkills = useAgentSkillStore((state) => state.loadSkills);
    const importSkill = useAgentSkillStore((state) => state.importSkill);
    const updateSkill = useAgentSkillStore((state) => state.updateSkill);
    const deleteSkill = useAgentSkillStore((state) => state.deleteSkill);
    const { message, modal } = App.useApp();
    const [form] = Form.useForm<Pick<AgentSkill, "name" | "description" | "coverUrl" | "coverStorageKey" | "content">>();
    const fileInputRef = useRef<HTMLInputElement>(null);
    const buttonRef = useRef<HTMLSpanElement>(null);
    const panelRef = useRef<HTMLDivElement>(null);
    const [open, setOpen] = useState(false);
    const [buttonRect, setButtonRect] = useState<DOMRect | null>(null);
    const [tab, setTab] = useState<"system" | "user">("system");
    const [query, setQuery] = useState("");
    const [editingSkill, setEditingSkill] = useState<AgentSkill | null>(null);
    const [isSaving, setIsSaving] = useState(false);
    const editingCoverUrl = Form.useWatch("coverUrl", form);
    const editingCoverStorageKey = Form.useWatch("coverStorageKey", form);

    const pinnedSet = useMemo(() => new Set(pinnedSkillIds), [pinnedSkillIds]);

    useEffect(() => {
        if (open || (pinnedSkillIds.length > 0 && !systemSkills.length && !userSkills.length)) {
            void loadSkills().catch((error) => {
                if (open) message.error(error instanceof Error ? error.message : "技能目录加载失败");
            });
        }
    }, [loadSkills, message, open, pinnedSkillIds.length, systemSkills.length, token, userSkills.length]);

    useEffect(() => {
        if (!open) return;
        const syncPosition = () => setButtonRect(buttonRef.current?.getBoundingClientRect() || null);
        const closeOnOutsidePointer = (event: PointerEvent) => {
            const target = event.target;
            if (!(target instanceof Node)) return;
            if (buttonRef.current?.contains(target) || panelRef.current?.contains(target)) return;
            if (document.activeElement instanceof HTMLElement && panelRef.current?.contains(document.activeElement)) document.activeElement.blur();
            setOpen(false);
        };

        syncPosition();
        window.addEventListener("resize", syncPosition);
        window.addEventListener("scroll", syncPosition, true);
        window.addEventListener("pointerdown", closeOnOutsidePointer, true);
        return () => {
            window.removeEventListener("resize", syncPosition);
            window.removeEventListener("scroll", syncPosition, true);
            window.removeEventListener("pointerdown", closeOnOutsidePointer, true);
        };
    }, [open]);

    const skills = useMemo(() => {
        const keyword = query.trim().toLowerCase();
        return (tab === "system" ? systemSkills : userSkills)
            .filter((skill) => skill.enabled)
            .filter((skill) => !keyword || `${skill.name} ${skill.description}`.toLowerCase().includes(keyword));
    }, [query, systemSkills, tab, userSkills]);

    const pinnedSummaryTooltip = useMemo(() => {
        if (!pinnedSkillIds.length) return "技能库 · 固定到当前对话或输入 / 点名";
        const allById = new Map([...systemSkills, ...userSkills].map((skill) => [skill.id, skill.name]));
        const names = pinnedSkillIds.map((id) => allById.get(id)).filter((name): name is string => Boolean(name));
        if (!names.length) return `本对话已固定 ${pinnedSkillIds.length} 个技能`;
        return `本对话已固定：${names.join("、")}`;
    }, [pinnedSkillIds, systemSkills, userSkills]);

    const removeSkill = (skill: AgentSkill) => {
        modal.confirm({
            title: `删除「${skill.name}」？`,
            content: "删除后无法恢复，已发送的历史消息不会被删除。",
            okText: "删除",
            okButtonProps: { danger: true },
            cancelText: "取消",
            onOk: async () => {
                await deleteSkill(skill.id);
                if (pinnedSet.has(skill.id)) onRemovePinned?.(skill.id);
                message.success("Skill 已删除");
            },
        });
    };

    const editSkill = (skill: AgentSkill) => {
        form.setFieldsValue({ name: skill.name, description: skill.description, coverUrl: skill.coverUrl, coverStorageKey: skill.coverStorageKey, content: skill.content });
        setEditingSkill(skill);
        setOpen(false);
    };

    const saveEditingSkill = async () => {
        if (!editingSkill) return;
        setIsSaving(true);
        try {
            await updateSkill(editingSkill.id, await form.validateFields());
            setEditingSkill(null);
            message.success("Skill 已保存");
        } catch (error) {
            if (error instanceof Error) message.error(error.message);
        } finally {
            setIsSaving(false);
        }
    };

    const borderColor = isDark ? "rgba(255, 255, 255, 0.10)" : "rgba(24, 24, 27, 0.09)";
    const surfaceBg = isDark ? "rgba(255, 255, 255, 0.045)" : "rgba(24, 24, 27, 0.04)";
    const activeSegBg = isDark ? "rgba(255, 255, 255, 0.14)" : "#ffffff";

    const content = (
        <div className="flex w-full flex-col">
            <div className="flex h-11 shrink-0 items-center justify-between gap-2 border-b px-4" style={{ borderColor }}>
                <div className="flex items-center gap-2 text-[13px] font-semibold leading-5">
                    <span>创作技能</span>
                    {tab === "user" ? (
                        <button
                            type="button"
                            onClick={() => fileInputRef.current?.click()}
                            className="inline-flex h-6 cursor-pointer items-center gap-1 rounded-md border px-2 text-[11px] font-medium leading-4 transition-colors hover:bg-black/5 dark:hover:bg-white/10"
                            style={{ borderColor, color: theme.node.muted }}
                        >
                            <FileUp className="size-3" />
                            <span>导入</span>
                        </button>
                    ) : null}
                </div>
                <div className="inline-flex shrink-0 rounded-[8px] p-0.5" style={{ background: surfaceBg }}>
                    <button
                        type="button"
                        className="h-6 cursor-pointer rounded-[6px] px-2.5 text-[11px] font-medium leading-4 transition-colors"
                        style={tab === "system" ? { background: activeSegBg, color: theme.node.text, boxShadow: "0 1px 2px rgba(0,0,0,0.12)" } : { color: theme.node.muted }}
                        onClick={() => setTab("system")}
                    >
                        通用
                    </button>
                    <button
                        type="button"
                        className="h-6 cursor-pointer rounded-[6px] px-2.5 text-[11px] font-medium leading-4 transition-colors"
                        style={tab === "user" ? { background: activeSegBg, color: theme.node.text, boxShadow: "0 1px 2px rgba(0,0,0,0.12)" } : { color: theme.node.muted }}
                        onClick={() => setTab("user")}
                    >
                        我的
                    </button>
                </div>
            </div>

            <div className="px-4 pb-2 pt-3">
                <div
                    className="flex h-8 items-center gap-2 rounded-[9px] border border-transparent px-2.5 transition-colors focus-within:border-foreground/20 focus-within:bg-transparent"
                    style={{ background: surfaceBg }}
                >
                    <Search className="size-3.5 shrink-0 opacity-50" />
                    <input
                        type="text"
                        placeholder="搜索技能…"
                        value={query}
                        onChange={(event) => setQuery(event.target.value)}
                        className="min-w-0 flex-1 border-0 bg-transparent text-[12px] leading-[18px] outline-none"
                        style={{ color: theme.node.text }}
                    />
                    {query ? (
                        <button
                            type="button"
                            aria-label="清空搜索"
                            onClick={() => setQuery("")}
                            className="cursor-pointer text-xs opacity-50 hover:opacity-100"
                        >
                            ×
                        </button>
                    ) : null}
                </div>
            </div>

            <div className="max-h-[268px] overflow-y-auto px-1.5 pb-1.5">
                <Spin spinning={isLoading}>
                    {skills.length ? (
                        <div className="flex flex-col gap-0.5">
                            {skills.map((skill) => {
                                const pinned = pinnedSet.has(skill.id);
                                return (
                                    <div
                                        key={skill.id}
                                        className="group flex items-center gap-2 rounded-[10px] px-2 py-1.5 transition-colors hover:bg-[var(--skill-hover-bg)]"
                                        style={{
                                            "--skill-hover-bg": theme.toolbar.itemHover,
                                            background: pinned
                                                ? isDark
                                                    ? "rgba(255, 255, 255, 0.075)"
                                                    : "rgba(24, 24, 27, 0.055)"
                                                : undefined,
                                        } as CSSProperties}
                                    >
                                        <button
                                            type="button"
                                            className="flex min-w-0 flex-1 cursor-pointer items-center gap-2.5 text-left"
                                            onClick={() => {
                                                if (onInsertMention) onInsertMention(skill.id);
                                                else onTogglePin(skill.id);
                                                setOpen(false);
                                            }}
                                        >
                                            <AgentSkillCover
                                                name={skill.name}
                                                coverUrl={skill.coverUrl}
                                                coverStorageKey={skill.coverStorageKey}
                                                size={30}
                                                borderColor={borderColor}
                                                background={surfaceBg}
                                            />
                                            <span className="min-w-0 flex-1">
                                                <span className="block truncate text-[12px] font-medium leading-[18px]">{skill.name}</span>
                                                <span className="mt-0.5 block truncate text-[11px] leading-4" style={{ color: theme.node.muted }}>
                                                    {skill.description || "自定义创作工作流"}
                                                </span>
                                            </span>
                                        </button>
                                        <span className="flex shrink-0 items-center gap-0.5">
                                            {tab === "user" ? (
                                                <span className="flex items-center opacity-0 transition-opacity group-hover:opacity-100">
                                                    <Button type="text" shape="circle" size="small" icon={<Pencil className="size-3.5" />} aria-label={`编辑 ${skill.name}`} onClick={() => editSkill(skill)} />
                                                    <Button type="text" shape="circle" size="small" icon={<Trash2 className="size-3.5" />} aria-label={`删除 ${skill.name}`} onClick={() => removeSkill(skill)} />
                                                </span>
                                            ) : null}
                                            {!onInsertMention && pinned ? (
                                                <Check className="size-3.5 shrink-0" strokeWidth={2.4} style={{ color: theme.node.text }} aria-hidden="true" />
                                            ) : null}
                                        </span>
                                    </div>
                                );
                            })}
                        </div>
                    ) : (
                        <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={tab === "system" ? "暂无通用技能" : "导入 Markdown 或文本创建个人技能"} />
                    )}
                </Spin>
            </div>

            <div
                className="flex items-center justify-between border-t px-4 py-2.5 text-[11px] leading-4"
                style={{
                    borderColor,
                    background: isDark ? "rgba(255, 255, 255, 0.024)" : "rgba(15, 23, 42, 0.02)",
                    color: theme.node.faint,
                }}
            >
                <span>点击插入到输入框</span>
                <span>输入 @ 或 / 快捷点名</span>
            </div>

            <input
                ref={fileInputRef}
                type="file"
                accept=".md,.markdown,.txt,text/markdown,text/plain"
                hidden
                onChange={async (event) => {
                    const file = event.target.files?.[0];
                    event.target.value = "";
                    if (!file) return;
                    try {
                        const skill = await importSkill(file);
                        if (!pinnedSet.has(skill.id)) onTogglePin(skill.id);
                        message.success("Skill 已导入并选中");
                    } catch (error) {
                        message.error(error instanceof Error ? error.message : "Skill 导入失败");
                    }
                }}
            />
        </div>
    );

    const panel = open && buttonRect ? (() => {
        const width = 368;
        const gap = 8;
        const margin = 12;
        const style = {
            position: "fixed",
            zIndex: 1200,
            width,
            left: Math.max(margin, Math.min(window.innerWidth - width - margin, buttonRect.left)),
            bottom: window.innerHeight - buttonRect.top + gap,
            maxHeight: Math.max(260, buttonRect.top - margin * 2),
            background: isDark ? "rgba(22, 22, 26, 0.96)" : "rgba(255, 255, 255, 0.96)",
            border: `1px solid ${borderColor}`,
            borderRadius: 16,
            boxShadow: isDark
                ? "0 24px 56px rgba(0, 0, 0, 0.58), 0 2px 10px rgba(0, 0, 0, 0.34)"
                : "0 20px 50px rgba(15, 23, 42, 0.12), 0 2px 8px rgba(15, 23, 42, 0.05)",
            overflow: "hidden",
            color: theme.node.text,
            fontSize: 12,
            lineHeight: "18px",
        } as const;

        return createPortal(
            <div
                ref={panelRef}
                className={`canvas-image-settings-popover ${CANVAS_GLASS_BACKDROP_CLASS}`}
                style={style}
                onPointerDown={(event) => event.stopPropagation()}
                onMouseDown={(event) => event.stopPropagation()}
                onClick={(event) => event.stopPropagation()}
            >
                {content}
            </div>,
            document.body,
        );
    })() : null;

    const hasPinned = pinnedSkillIds.length > 0;

    return (
        <>
            <span ref={buttonRef} className="relative inline-flex">
                <Tooltip title={pinnedSummaryTooltip} open={open ? false : undefined}>
                    <Button
                        type="text"
                        className="!h-7 !min-w-7 !rounded-lg !px-1.5"
                        style={{
                            color: hasPinned ? (isDark ? "#c4b5fd" : "#6d28d9") : theme.node.muted,
                            background: hasPinned
                                ? (isDark ? "rgba(139, 92, 246, 0.16)" : "rgba(124, 58, 237, 0.08)")
                                : undefined,
                        }}
                        aria-label="创作技能"
                        aria-expanded={open}
                        onClick={() => setOpen((current) => !current)}
                    >
                        <span className="inline-flex items-center gap-1">
                            <Wrench className="size-3.5" />
                            {hasPinned ? (
                                <span className="text-[11px] font-semibold tabular-nums leading-none">
                                    {pinnedSkillIds.length}
                                </span>
                            ) : null}
                        </span>
                    </Button>
                </Tooltip>
            </span>
            {panel}
            <Modal title="编辑 Skill" open={Boolean(editingSkill)} width={920} footer={null} destroyOnHidden onCancel={() => setEditingSkill(null)}>
                <Form form={form} layout="vertical" requiredMark={false}>
                    <Form.Item name="coverUrl" hidden><Input /></Form.Item>
                    <Form.Item name="coverStorageKey" hidden><Input /></Form.Item>
                    <div className="grid gap-5 md:grid-cols-[300px_minmax(0,1fr)]">
                        <div>
                            <Form.Item name="name" label="名称" rules={[{ required: true, message: "请输入 Skill 名称" }]}><Input /></Form.Item>
                            <Form.Item name="description" label="描述"><Input.TextArea rows={3} /></Form.Item>
                            <Form.Item label="封面图片">
                                <AgentSkillCoverEditor name={editingSkill?.name || "Skill"} coverUrl={editingCoverUrl} coverStorageKey={editingCoverStorageKey} borderColor={theme.node.stroke} background={theme.node.fill} onChange={(value) => form.setFieldsValue(value)} />
                            </Form.Item>
                            <div className="flex justify-end">
                                <Button type="primary" loading={isSaving} onClick={() => void saveEditingSkill()}>保存</Button>
                            </div>
                        </div>
                        <Form.Item name="content" label="Skill 内容" style={{ marginBottom: 16 }} rules={[{ required: true, message: "请输入 Skill 内容" }]}>
                            <Input.TextArea count={{ max: AGENT_SKILL_CONTENT_MAX_LENGTH, strategy: (value) => Array.from(value).length, show: ({ count, maxLength }) => `${count} / ${maxLength}`, exceedFormatter: (value, { max }) => Array.from(value).slice(0, max).join("") }} style={{ height: "min(480px, calc(100vh - 250px))", resize: "none" }} />
                        </Form.Item>
                    </div>
                </Form>
            </Modal>
        </>
    );
}
