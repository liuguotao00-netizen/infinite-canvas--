/** 素材库 feature 公共出口：页面、状态、共享卡库组件与 API。 */
export { AssetPickerModal, type AssetPickerTab, type InsertAssetPayload } from "./components/asset-picker-modal";

export { AssetFormModal } from "./components/asset-form-modal";
export { replaceOrAppendAssetReference } from "./services/asset-reference-insert";
export { runImageBackgroundRemovalTask } from "./services/background-removal";

export { fetchAssetLibrary } from "./services/api";
export type { AssetLibraryItem } from "./services/api";

export {
    AnchorCardLibraryPanel,
    type AnchorCardKind,
    type AnchorCardLibraryPanelProps,
} from "./components/anchor-cards/anchor-card-library-panel";
export {
    CharacterCardEditorModal,
    type CharacterCardEditorModalProps,
} from "./components/anchor-cards/character-card-editor-modal";
export type { AnchorCardCanvasMediaOption } from "./components/anchor-cards/anchor-card-media-library";
export {
    ProductCardEditorModal,
    type ProductCardEditorModalProps,
} from "./components/anchor-cards/product-card-editor-modal";

