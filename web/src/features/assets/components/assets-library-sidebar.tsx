import { Dropdown } from "antd";
import { Ellipsis, FolderPlus, Images, Package, PencilLine, Trash2, UserRound } from "lucide-react";

import type { AssetKind } from "@/features/asset-state";
import { kindOptions } from "@/features/assets/lib/asset-library-helpers";
import type { AssetFolder } from "@/shared/api/user-data";
import { formatStorageBytes } from "@/shared/lib/storage-format";
import { cn } from "@/shared/lib/utils";
import { AssetFilterGroup } from "./asset-filter-group";

type AssetFilterOption = { label: string; value: string };

export type AssetsPageSection = "assets" | "characters" | "products";

interface AssetsLibrarySidebarProps {
    storageUsage?: {
        bytes?: number;
        quotaBytes?: number;
        unlimited?: boolean;
        readOnly?: boolean;
        overLimit?: boolean;
        readOnlyAt?: string | null;
    } | null;
    storageUsageLoading: boolean;
    pageSection: AssetsPageSection;
    onSelectSection: (section: AssetsPageSection) => void;
    totalAssets: number;
    characterCardsCount: number;
    productCardsCount: number;
    isTrash: boolean;
    kindFilter: AssetKind | "all";
    categoryFilter: string;
    folderFilter: string;
    categoryOptions: AssetFilterOption[];
    folderOptions: AssetFilterOption[];
    kindCounts: Map<string, number>;
    categoryCounts: Map<string, number>;
    folderCounts: Map<string, number>;
    folderById: Map<string, AssetFolder>;
    onNavigateExpandStorage: () => void;
    onSelectKind: (value: AssetKind | "all") => void;
    onSelectCategory: (value: string) => void;
    onSelectFolder: (value: string) => void;
    onCreateFolder: () => void;
    onRenameFolder: (folder: AssetFolder) => void;
    onRemoveFolder: (folder: AssetFolder) => void;
    onToggleTrash: () => void;
}

/** 素材库左侧筛选侧栏：承载云端空间配额条、三态资产空间切换、类型/分类/文件夹筛选与回收站入口。 */
export function AssetsLibrarySidebar({
    storageUsage,
    storageUsageLoading,
    pageSection,
    onSelectSection,
    totalAssets,
    characterCardsCount,
    productCardsCount,
    isTrash,
    kindFilter,
    categoryFilter,
    folderFilter,
    categoryOptions,
    folderOptions,
    kindCounts,
    categoryCounts,
    folderCounts,
    folderById,
    onNavigateExpandStorage,
    onSelectKind,
    onSelectCategory,
    onSelectFolder,
    onCreateFolder,
    onRenameFolder,
    onRemoveFolder,
    onToggleTrash,
}: AssetsLibrarySidebarProps) {
    return (
        <aside className="w-full shrink-0 lg:sticky lg:top-6 lg:w-[220px]" aria-label="筛选">
            <div className="flex flex-col gap-5">
                {/* 顶部云端存储配额 */}
                <div className="border-b border-zinc-200/70 px-2.5 pb-4 dark:border-zinc-800/70">
                    <div className="flex items-center justify-between gap-2">
                        <span className="text-[11px] font-medium tracking-wide text-zinc-400 dark:text-zinc-500">
                            云端空间
                        </span>
                        <button
                            type="button"
                            className="cursor-pointer border-0 !bg-transparent p-0 text-[11px] font-medium !text-zinc-500 transition-colors hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!text-zinc-100"
                            onClick={onNavigateExpandStorage}
                        >
                            扩容
                        </button>
                    </div>
                    {storageUsageLoading ? (
                        <div className="mt-2 space-y-2" aria-hidden>
                            <div className="h-3.5 w-28 animate-pulse rounded bg-zinc-200/80 dark:bg-zinc-800/60" />
                            <div className="h-1.5 w-full animate-pulse rounded-full bg-zinc-200/80 dark:bg-zinc-800/60" />
                        </div>
                    ) : (
                        <>
                            <div className="mt-1.5 flex items-baseline gap-1 text-xs tabular-nums">
                                <span className="font-medium text-zinc-900 dark:text-zinc-100">
                                    {formatStorageBytes(storageUsage?.bytes ?? 0)}
                                </span>
                                <span className="text-zinc-400 dark:text-zinc-500">
                                    /{" "}
                                    {storageUsage?.unlimited || !(storageUsage?.quotaBytes ?? 0)
                                        ? "不限"
                                        : formatStorageBytes(storageUsage?.quotaBytes ?? 0)}
                                </span>
                            </div>
                            <div className="mt-2 h-1.5 w-full overflow-hidden rounded-full bg-zinc-100 dark:bg-zinc-800">
                                <div
                                    className={cn(
                                        "h-full rounded-full transition-all",
                                        storageUsage?.readOnly || storageUsage?.overLimit
                                            ? "bg-red-500"
                                            : "bg-zinc-900 dark:bg-zinc-200",
                                    )}
                                    style={{
                                        width: `${
                                            storageUsage?.unlimited || !(storageUsage?.quotaBytes ?? 0)
                                                ? 0
                                                : Math.min(
                                                      100,
                                                      ((storageUsage?.bytes ?? 0) /
                                                          (storageUsage?.quotaBytes ?? 1)) *
                                                          100,
                                                  )
                                        }%`,
                                    }}
                                />
                            </div>
                        </>
                    )}
                    {storageUsage?.readOnly ? (
                        <p className="mt-1.5 mb-0 text-[11px] leading-4 text-red-600 dark:text-red-400">
                            空间已超额且宽限期结束，当前只读，请清理或扩容。
                        </p>
                    ) : storageUsage?.overLimit ? (
                        <p className="mt-1.5 mb-0 text-[11px] leading-4 text-amber-700 dark:text-amber-400">
                            空间已超额，宽限期至{" "}
                            {storageUsage.readOnlyAt
                                ? new Date(storageUsage.readOnlyAt).toLocaleDateString()
                                : "到期"}
                            。
                        </p>
                    ) : null}
                </div>

                {/* 三态统一资产视图切换：素材库 / 角色卡 / 商品卡 */}
                <div className="flex flex-col gap-1 border-b border-zinc-200/70 pb-4 dark:border-zinc-800/70">
                    <span className="mb-1 px-2.5 text-[11px] font-medium tracking-wide text-zinc-400 dark:text-zinc-500">
                        资产空间
                    </span>
                    <div className="flex flex-wrap gap-1 lg:flex-col lg:flex-nowrap lg:gap-0.5">
                        {(
                            [
                                { key: "assets", label: "素材库", count: totalAssets, Icon: Images },
                                { key: "characters", label: "角色卡", count: characterCardsCount, Icon: UserRound },
                                { key: "products", label: "商品卡", count: productCardsCount, Icon: Package },
                            ] as const
                        ).map(({ key, label, count, Icon }) => {
                            const active = pageSection === key;
                            return (
                                <button
                                    key={key}
                                    type="button"
                                    aria-pressed={active}
                                    onClick={() => onSelectSection(key)}
                                    className={cn(
                                        "flex h-8 w-auto flex-1 cursor-pointer items-center justify-between gap-2 rounded-lg border-0 px-2.5 text-[13px] transition-colors lg:w-full",
                                        active
                                            ? "!bg-zinc-100 font-medium !text-zinc-900 dark:!bg-zinc-800/80 dark:!text-zinc-50"
                                            : "!bg-transparent !text-zinc-600 hover:!bg-zinc-100/70 hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!bg-zinc-800/50 dark:hover:!text-zinc-100",
                                    )}
                                >
                                    <span className="inline-flex items-center gap-2">
                                        <Icon className="size-3.5 shrink-0" />
                                        <span>{label}</span>
                                    </span>
                                    <span className="text-[11px] tabular-nums text-zinc-400 dark:text-zinc-500">
                                        {count}
                                    </span>
                                </button>
                            );
                        })}
                    </div>
                </div>

                {pageSection === "assets" ? (
                    <>
                        <AssetFilterGroup
                            title="类型"
                            options={kindOptions}
                            value={isTrash ? undefined : kindFilter}
                            counts={kindCounts}
                            onChange={(value) => onSelectKind(value as AssetKind | "all")}
                        />
                        <AssetFilterGroup
                            title="分类"
                            options={categoryOptions}
                            value={isTrash ? undefined : categoryFilter}
                            counts={categoryCounts}
                            onChange={onSelectCategory}
                        />
                        <AssetFilterGroup
                            title="文件夹"
                            headerAction={
                                <button
                                    type="button"
                                    aria-label="新建文件夹"
                                    title="新建文件夹"
                                    className="grid size-5 cursor-pointer place-items-center rounded !bg-transparent !text-zinc-400 transition-colors hover:!bg-zinc-100 hover:!text-zinc-700 dark:hover:!bg-zinc-800 dark:hover:!text-zinc-200"
                                    onClick={onCreateFolder}
                                >
                                    <FolderPlus className="size-3.5" />
                                </button>
                            }
                            options={folderOptions}
                            value={isTrash ? undefined : folderFilter}
                            counts={folderCounts}
                            onChange={onSelectFolder}
                            renderItemAction={(option) => {
                                const folder = folderById.get(option.value);
                                if (!folder) return null;
                                return (
                                    <Dropdown
                                        trigger={["click"]}
                                        placement="bottomRight"
                                        menu={{
                                            items: [
                                                {
                                                    key: "rename",
                                                    icon: <PencilLine className="size-3.5" />,
                                                    label: "重命名",
                                                    onClick: ({ domEvent }) => {
                                                        domEvent.stopPropagation();
                                                        onRenameFolder(folder);
                                                    },
                                                },
                                                {
                                                    key: "delete",
                                                    danger: true,
                                                    icon: <Trash2 className="size-3.5" />,
                                                    label: "删除",
                                                    onClick: ({ domEvent }) => {
                                                        domEvent.stopPropagation();
                                                        onRemoveFolder(folder);
                                                    },
                                                },
                                            ],
                                        }}
                                    >
                                        <button
                                            type="button"
                                            aria-label={`更多操作：${folder.name}`}
                                            className="grid size-6 cursor-pointer place-items-center rounded-md !bg-transparent !text-zinc-400 transition-colors hover:!bg-zinc-200/70 hover:!text-zinc-800 dark:hover:!bg-zinc-700/70 dark:hover:!text-zinc-100"
                                            onClick={(event) => event.stopPropagation()}
                                        >
                                            <Ellipsis className="size-3.5" />
                                        </button>
                                    </Dropdown>
                                );
                            }}
                        />

                        {/* 回收站入口 */}
                        <div className="border-t border-zinc-200/70 pt-3 dark:border-zinc-800/70">
                            <button
                                type="button"
                                aria-pressed={isTrash}
                                className={cn(
                                    "flex h-8 w-full cursor-pointer items-center gap-2 rounded-lg border-0 px-2.5 text-[13px] transition-colors",
                                    isTrash
                                        ? "!bg-zinc-100 font-medium !text-zinc-900 dark:!bg-zinc-800/80 dark:!text-zinc-50"
                                        : "!bg-transparent !text-zinc-600 hover:!bg-zinc-100/70 hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!bg-zinc-800/50 dark:hover:!text-zinc-100",
                                )}
                                onClick={onToggleTrash}
                            >
                                <Trash2 className="size-3.5 shrink-0" />
                                <span>回收站</span>
                            </button>
                        </div>
                    </>
                ) : null}
            </div>
        </aside>
    );
}
