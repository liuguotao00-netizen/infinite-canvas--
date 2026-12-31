import { Input, Modal } from "antd";

import type { Asset } from "@/features/asset-state";
import type { AssetFolder } from "@/shared/api/user-data";

interface AssetsLibraryConfirmModalsProps {
    renamingAsset: Asset | null;
    renameTitle: string;
    onRenameTitleChange: (value: string) => void;
    onCloseRename: () => void;
    onSaveRename: () => void;
    archivingAsset: Asset | null;
    onCloseArchive: () => void;
    onConfirmArchive: (assetId: string) => void;
    deletingAsset: Asset | null;
    batchWorking: boolean;
    onCloseDelete: () => void;
    onConfirmDelete: (assetId: string) => void;
    forceDeleteTarget: { canvasCount?: number } | null;
    onCancelForceDelete: () => void;
    onConfirmForceDelete: () => void;
    folderEditor: "new" | AssetFolder | null;
    folderName: string;
    onFolderNameChange: (value: string) => void;
    onCloseFolderEditor: () => void;
    onSaveFolder: () => void;
}

/** 素材库二次确认与轻输入弹窗集合（重命名、回收站、永久删除、强制删除、文件夹编辑）。 */
export function AssetsLibraryConfirmModals({
    renamingAsset,
    renameTitle,
    onRenameTitleChange,
    onCloseRename,
    onSaveRename,
    archivingAsset,
    onCloseArchive,
    onConfirmArchive,
    deletingAsset,
    batchWorking,
    onCloseDelete,
    onConfirmDelete,
    forceDeleteTarget,
    onCancelForceDelete,
    onConfirmForceDelete,
    folderEditor,
    folderName,
    onFolderNameChange,
    onCloseFolderEditor,
    onSaveFolder,
}: AssetsLibraryConfirmModalsProps) {
    return (
        <>
            <Modal
                title="重命名素材"
                open={Boolean(renamingAsset)}
                onCancel={onCloseRename}
                onOk={onSaveRename}
                okText="保存"
                cancelText="取消"
            >
                <Input
                    value={renameTitle}
                    maxLength={80}
                    onChange={(event) => onRenameTitleChange(event.target.value)}
                    placeholder="素材名称"
                    onPressEnter={onSaveRename}
                />
            </Modal>

            <Modal
                title="移入回收站"
                open={Boolean(archivingAsset)}
                onCancel={onCloseArchive}
                onOk={() => archivingAsset && onConfirmArchive(archivingAsset.id)}
                okText="移入回收站"
                cancelText="取消"
            >
                确定把「{archivingAsset?.title}」移入回收站吗？文件仍占用存储，可随时恢复。
            </Modal>

            <Modal
                title="永久删除"
                open={Boolean(deletingAsset)}
                onCancel={onCloseDelete}
                onOk={() => deletingAsset && onConfirmDelete(deletingAsset.id)}
                okText="永久删除"
                okButtonProps={{ danger: true, loading: batchWorking }}
                cancelText="取消"
            >
                确定永久删除「{deletingAsset?.title}」吗？此操作不能恢复。
            </Modal>

            <Modal
                title="强制彻底删除素材"
                open={Boolean(forceDeleteTarget)}
                onCancel={onCancelForceDelete}
                onOk={onConfirmForceDelete}
                okText="强制彻底删除"
                okButtonProps={{ danger: true, loading: batchWorking }}
                cancelText="取消"
            >
                <p className="m-0">
                    该素材仍被画布引用（涉及 {forceDeleteTarget?.canvasCount ?? 1}{" "}
                    个画布），强制删除将立即释放存储空间并清除画布中对应失效预览，是否强制彻底删除？
                </p>
            </Modal>

            <Modal
                title={folderEditor === "new" ? "新建文件夹" : "重命名文件夹"}
                open={Boolean(folderEditor)}
                onCancel={onCloseFolderEditor}
                onOk={onSaveFolder}
                okText="保存"
                cancelText="取消"
            >
                <Input
                    value={folderName}
                    maxLength={40}
                    onChange={(event) => onFolderNameChange(event.target.value)}
                    placeholder="文件夹名称"
                    onPressEnter={onSaveFolder}
                />
            </Modal>
        </>
    );
}
