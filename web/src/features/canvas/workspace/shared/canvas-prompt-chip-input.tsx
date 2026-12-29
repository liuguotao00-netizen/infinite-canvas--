import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { CSSProperties, KeyboardEvent, MutableRefObject } from "react";

import { Image } from "antd";
import { Wrench } from "lucide-react";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useAgentSkillStore } from "@/shared/stores/use-agent-skill-store";
import { useKnowledgeStore } from "@/shared/stores/use-knowledge-store";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type CanvasAssistantReference } from "@/shared/types/canvas";
import {
    findCanvasResourceAutoLinkMatch,
    formatReferenceMentionLabel,
    matchActiveKnowledgeHash,
    matchActiveMention,
    matchActiveSkillSlash,
    parsePromptTokens,
    stripLeadingAt,
} from "@/features/canvas/lib/canvas-prompt-tokens";
import { observeCanvasEditorWheelZoom } from "@/features/canvas/viewport/browser";
import { type CanvasResourceReference } from "../utils/canvas-resource-references";
import { dismissReferenceChipHoverPreview } from "../primitives/canvas-mention-hover-preview";
import {
    MentionMenu,
    SkillSlashMenu,
    type SkillSlashCandidate,
    appendReferenceChip,
    cleanupStaleTrailingBreaks,
    createReferenceChip,
    createSkillChip,
    deleteAdjacentChip,
    deleteCharsBeforeCaret,
    getCaretRect,
    insertPromptLineBreak,
    isEmptyEditorPlaceholder,
    placeCaretAtEnd,
    referenceIdsFromEditor,
    removeActiveMention,
    removeActiveSkillSlash,
    removeReferenceChip,
    serializePromptEditor,
    serializePromptNodes,
    syncReferenceChipPreview,
    textBeforeCaret,
} from "./canvas-prompt-chip-parts";
import {
    KnowledgeHashMenu,
    createKnowledgeChip,
    removeActiveKnowledgeHash,
    type KnowledgeHashCandidate,
} from "./canvas-prompt-knowledge-parts";

export type CanvasPromptChipInputActions = {
    insertReference: (reference: CanvasResourceReference) => void;
    insertSkill: (skillId: string) => void;
    insertKnowledge: (sourceId: string) => void;
    focus: () => void;
};

type CanvasPromptChipInputProps = {
    value: string;
    references: CanvasResourceReference[];
    onChange: (value: string) => void;
    onReferenceIdsChange?: (nodeIds: string[]) => void;
    onSubmit?: (value?: string, referenceIds?: string[]) => void;
    onPasteImage?: (file: File) => void;
    pendingReferences?: CanvasResourceReference[];
    /** 开启后在行首或空白后键入 `/` 或 `、` 弹出技能点名菜单。 */
    enableSkillSlash?: boolean;
    /** 开启后在行首或空白后键入 `#` 弹出私有知识库点名菜单。 */
    enableKnowledgeHash?: boolean;
    readOnly?: boolean;
    /** 默认 `true`（普通 Enter 提交）；设为 `false` 时普通 Enter 换行、`Mod+Enter` 触发 `onSubmit`。 */
    sendOnEnter?: boolean;
    /** 可选的 `@` 候选菜单顶部小标题（如「插入已选区域」）。 */
    mentionMenuTitle?: string;
    /** 大于 0 且变化时自动聚焦并将光标定位至末尾，便于画框后直接输入。 */
    focusEndTrigger?: number;
    /** 显式无障碍标签，未提供时回退为 `placeholder`。 */
    ariaLabel?: string;
    /** 开启后在非只读芯片末尾渲染轻巧移除键，便于鼠标一键取消引用。 */
    removableChips?: boolean;
    /** 移除尚未转正的画布选中待定芯片时触发，通知上层跳过本次自动附带。 */
    onPendingReferenceRemove?: (nodeId: string) => void;
    /** 命令式操作句柄：供参考栏等外部控件向光标处插入 `@引用` 芯片。 */
    actionsRef?: MutableRefObject<CanvasPromptChipInputActions | null>;
    /** 开启后输入无歧义素材序号或名称（如 `图1`）按 `Tab` 自动转换为参考芯片。 */
    autoLinkEnabled?: boolean;
    containerClassName?: string;
    className?: string;
    style?: CSSProperties;
    placeholder?: string;
    placeholderClassName?: string;
};

type MentionState = {
    query: string;
    rect: DOMRect | null;
};

export function CanvasPromptChipInput({
    value,
    references,
    onChange,
    onReferenceIdsChange,
    onSubmit,
    onPasteImage,
    pendingReferences,
    enableSkillSlash = false,
    enableKnowledgeHash = false,
    readOnly,
    sendOnEnter = true,
    mentionMenuTitle,
    focusEndTrigger,
    ariaLabel,
    removableChips = false,
    onPendingReferenceRemove,
    actionsRef,
    autoLinkEnabled = false,
    containerClassName,
    className,
    style,
    placeholder,
    placeholderClassName,
}: CanvasPromptChipInputProps) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const systemSkills = useAgentSkillStore((state) => state.systemSkills);
    const userSkills = useAgentSkillStore((state) => state.userSkills);
    const loadSkills = useAgentSkillStore((state) => state.loadSkills);
    const userKnowledgeSources = useKnowledgeStore((state) => state.userSources);
    const loadKnowledgeSources = useKnowledgeStore((state) => state.loadSources);
    const editorRef = useRef<HTMLDivElement>(null);
    const caretRangeRef = useRef<Range | null>(null);
    const skillIconRef = useRef<SVGSVGElement>(null);
    const composingRef = useRef(false);
    const rafRef = useRef<number | null>(null);
    const blurTimerRef = useRef<number | null>(null);
    const [isComposing, setIsComposing] = useState(false);

    const enabledSkills = useMemo<SkillSlashCandidate[]>(
        () => [...systemSkills, ...userSkills]
            .filter((skill) => skill.enabled)
            .map((skill) => ({ id: skill.id, name: skill.name, description: skill.description, source: skill.source })),
        [systemSkills, userSkills],
    );
    const skillById = useMemo(() => new Map(enabledSkills.map((skill) => [skill.id, skill])), [enabledSkills]);
    const activeKnowledgeSources = useMemo<KnowledgeHashCandidate[]>(
        () => userKnowledgeSources
            .filter((source) => source.status !== "disabled")
            .map((source) => ({
                id: source.id,
                name: source.name,
                description: source.description,
                entryCount: source.entryCount,
            })),
        [userKnowledgeSources],
    );
    const knowledgeById = useMemo(
        () => new Map(userKnowledgeSources.map((source) => [source.id, source])),
        [userKnowledgeSources],
    );

    // 正文包含 @[skill:...] 或开启斜杠点名时按需静默预热技能目录，确保芯片即时渲染真实技能名而非「技能包」。
    const hasSkillToken = value.includes("@[skill:");
    useEffect(() => {
        if ((!hasSkillToken && !enableSkillSlash) || systemSkills.length || userSkills.length) return;
        void loadSkills().catch(() => undefined);
    }, [enableSkillSlash, hasSkillToken, loadSkills, systemSkills.length, userSkills.length]);

    // 正文包含 @[knowledge:...] 或开启 # 点名时按需静默预热私有知识库，确保气泡与输入态均渲染真实名称。
    const hasKnowledgeToken = value.includes("@[knowledge:");
    useEffect(() => {
        if ((!hasKnowledgeToken && !enableKnowledgeHash) || userKnowledgeSources.length) return;
        void loadKnowledgeSources().catch(() => undefined);
    }, [enableKnowledgeHash, hasKnowledgeToken, loadKnowledgeSources, userKnowledgeSources.length]);

    useEffect(() => {
        const editor = editorRef.current;
        if (editor) return observeCanvasEditorWheelZoom(editor);
    }, []);

    useEffect(() => () => {
        dismissReferenceChipHoverPreview();
        if (rafRef.current !== null) {
            window.cancelAnimationFrame(rafRef.current);
            rafRef.current = null;
        }
        if (blurTimerRef.current !== null) {
            window.clearTimeout(blurTimerRef.current);
            blurTimerRef.current = null;
        }
    }, []);

    const scheduleFrame = (task: () => void) => {
        if (rafRef.current !== null) window.cancelAnimationFrame(rafRef.current);
        rafRef.current = window.requestAnimationFrame(() => {
            rafRef.current = null;
            task();
        });
    };

    const lastEmittedRef = useRef(value);
    const [mention, setMention] = useState<MentionState | null>(null);
    const [skillSlash, setSkillSlash] = useState<MentionState | null>(null);
    const [knowledgeHash, setKnowledgeHash] = useState<MentionState | null>(null);
    const [activeIndex, setActiveIndex] = useState(0);
    const [imagePreview, setImagePreview] = useState<string | null>(null);
    const activeReferences = useMemo(() => references.filter((reference) => reference.active), [references]);
    const referenceByKey = useMemo(
        () => new Map(activeReferences.map((reference) => [stripLeadingAt(reference.mentionToken || reference.label), reference])),
        [activeReferences],
    );
    const activeLabels = useMemo(
        () => Array.from(referenceByKey.keys()).sort((left, right) => right.length - left.length),
        [referenceByKey],
    );
    const tokens = useMemo(() => parsePromptTokens(value, activeLabels), [activeLabels, value]);
    const candidates = useMemo(() => {
        if (!mention) return [];
        const query = mention.query.trim().toLowerCase();
        if (!query) return activeReferences;
        return activeReferences.filter((reference) =>
            `${reference.label} ${reference.mentionToken || ""} ${reference.title} ${reference.kind} ${reference.text || ""}`.toLowerCase().includes(query),
        );
    }, [activeReferences, mention]);
    const mentionSkills = useMemo(() => {
        if (!mention || !enableSkillSlash) return [];
        const query = mention.query.trim().toLowerCase();
        if (!query) return enabledSkills;
        return enabledSkills.filter((skill) =>
            `${skill.name} ${skill.description || ""}`.toLowerCase().includes(query),
        );
    }, [enableSkillSlash, enabledSkills, mention]);
    const mentionTotalCount = candidates.length + mentionSkills.length;
    const skillCandidates = useMemo(() => {
        if (!skillSlash) return [];
        const query = skillSlash.query.trim().toLowerCase();
        if (!query) return enabledSkills;
        return enabledSkills.filter((skill) => `${skill.name} ${skill.description || ""} ${skill.id}`.toLowerCase().includes(query));
    }, [enabledSkills, skillSlash]);
    const knowledgeCandidates = useMemo(() => {
        if (!knowledgeHash) return [];
        const query = knowledgeHash.query.trim().toLowerCase();
        if (!query) return activeKnowledgeSources;
        return activeKnowledgeSources.filter((source) =>
            `${source.name} ${source.description || ""}`.toLowerCase().includes(query),
        );
    }, [activeKnowledgeSources, knowledgeHash]);

    const chipRemoveRef = useRef<(chip: HTMLElement, reference: CanvasResourceReference) => void>(() => undefined);
    const skillChipRemoveRef = useRef<(chip: HTMLElement) => void>(() => undefined);
    const knowledgeChipRemoveRef = useRef<(chip: HTMLElement) => void>(() => undefined);
    const chipOptions = useMemo(
        () => (removableChips && !readOnly ? { onRemove: (chip: HTMLElement, reference: CanvasResourceReference) => chipRemoveRef.current(chip, reference) } : undefined),
        [readOnly, removableChips],
    );

    useLayoutEffect(() => {
        const editor = editorRef.current;
        if (!editor) return;
        if (document.activeElement === editor && value === lastEmittedRef.current) {
            // 聚焦编辑态不重绘整棵 DOM 以保留光标，但同步原地刷新已有芯片缩略图与技能名。
            editor.querySelectorAll<HTMLElement>("[data-ref-label]").forEach((chip) => {
                const key = stripLeadingAt(chip.dataset.refLabel || "");
                const reference = referenceByKey.get(key);
                if (reference) syncReferenceChipPreview(chip, reference);
            });
            editor.querySelectorAll<HTMLElement>("[data-skill-mention-id]").forEach((chip) => {
                const skill = skillById.get(chip.dataset.skillMentionId || "");
                const labelEl = chip.querySelector<HTMLElement>("span");
                if (skill && labelEl && labelEl.textContent !== skill.name) {
                    labelEl.textContent = skill.name;
                    chip.title = skill.description ? `${skill.name} · ${skill.description}` : skill.name;
                }
            });
            editor.querySelectorAll<HTMLElement>("[data-knowledge-mention-id]").forEach((chip) => {
                const source = knowledgeById.get(chip.dataset.knowledgeMentionId || "");
                const labelEl = chip.querySelector<HTMLElement>("[data-knowledge-chip-label='true']");
                const expectedText = source ? `# ${source.name}` : "";
                if (source && labelEl && labelEl.textContent !== expectedText) {
                    labelEl.textContent = expectedText;
                    chip.title = source.description ? `${source.name} · ${source.description}` : source.name;
                }
            });
            return;
        }
        dismissReferenceChipHoverPreview();
        editor.textContent = "";
        tokens.forEach((token) => {
            if (token.type === "text") {
                editor.append(document.createTextNode(token.value));
                return;
            }
            if (token.type === "skill") {
                if (skillIconRef.current) {
                    const matched = skillById.get(token.skillId);
                    const chip = createSkillChip(
                        token.skillId,
                        matched?.name || "技能包",
                        theme,
                        skillIconRef.current,
                        {
                            description: matched?.description,
                            onRemove: removableChips && !readOnly ? (target) => skillChipRemoveRef.current(target) : undefined,
                        },
                    );
                    editor.append(chip);
                } else {
                    editor.append(document.createTextNode("技能包"));
                }
                return;
            }
            if (token.type === "knowledge") {
                const matched = knowledgeById.get(token.sourceId);
                const chip = createKnowledgeChip(
                    token.sourceId,
                    matched?.name || "知识库",
                    theme,
                    {
                        description: matched?.description,
                        onRemove: removableChips && !readOnly ? (target) => knowledgeChipRemoveRef.current(target) : undefined,
                    },
                );
                editor.append(chip);
                return;
            }
            const reference = referenceByKey.get(stripLeadingAt(token.label));
            if (reference) {
                const chip = createReferenceChip(reference, theme, setImagePreview, chipOptions);
                chip.dataset.refLabel = token.label;
                editor.append(chip);
            } else {
                editor.append(document.createTextNode(token.label));
            }
        });
        if (value.endsWith("\n")) {
            const sentinel = document.createElement("br");
            sentinel.dataset.trailingBr = "true";
            editor.append(sentinel);
        }
        lastEmittedRef.current = value;
    }, [chipOptions, knowledgeById, readOnly, referenceByKey, removableChips, skillById, theme, tokens, value]);

    useLayoutEffect(() => {
        const editor = editorRef.current;
        if (!editor) return;
        editor.querySelectorAll<HTMLElement>("[data-pending-reference='true']").forEach(removeReferenceChip);
        pendingReferences?.forEach((reference) => appendReferenceChip(editor, reference, theme, setImagePreview, true, caretRangeRef.current, chipOptions));
    }, [chipOptions, pendingReferences, theme]);

    useEffect(() => {
        if (!focusEndTrigger || focusEndTrigger <= 0 || readOnly) return;
        const editor = editorRef.current;
        if (!editor) return;
        editor.focus({ preventScroll: true });
        placeCaretAtEnd(editor);
        editor.scrollTop = editor.scrollHeight;
    }, [focusEndTrigger, readOnly]);

    const emitChange = (nextValue: string) => {
        lastEmittedRef.current = nextValue;
        onChange(nextValue);
        if (editorRef.current) onReferenceIdsChange?.(referenceIdsFromEditor(editorRef.current));
    };

    const commitPendingReferences = () => {
        const editor = editorRef.current;
        const pendingChips = editor?.querySelectorAll<HTMLElement>("[data-pending-reference='true']");
        pendingChips?.forEach((chip) => delete chip.dataset.pendingReference);
        const nextValue = editor ? serializePromptEditor(editor) : value;
        const referenceIds = editor ? referenceIdsFromEditor(editor) : [];
        if (pendingChips?.length) emitChange(nextValue);
        return { value: nextValue, referenceIds };
    };

    const closeMention = () => {
        setMention(null);
        setSkillSlash(null);
        setKnowledgeHash(null);
        setActiveIndex(0);
    };

    const syncMention = () => {
        if (readOnly) {
            closeMention();
            return;
        }
        const selection = window.getSelection();
        const range = selection?.rangeCount ? selection.getRangeAt(0) : null;
        if (range?.collapsed && editorRef.current?.contains(range.startContainer)) caretRangeRef.current = range.cloneRange();
        const before = textBeforeCaret();
        const active = matchActiveMention(before);
        if (active && (activeReferences.length || enableSkillSlash)) {
            if (enableSkillSlash && !enabledSkills.length) void loadSkills().catch(() => undefined);
            setSkillSlash(null);
            setKnowledgeHash(null);
            setMention({ query: active.query, rect: getCaretRect() });
            setActiveIndex(0);
            return;
        }
        if (enableSkillSlash) {
            const slash = matchActiveSkillSlash(before);
            if (slash) {
                if (!enabledSkills.length) void loadSkills().catch(() => undefined);
                setMention(null);
                setKnowledgeHash(null);
                setSkillSlash({ query: slash.query, rect: getCaretRect() });
                setActiveIndex(0);
                return;
            }
        }
        if (enableKnowledgeHash) {
            const hash = matchActiveKnowledgeHash(before);
            if (hash) {
                if (!userKnowledgeSources.length) void loadKnowledgeSources().catch(() => undefined);
                setMention(null);
                setSkillSlash(null);
                setKnowledgeHash({ query: hash.query, rect: getCaretRect() });
                setActiveIndex(0);
                return;
            }
        }
        closeMention();
    };

    const syncFromEditor = () => {
        const editor = editorRef.current;
        if (!editor || readOnly) return;
        cleanupStaleTrailingBreaks(editor);
        if (isEmptyEditorPlaceholder(editor)) editor.replaceChildren();
        emitChange(serializePromptEditor(editor));
        syncMention();
    };

    const insertSkill = (skillId: string, replaceMode: boolean | "slash" | "mention" = false) => {
        const editor = editorRef.current;
        if (!editor || readOnly || !skillIconRef.current) return;
        if (blurTimerRef.current !== null) {
            window.clearTimeout(blurTimerRef.current);
            blurTimerRef.current = null;
        }
        const selection = window.getSelection();
        if (
            selection
            && (!selection.rangeCount || !editor.contains(selection.getRangeAt(0).startContainer))
            && caretRangeRef.current
            && editor.contains(caretRangeRef.current.startContainer)
        ) {
            selection.removeAllRanges();
            selection.addRange(caretRangeRef.current);
        }
        if (replaceMode === true || replaceMode === "slash") removeActiveSkillSlash(editor);
        else if (replaceMode === "mention") removeActiveMention(editor);
        const beforeText = textBeforeCaret();
        const needLeadingSpace = beforeText.length > 0 && !/[\s\u00A0]$/.test(beforeText);
        const matched = skillById.get(skillId);
        const chip = createSkillChip(skillId, matched?.name || "技能包", theme, skillIconRef.current, {
            description: matched?.description,
            onRemove: removableChips && !readOnly ? (target) => skillChipRemoveRef.current(target) : undefined,
        });
        const trailingSpace = document.createTextNode(" ");
        const range = selection?.rangeCount ? selection.getRangeAt(0) : null;
        if (range && editor.contains(range.startContainer)) {
            range.insertNode(trailingSpace);
            range.insertNode(chip);
            if (needLeadingSpace) range.insertNode(document.createTextNode(" "));
            range.setStartAfter(trailingSpace);
            range.collapse(true);
            selection?.removeAllRanges();
            selection?.addRange(range);
            caretRangeRef.current = range.cloneRange();
        } else {
            if (needLeadingSpace) editor.append(document.createTextNode(" "));
            editor.append(chip, trailingSpace);
            placeCaretAtEnd(editor);
        }
        cleanupStaleTrailingBreaks(editor);
        closeMention();
        emitChange(serializePromptEditor(editor));
    };

    const insertReference = (reference: CanvasResourceReference, deletePrefixLength?: number) => {
        const editor = editorRef.current;
        if (!editor || readOnly) return;
        if (blurTimerRef.current !== null) {
            window.clearTimeout(blurTimerRef.current);
            blurTimerRef.current = null;
        }
        const selection = window.getSelection();
        if (
            selection
            && (!selection.rangeCount || !editor.contains(selection.getRangeAt(0).startContainer))
            && caretRangeRef.current
            && editor.contains(caretRangeRef.current.startContainer)
        ) {
            selection.removeAllRanges();
            selection.addRange(caretRangeRef.current);
        }
        if (typeof deletePrefixLength === "number" && deletePrefixLength > 0) {
            deleteCharsBeforeCaret(deletePrefixLength, editor);
        } else {
            removeActiveMention(editor);
        }
        const beforeText = textBeforeCaret();
        const needLeadingSpace = beforeText.length > 0 && !/[\s\u00A0]$/.test(beforeText);
        const chip = createReferenceChip(reference, theme, setImagePreview, chipOptions);
        chip.dataset.refLabel = formatReferenceMentionLabel(reference.label, reference.mentionToken);
        const trailingSpace = document.createTextNode(" ");
        const range = selection?.rangeCount ? selection.getRangeAt(0) : null;
        if (range && editor.contains(range.startContainer)) {
            range.insertNode(trailingSpace);
            range.insertNode(chip);
            if (needLeadingSpace) range.insertNode(document.createTextNode(" "));
            range.setStartAfter(trailingSpace);
            range.collapse(true);
            selection?.removeAllRanges();
            selection?.addRange(range);
            caretRangeRef.current = range.cloneRange();
        } else {
            if (needLeadingSpace) editor.append(document.createTextNode(" "));
            editor.append(chip, trailingSpace);
            placeCaretAtEnd(editor);
        }
        cleanupStaleTrailingBreaks(editor);
        closeMention();
        emitChange(serializePromptEditor(editor));
    };

    const insertKnowledge = (sourceId: string, replaceHash = false) => {
        const editor = editorRef.current;
        if (!editor || readOnly) return;
        if (blurTimerRef.current !== null) {
            window.clearTimeout(blurTimerRef.current);
            blurTimerRef.current = null;
        }
        const selection = window.getSelection();
        if (
            selection
            && (!selection.rangeCount || !editor.contains(selection.getRangeAt(0).startContainer))
            && caretRangeRef.current
            && editor.contains(caretRangeRef.current.startContainer)
        ) {
            selection.removeAllRanges();
            selection.addRange(caretRangeRef.current);
        }
        if (replaceHash) removeActiveKnowledgeHash(editor);
        const beforeText = textBeforeCaret();
        const needLeadingSpace = beforeText.length > 0 && !/[\s\u00A0]$/.test(beforeText);
        const matched = knowledgeById.get(sourceId);
        const chip = createKnowledgeChip(sourceId, matched?.name || "知识库", theme, {
            description: matched?.description,
            onRemove: removableChips && !readOnly ? (target) => knowledgeChipRemoveRef.current(target) : undefined,
        });
        const trailingSpace = document.createTextNode(" ");
        const range = selection?.rangeCount ? selection.getRangeAt(0) : null;
        if (range && editor.contains(range.startContainer)) {
            range.insertNode(trailingSpace);
            range.insertNode(chip);
            if (needLeadingSpace) range.insertNode(document.createTextNode(" "));
            range.setStartAfter(trailingSpace);
            range.collapse(true);
            selection?.removeAllRanges();
            selection?.addRange(range);
            caretRangeRef.current = range.cloneRange();
        } else {
            if (needLeadingSpace) editor.append(document.createTextNode(" "));
            editor.append(chip, trailingSpace);
            placeCaretAtEnd(editor);
        }
        cleanupStaleTrailingBreaks(editor);
        closeMention();
        emitChange(serializePromptEditor(editor));
    };

    const insertReferenceRef = useRef(insertReference);
    insertReferenceRef.current = insertReference;
    const insertSkillRef = useRef(insertSkill);
    insertSkillRef.current = insertSkill;
    const insertKnowledgeRef = useRef(insertKnowledge);
    insertKnowledgeRef.current = insertKnowledge;

    useEffect(() => {
        if (!actionsRef) return;
        actionsRef.current = {
            insertReference: (reference) => {
                const editor = editorRef.current;
                if (editor && document.activeElement !== editor) {
                    editor.focus({ preventScroll: true });
                }
                insertReferenceRef.current(reference);
            },
            insertSkill: (skillId) => {
                const editor = editorRef.current;
                if (editor && document.activeElement !== editor) {
                    editor.focus({ preventScroll: true });
                }
                insertSkillRef.current(skillId, false);
            },
            insertKnowledge: (sourceId) => {
                const editor = editorRef.current;
                if (editor && document.activeElement !== editor) {
                    editor.focus({ preventScroll: true });
                }
                insertKnowledgeRef.current(sourceId, false);
            },
            focus: () => {
                editorRef.current?.focus({ preventScroll: true });
            },
        };
        return () => {
            actionsRef.current = null;
        };
    }, [actionsRef]);

    chipRemoveRef.current = (chip, reference) => {
        const wasPending = chip.dataset.pendingReference === "true";
        removeReferenceChip(chip);
        if (wasPending) {
            if (reference.nodeId) onPendingReferenceRemove?.(reference.nodeId);
            return;
        }
        syncFromEditor();
    };

    skillChipRemoveRef.current = (chip) => {
        removeReferenceChip(chip);
        syncFromEditor();
    };

    knowledgeChipRemoveRef.current = (chip) => {
        removeReferenceChip(chip);
        syncFromEditor();
    };

    const showPlaceholder = !isComposing && !value.trim() && !pendingReferences?.length;

    return (
        <div className={`relative w-full ${containerClassName || ""}`}>
            <Wrench ref={skillIconRef} className="hidden size-3.5 shrink-0" aria-hidden />
            {showPlaceholder && placeholder ? (
                <div className={`pointer-events-none absolute left-3 top-2 text-sm leading-5 ${placeholderClassName || ""}`} style={{ color: theme.node.placeholder }}>
                    {placeholder}
                </div>
            ) : null}

            <div
                ref={editorRef}
                contentEditable={!readOnly}
                suppressContentEditableWarning
                role="textbox"
                aria-multiline="true"
                aria-readonly={readOnly}
                aria-label={ariaLabel || placeholder}
                className={`${className || ""} overflow-y-auto whitespace-pre-wrap break-words outline-none [&_[data-pending-reference=true]]:opacity-65 [&_[data-pending-reference=true]]:border-dashed`}
                style={{ ...style, cursor: readOnly ? "default" : "text" }}
                onFocus={commitPendingReferences}
                onPointerDown={(event) => {
                    if ((event.target as HTMLElement | null)?.closest?.("[data-canvas-ref-remove='true']")) return;
                    commitPendingReferences();
                }}
                onInput={(event) => {
                    if (composingRef.current || readOnly) return;
                    const selection = window.getSelection();
                    const node = selection?.anchorNode;
                    // 浏览器在末行光标前保留的独立换行节点只是占位。
                    if (selection?.isCollapsed && selection.anchorOffset === 0 && node instanceof Text && node.data === "\n" && node === event.currentTarget.lastChild) node.data = "\uFEFF";
                    syncFromEditor();
                }}
                onCopy={(event) => {
                    const selection = window.getSelection();
                    if (!selection?.rangeCount) return;
                    event.preventDefault();
                    event.clipboardData.setData("text/plain", serializePromptNodes(selection.getRangeAt(0).cloneContents().childNodes).replace(/\uFEFF/g, ""));
                }}
                onPaste={(event) => {
                    if (readOnly) return;
                    const image = Array.from(event.clipboardData.files).find((file) => file.type.startsWith("image/"));
                    if (image && onPasteImage) {
                        event.preventDefault();
                        onPasteImage(image);
                        return;
                    }
                    const text = event.clipboardData.getData("text/plain");
                    if (!text) return;

                    event.preventDefault();

                    const selection = window.getSelection();
                    const range = selection?.rangeCount ? selection.getRangeAt(0) : null;
                    if (!range) return;

                    range.deleteContents();

                    const textNode = document.createTextNode(text);
                    range.insertNode(textNode);
                    range.setStartAfter(textNode);
                    range.collapse(true);
                    selection?.removeAllRanges();
                    selection?.addRange(range);

                    syncFromEditor();
                }}
                onCompositionStart={() => {
                    composingRef.current = true;
                    setIsComposing(true);
                }}
                onCompositionEnd={() => {
                    composingRef.current = false;
                    setIsComposing(false);
                    syncFromEditor();
                }}
                onKeyDown={(event: KeyboardEvent<HTMLDivElement>) => {
                    event.stopPropagation();
                    if (readOnly) return;
                    const committed = commitPendingReferences();

                    const nativeEvent = event.nativeEvent;
                    const imeComposing = composingRef.current || nativeEvent.isComposing || nativeEvent.keyCode === 229;
                    if (imeComposing) return;

                    if (knowledgeHash && knowledgeCandidates.length) {
                        if (event.key === "ArrowDown") {
                            event.preventDefault();
                            setActiveIndex((index) => (index + 1) % knowledgeCandidates.length);
                            return;
                        }
                        if (event.key === "ArrowUp") {
                            event.preventDefault();
                            setActiveIndex((index) => (index - 1 + knowledgeCandidates.length) % knowledgeCandidates.length);
                            return;
                        }
                        if (event.key === "Enter" || event.key === "Tab") {
                            event.preventDefault();
                            insertKnowledge(knowledgeCandidates[Math.min(activeIndex, knowledgeCandidates.length - 1)].id, true);
                            return;
                        }
                        if (event.key === "Escape") {
                            event.preventDefault();
                            closeMention();
                            return;
                        }
                    }

                    if (skillSlash && skillCandidates.length) {
                        if (event.key === "ArrowDown") {
                            event.preventDefault();
                            setActiveIndex((index) => (index + 1) % skillCandidates.length);
                            return;
                        }
                        if (event.key === "ArrowUp") {
                            event.preventDefault();
                            setActiveIndex((index) => (index - 1 + skillCandidates.length) % skillCandidates.length);
                            return;
                        }
                        if (event.key === "Enter" || event.key === "Tab") {
                            event.preventDefault();
                            insertSkill(skillCandidates[Math.min(activeIndex, skillCandidates.length - 1)].id, true);
                            return;
                        }
                        if (event.key === "Escape") {
                            event.preventDefault();
                            closeMention();
                            return;
                        }
                    }

                    if (mention && mentionTotalCount > 0) {
                        if (event.key === "ArrowDown") {
                            event.preventDefault();
                            setActiveIndex((index) => (index + 1) % mentionTotalCount);
                            return;
                        }

                        if (event.key === "ArrowUp") {
                            event.preventDefault();
                            setActiveIndex((index) => (index - 1 + mentionTotalCount) % mentionTotalCount);
                            return;
                        }

                        if (event.key === "Enter") {
                            event.preventDefault();
                            const idx = Math.min(activeIndex, mentionTotalCount - 1);
                            if (idx < candidates.length) {
                                insertReference(candidates[idx]!);
                            } else {
                                const skill = mentionSkills[idx - candidates.length];
                                if (skill) insertSkill(skill.id, "mention");
                            }
                            return;
                        }

                        if (event.key === "Escape") {
                            event.preventDefault();
                            closeMention();
                            return;
                        }
                    }

                    if (
                        event.key === "Tab"
                        && !event.shiftKey
                        && !event.ctrlKey
                        && !event.metaKey
                        && !event.altKey
                        && autoLinkEnabled
                        && !mention
                        && activeReferences.length
                    ) {
                        const autoLink = findCanvasResourceAutoLinkMatch(textBeforeCaret(), activeReferences);
                        if (autoLink) {
                            event.preventDefault();
                            insertReference(autoLink.reference, autoLink.tokenLength);
                            return;
                        }
                    }

                    const deletedChip = (event.key === "Backspace" || event.key === "Delete") ? deleteAdjacentChip(event.key) : null;
                    if (deletedChip) {
                        event.preventDefault();
                        scheduleFrame(syncFromEditor);
                        return;
                    }

                    if (event.key === "Enter") {
                        const isModEnter = (event.metaKey || event.ctrlKey) && !event.shiftKey;
                        const isPlainEnter = !event.shiftKey && !event.ctrlKey && !event.metaKey;
                        if (sendOnEnter) {
                            if (isPlainEnter && onSubmit) {
                                event.preventDefault();
                                onSubmit(committed.value, committed.referenceIds);
                                return;
                            }
                        } else {
                            if (isModEnter) {
                                if (onSubmit) {
                                    event.preventDefault();
                                    onSubmit(committed.value, committed.referenceIds);
                                }
                                return;
                            }
                            if (!event.ctrlKey && !event.metaKey && editorRef.current) {
                                event.preventDefault();
                                insertPromptLineBreak(editorRef.current);
                                syncFromEditor();
                                return;
                            }
                        }
                    }

                    scheduleFrame(syncMention);
                }}
                onPointerUp={() => {
                    scheduleFrame(syncMention);
                }}
                onBlur={() => {
                    if (blurTimerRef.current !== null) window.clearTimeout(blurTimerRef.current);
                    blurTimerRef.current = window.setTimeout(() => {
                        blurTimerRef.current = null;
                        closeMention();
                    }, 120);
                }}
            />

            {knowledgeHash && knowledgeCandidates.length ? (
                <KnowledgeHashMenu
                    rect={knowledgeHash.rect}
                    sources={knowledgeCandidates}
                    activeIndex={Math.min(activeIndex, knowledgeCandidates.length - 1)}
                    theme={theme}
                    onSelect={(source) => insertKnowledge(source.id, true)}
                />
            ) : null}

            {skillSlash && skillCandidates.length ? (
                <SkillSlashMenu
                    rect={skillSlash.rect}
                    skills={skillCandidates}
                    activeIndex={Math.min(activeIndex, skillCandidates.length - 1)}
                    theme={theme}
                    onSelect={(skill) => insertSkill(skill.id, true)}
                />
            ) : null}

            {mention && mentionTotalCount > 0 ? (
                <MentionMenu
                    rect={mention.rect}
                    references={candidates}
                    skills={mentionSkills}
                    query={mention.query}
                    activeIndex={Math.min(activeIndex, mentionTotalCount - 1)}
                    theme={theme}
                    title={mentionMenuTitle}
                    onSelect={insertReference}
                    onSelectSkill={(skill) => insertSkill(skill.id, "mention")}
                />
            ) : null}

            {imagePreview ? (
                <Image.PreviewGroup
                    items={[{ src: imagePreview, alt: "引用图片预览" }]}
                    preview={{
                        open: true,
                        zIndex: 1400,
                        onOpenChange: (open) => {
                            if (!open) setImagePreview(null);
                        },
                    }}
                />
            ) : null}
        </div>
    );
}

/** 将助手会话引用对象转换为提示词芯片输入框可消费的通用资源引用结构。 */
export function assistantToPromptReference(reference: CanvasAssistantReference): CanvasResourceReference {
    const kind = reference.type === CanvasNodeType.Video ? "video" : reference.type === CanvasNodeType.Audio ? "audio" : reference.type === CanvasNodeType.Text ? "text" : "image";
    return {
        id: reference.id,
        nodeId: reference.id,
        kind,
        label: reference.label || reference.title,
        title: reference.title,
        previewUrl: reference.dataUrl || reference.url,
        storageKey: reference.storageKey,
        mimeType: reference.mimeType,
        text: reference.text,
        active: true,
    };
}
