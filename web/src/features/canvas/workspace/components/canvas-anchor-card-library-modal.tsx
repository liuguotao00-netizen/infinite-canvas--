/**
 * 画布内「角色卡 / 商品卡库」选择与快速建卡弹窗薄壳（L3 纯 UI）：
 * - 角色卡模式对齐影策 CanvasCharacterLibraryModal：顶部支持输入角色名快速新建，
 *   若画布当前已选中图片（或图片 + 音频）则自动提供一键打包创建角色卡；下方直接搜索点选已有卡库插入；
 * - 严禁直调网络 API，所有数据与动作均由组合根经 props 注入。
 */
import { useEffect, useState } from "react";
import { Button, Input, Modal } from "antd";
import { BookUser, Plus, RefreshCw } from "lucide-react";

import { AnchorCardLibraryPanel, type AnchorCardKind } from "@/features/assets";
import type { CharacterCardRecord, ProductCardRecord } from "@/shared/api/anchor-cards";
import type { CanvasNodeData } from "@/shared/types/canvas-node";

type CanvasAnchorCardLibraryModalProps = {
    open: boolean;
    defaultKind?: AnchorCardKind;
    characterCards: CharacterCardRecord[];
    productCards: ProductCardRecord[];
    loading?: boolean;
    /** 当前画布选区中可打包为角色卡的图片节点（对齐影策选中打包交互）。 */
    selectedImageNode?: CanvasNodeData;
    /** 当前画布选区中可打包为角色卡声音样本的音频节点。 */
    selectedAudioNode?: CanvasNodeData;
    onClose: () => void;
    onRefresh?: () => void;
    onCreateNew?: (kind: AnchorCardKind) => void;
    onQuickCreateCharacter?: (options: { name: string; imageNode?: CanvasNodeData; audioNode?: CanvasNodeData }) => Promise<void> | void;
    onInsertCharacter: (card: CharacterCardRecord) => void;
    onInsertProduct: (card: ProductCardRecord) => void;
};

/** 画布内角色卡 / 商品卡库与快速建卡弹窗。 */
export function CanvasAnchorCardLibraryModal({
    open,
    defaultKind = "character",
    characterCards,
    productCards,
    loading = false,
    selectedImageNode,
    selectedAudioNode,
    onClose,
    onRefresh,
    onCreateNew,
    onQuickCreateCharacter,
    onInsertCharacter,
    onInsertProduct,
}: CanvasAnchorCardLibraryModalProps) {
    const [kind, setKind] = useState<AnchorCardKind>(defaultKind);
    const [quickName, setQuickName] = useState("");
    const [creating, setCreating] = useState(false);

    useEffect(() => {
        if (!open) return;
        setKind(defaultKind);
        setQuickName("");
        setCreating(false);
    }, [open, defaultKind]);

    const canPackMedia = Boolean(selectedImageNode);
    const imageTitle = selectedImageNode?.title?.trim() || "已选图片";
    const audioTitle = selectedAudioNode?.title?.trim() || "已选音频";

    const handleQuickCreate = async () => {
        if (!onQuickCreateCharacter || creating) return;
        setCreating(true);
        try {
            await onQuickCreateCharacter({
                name: quickName.trim() || (canPackMedia ? imageTitle : "未命名角色"),
                imageNode: selectedImageNode,
                audioNode: selectedAudioNode,
            });
            setQuickName("");
        } finally {
            setCreating(false);
        }
    };

    return (
        <Modal
            open={open}
            centered
            width={880}
            footer={null}
            destroyOnHidden
            onCancel={onClose}
            modalRender={(modalNode) => <div data-canvas-no-zoom>{modalNode}</div>}
            title={
                <div className="flex items-center justify-between gap-3 pr-7">
                    <div className="flex items-center gap-2">
                        <BookUser className="size-4 opacity-75" />
                        <span>{kind === "character" ? "角色卡" : "商品卡"}</span>
                    </div>
                    {onRefresh ? (
                        <Button
                            type="text"
                            size="small"
                            disabled={loading}
                            onClick={onRefresh}
                            icon={<RefreshCw className={`size-3.5 ${loading ? "animate-spin" : ""}`} />}
                        >
                            刷新
                        </Button>
                    ) : null}
                </div>
            }
            styles={{ body: { paddingTop: 8, minHeight: 460 } }}
        >
            <div className="space-y-4" data-canvas-no-zoom>
                {kind === "character" && onQuickCreateCharacter ? (
                    <div className="rounded-xl border border-zinc-200/80 bg-zinc-50/80 p-3.5 dark:border-zinc-800 dark:bg-zinc-900/60">
                        <div className="text-sm font-medium text-zinc-900 dark:text-zinc-100">
                            {canPackMedia ? "将已选素材打包为角色卡" : "快速新建角色卡"}
                        </div>
                        <p className="mb-0 mt-1 text-xs text-zinc-500 dark:text-zinc-400">
                            {canPackMedia
                                ? selectedAudioNode
                                    ? `自动绑定当前选中的图片「${imageTitle}」与音频「${audioTitle}」，直接创建并插入画布`
                                    : `自动绑定当前选中的图片「${imageTitle}」作为默认造型，创建并插入画布`
                                : "输入名称立即创建角色卡并放入画布，双击卡片可随时在 Studio 中挑选形象与绑定声音"}
                        </p>
                        <div className="mt-3 flex gap-2">
                            <Input
                                variant="filled"
                                value={quickName}
                                maxLength={80}
                                placeholder={canPackMedia ? `角色名称（默认：${imageTitle}）` : "输入角色名称，如：林夏"}
                                onChange={(event) => setQuickName(event.target.value)}
                                onPressEnter={() => void handleQuickCreate()}
                            />
                            <Button type="primary" icon={<Plus className="size-4" />} loading={creating} onClick={() => void handleQuickCreate()}>
                                {canPackMedia ? "打包并插入" : "新建并插入"}
                            </Button>
                        </div>
                    </div>
                ) : null}

                <AnchorCardLibraryPanel
                    kind={kind}
                    onKindChange={setKind}
                    showKindTabs
                    characterCards={characterCards}
                    productCards={productCards}
                    loading={loading}
                    mode="picker"
                    onCreateNew={kind === "character" && onQuickCreateCharacter ? undefined : onCreateNew}
                    onSelectCharacter={onInsertCharacter}
                    onSelectProduct={onInsertProduct}
                />
            </div>
        </Modal>
    );
}
