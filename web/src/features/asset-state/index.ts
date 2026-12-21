/**
 * 素材状态独立公共入口。
 * 将带持久化副作用的资产 store 与素材 UI feature 分离，避免 runtime 与 assets 公开入口互相依赖形成静态循环。
 */
export { flushAssetStorePersistence, useAssetStore, assetStatePort } from "./stores/use-asset-store";
export type { Asset, AssetKind, AssetStatus, AudioAsset, ImageAsset, VideoAsset } from "./stores/use-asset-store";
