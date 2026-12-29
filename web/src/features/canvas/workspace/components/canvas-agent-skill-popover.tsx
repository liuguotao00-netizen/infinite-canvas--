import { useEffect, useMemo, useRef, useState, type CSSProperties } from "react";
import { createPortal } from "react-dom";
import { Check, CornerDownLeft, FileUp, Pencil, Search, Trash2, Wrench } from "lucide-react";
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

    const content = (
        <div className="w-full">
            <div className="relative mb-2 flex items-center justify-between gap-2">
                <div>
                    <div className="flex items-center gap-2 text-base font-semibold">
                        <span>创作技能</span>
                        {pinnedSkillIds.length > 0 ? (
                            <span
                                className="rounded-full px-1.5 py-0.5 text-[11px] font-medium leading-none"
                                style={{
                                    background: isDark ? "rgba(139, 92, 246, 0.2)" : "rgba(124, 58, 237, 0.1)",
                                    color: isDark ? "#c4b5fd" : "#6d28d9",
                                }}
                            >
                                已固定 {pinnedSkillIds.length}
                            </span>
                        ) : null}
                    </div>
                    <div className="mt-0.5 text-[11.5px]" style={{ color: theme.node.muted }}>
                        勾选固定到本对话（按需加载），或输入 / 在句中点名
                    </div>
                </div>
                {tab === "user" ? (
                    <Button size="small" icon={<FileUp className="size-3.5" />} onClick={() => fileInputRef.current?.click()}>导入</Button>
                ) : null}
            </div>
            <div className="mb-2.5 flex items-center gap-2">
                <div className="flex shrink-0 rounded-lg p-0.5" style={{ background: theme.node.fill }}>
                    <button type="button" className="cursor-pointer rounded-md px-3 py-1 text-xs" style={tab === "system" ? { background: theme.toolbar.activeBg, color: theme.toolbar.activeText } : { color: theme.node.muted }} onClick={() => setTab("system")}>通用</button>
                    <button type="button" className="cursor-pointer rounded-md px-3 py-1 text-xs" style={tab === "user" ? { background: theme.toolbar.activeBg, color: theme.toolbar.activeText } : { color: theme.node.muted }} onClick={() => setTab("user")}>我的</button>
                </div>
                <Input allowClear size="small" prefix={<Search className="size-3.5 opacity-55" />} placeholder="搜索技能" value={query} onChange={(event) => setQuery(event.target.value)} />
            </div>
            <div className="h-[264px] overflow-y-auto">
                <Spin spinning={isLoading}>
                    {skills.length ? skills.map((skill) => {
                        const pinned = pinnedSet.has(skill.id);
                        return (
                            <div
                                key={skill.id}
                                className="group flex items-center gap-2 rounded-xl px-2 py-2 transition hover:bg-[var(--skill-hover-bg)]"
                                style={{ "--skill-hover-bg": theme.toolbar.itemHover } as CSSProperties}
                            >
                                <button
                                    type="button"
                                    className="flex min-w-0 flex-1 cursor-pointer items-center gap-2.5 text-left"
                                    aria-pressed={pinned}
                                    onClick={() => onTogglePin(skill.id)}
                                >
                                    <AgentSkillCover name={skill.name} coverUrl={skill.coverUrl} coverStorageKey={skill.coverStorageKey} borderColor={theme.node.stroke} background={theme.node.fill} />
                                    <span className="min-w-0 flex-1">
                                        <span className="block truncate text-sm font-medium">{skill.name}</span>
                                        <span className="block truncate text-xs opacity-55">{skill.description || "自定义创作工作流"}</span>
                                    </span>
                                    <span
                                        className="grid size-4.5 shrink-0 place-items-center rounded-[5px] border transition-colors"
                                        style={{
                                            borderColor: pinned
                                                ? (isDark ? "#a78bfa" : "#7c3aed")
                                                : theme.node.stroke,
                                            background: pinned
                                                ? (isDark ? "rgba(139, 92, 246, 0.28)" : "#7c3aed")
                                                : "transparent",
                                            color: pinned ? "#ffffff" : "transparent",
                                        }}
                                        aria-hidden="true"
                                    >
                                        <Check className="size-3" strokeWidth={2.5} />
                                    </span>
                                </button>
                                <span className="flex shrink-0 items-center opacity-0 transition group-hover:opacity-100">
                                    {onInsertMention ? (
                                        <Tooltip title="插入到输入框（本轮点名）">
                                            <Button
                                                type="text"
                                                shape="circle"
                                                size="small"
                                                icon={<CornerDownLeft className="size-3.5" />}
                                                aria-label={`点名 ${skill.name}`}
                                                onClick={() => {
                                                    onInsertMention(skill.id);
                                                    setOpen(false);
                                                }}
                                            />
                                        </Tooltip>
                                    ) : null}
                                    {tab === "user" ? (
                                        <>
                                            <Button type="text" shape="circle" size="small" icon={<Pencil className="size-3.5" />} aria-label={`编辑 ${skill.name}`} onClick={() => editSkill(skill)} />
                                            <Button type="text" shape="circle" size="small" icon={<Trash2 className="size-3.5" />} aria-label={`删除 ${skill.name}`} onClick={() => removeSkill(skill)} />
                                        </>
                                    ) : null}
                                </span>
                            </div>
                        );
                    }) : <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={tab === "system" ? "暂无通用技能" : "导入 Markdown 或文本创建个人技能"} />}
                </Spin>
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
                        message.success("Skill 已导入并固定到当前对话");
                    } catch (error) {
                        message.error(error instanceof Error ? error.message : "Skill 导入失败");
                    }
                }}
            />
        </div>
    );

    const panel = open && buttonRect ? (() => {
        const width = 408;
        const gap = 8;
        const margin = 12;
        const style = {
            position: "fixed",
            zIndex: 1200,
            width,
            left: Math.max(margin, Math.min(window.innerWidth - width - margin, buttonRect.left)),
            bottom: window.innerHeight - buttonRect.top + gap,
            maxHeight: Math.max(260, buttonRect.top - margin * 2),
            background: theme.toolbar.glass,
            border: `1px solid ${theme.toolbar.glassBorder}`,
            borderRadius: 16,
            boxShadow: isDark
                ? "0 20px 56px rgba(0, 0, 0, 0.54)"
                : "0 18px 54px rgba(24, 24, 27, 0.14)",
            padding: 16,
            overflowY: "auto",
            color: theme.node.text,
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
