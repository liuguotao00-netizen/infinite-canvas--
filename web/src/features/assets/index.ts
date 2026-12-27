/** 素材库 feature 公共出口：页面、状态与 API。 */
export { AssetPickerModal, type AssetPickerTab, type InsertAssetPayload } from "./components/asset-picker-modal";

export { AssetFormModal } from "./components/asset-form-modal";
export { replaceOrAppendAssetReference } from "./services/asset-reference-insert";

export { fetchAssetLibrary } from "./services/api";
export type { AssetLibraryItem } from "./services/api";

