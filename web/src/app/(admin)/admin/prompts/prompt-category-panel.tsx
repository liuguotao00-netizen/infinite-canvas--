"use client";

import { DeleteOutlined, EllipsisOutlined, FolderAddOutlined, PlusOutlined } from "@ant-design/icons";
import { Button, Card, Dropdown, Tooltip, Tree, Typography } from "antd";
import { useMemo, useState } from "react";

import { buildPromptCategoryTreeNodes, MAX_PROMPT_CATEGORY_LEVEL, type PromptCategory } from "@/services/api/prompts";

type PromptCategoryPanelProps = {
    categories: PromptCategory[];
    selectedCategory: string;
    onSelect: (category: string) => void;
    onCreate: (parentId?: string) => void;
    onDelete: (category: string) => void;
};

export function PromptCategoryPanel({ categories, selectedCategory, onSelect, onCreate, onDelete }: PromptCategoryPanelProps) {
    const [openMenuKey, setOpenMenuKey] = useState<string | null>(null);
    const treeData = useMemo(() => buildPromptCategoryTreeNodes(categories), [categories]);
    const selectedMeta = categories.find((item) => item.category === selectedCategory);

    return (
        <Card
            variant="borderless"
            className="prompt-category-panel"
            style={{ width: 280, flexShrink: 0, display: "flex", flexDirection: "column" }}
            styles={{ body: { flex: 1, minHeight: 0, display: "flex", flexDirection: "column", gap: 12, padding: 16 } }}
            title="分类"
            extra={
                <Button type="link" size="small" icon={<FolderAddOutlined />} onClick={() => onCreate("")}>
                    新建
                </Button>
            }
        >
            <Button block type={selectedCategory === "" ? "primary" : "default"} onClick={() => onSelect("")} style={{ textAlign: "left" }}>
                全部分类
            </Button>
            <div className="prompt-category-tree hover-scrollbar" style={{ flex: 1, minHeight: 0, overflow: "auto" }}>
                {treeData.length ? (
                    <Tree
                        blockNode
                        showLine
                        defaultExpandAll
                        treeData={treeData}
                        selectedKeys={selectedCategory ? [selectedCategory] : []}
                        onSelect={(keys) => onSelect(String(keys[0] || ""))}
                        titleRender={(node) => {
                            const key = String(node.key);
                            const title = String(node.title);
                            const level = Number(node.level || 1);
                            const menuOpen = openMenuKey === key;
                            return (
                                <div className="group flex min-w-0 w-full items-center gap-1">
                                    <Tooltip title={title} placement="right">
                                        <span className="min-w-0 flex-1 truncate">{title}</span>
                                    </Tooltip>
                                    <span
                                        className={`shrink-0 transition-opacity ${menuOpen ? "opacity-100" : "opacity-0 group-hover:opacity-100 focus-within:opacity-100"}`}
                                        onClick={(event) => event.stopPropagation()}
                                    >
                                        <Dropdown
                                            trigger={["click"]}
                                            placement="bottomRight"
                                            open={menuOpen}
                                            onOpenChange={(open) => setOpenMenuKey(open ? key : null)}
                                            menu={{
                                                items: [
                                                    {
                                                        key: "add-child",
                                                        icon: <PlusOutlined />,
                                                        label: "新建子分类",
                                                        disabled: level >= MAX_PROMPT_CATEGORY_LEVEL,
                                                        onClick: () => onCreate(key),
                                                    },
                                                    {
                                                        key: "delete",
                                                        icon: <DeleteOutlined />,
                                                        label: "删除分类",
                                                        danger: true,
                                                        onClick: () => onDelete(key),
                                                    },
                                                ],
                                            }}
                                        >
                                            <Button type="text" size="small" icon={<EllipsisOutlined />} />
                                        </Dropdown>
                                    </span>
                                </div>
                            );
                        }}
                    />
                ) : (
                    <Typography.Text type="secondary">暂无分类，请先新建</Typography.Text>
                )}
            </div>
            {selectedMeta ? (
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                    当前：{selectedMeta.name}（{selectedMeta.level} 级）
                </Typography.Text>
            ) : null}
            <style jsx global>{`
                .prompt-category-tree .ant-tree,
                .prompt-category-tree .ant-tree-list,
                .prompt-category-tree .ant-tree-list-holder,
                .prompt-category-tree .ant-tree-list-holder-inner {
                    width: 100%;
                    min-width: 0;
                }
                .prompt-category-tree .ant-tree-treenode {
                    width: 100%;
                    overflow: hidden;
                }
                .prompt-category-tree .ant-tree-node-content-wrapper {
                    flex: 1;
                    min-width: 0;
                    overflow: hidden;
                }
                .prompt-category-tree .ant-tree-title {
                    display: block;
                    width: 100%;
                    min-width: 0;
                    overflow: hidden;
                }
                .prompt-category-tree .ant-tree-list-holder-inner > .ant-tree-treenode > .ant-tree-switcher .ant-tree-switcher-leaf-line {
                    display: none !important;
                }
            `}</style>
        </Card>
    );
}
