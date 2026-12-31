import { useEffect, useState } from "react";
import { Modal, Tabs } from "antd";

import type { InsertAssetPayload } from "@/shared/types/canvas";
import { AnchorCardsPickerTab } from "./asset-picker-anchor-cards-tab";
import { LibraryTab } from "./asset-picker-library-tab";
import { MyAssetsTab } from "./asset-picker-my-assets-tab";

export type { InsertAssetPayload } from "@/shared/types/canvas";

export type AssetPickerTab = "my-assets" | "library" | "characters" | "products";

type Props = {
    open: boolean;
    defaultTab?: AssetPickerTab;
    onInsert: (payload: InsertAssetPayload) => void;
    onClose: () => void;
};

export function AssetPickerModal({ open, defaultTab = "my-assets", onInsert, onClose }: Props) {
    const [activeTab, setActiveTab] = useState<AssetPickerTab>(defaultTab);

    useEffect(() => {
        if (open) setActiveTab(defaultTab);
    }, [open, defaultTab]);

    return (
        <Modal title="选择素材" open={open} onCancel={onClose} footer={null} width={860} destroyOnHidden styles={{ body: { padding: "0 24px 24px", minHeight: 480 } }}>
            <Tabs
                activeKey={activeTab}
                onChange={(key) => setActiveTab(key as AssetPickerTab)}
                items={[
                    { key: "my-assets", label: "我的素材", children: <MyAssetsTab onInsert={onInsert} /> },
                    { key: "library", label: "素材库", children: <LibraryTab onInsert={onInsert} /> },
                    { key: "characters", label: "角色卡", children: <AnchorCardsPickerTab kind="characters" onInsert={onInsert} /> },
                    { key: "products", label: "商品卡", children: <AnchorCardsPickerTab kind="products" onInsert={onInsert} /> },
                ]}
            />
        </Modal>
    );
}
