import { FileJson, Upload } from "lucide-react";
import { Alert, Button, Checkbox, Flex, Input, Modal, Space, Spin, Tag, Typography, theme } from "antd";
import { type ChangeEvent, useEffect, useMemo, useRef, useState } from "react";

import {
    isAdultPoseSystem,
    type AdminPoseLibraryImportPayload,
    type AdminPoseLibraryImportPreviewPayload,
} from "@/features/admin";
import { queryErrorMessage } from "@/shared/api/client";
import type { AdminPoseLibraryImportPreview, AdminPoseLibraryImportResponse } from "@/shared/types/pose-library";

const POSE_LIBRARY_UPSTREAM_REPO = "https://github.com/anhao/ai-pose-gallery-zh";
const POSE_LIBRARY_DEFAULT_BASE_URL = "https://ai-pose-gallery.anhao.app/";

type PoseImportModalProps = {
    open: boolean;
    onCancel: () => void;
    onPreview: (payload: AdminPoseLibraryImportPreviewPayload) => Promise<AdminPoseLibraryImportPreview>;
    onImport: (payload: AdminPoseLibraryImportPayload) => Promise<AdminPoseLibraryImportResponse>;
    onImported: (result: AdminPoseLibraryImportResponse) => void;
};

async function readFileText(file: File): Promise<string> {
    if (typeof file.text === "function") {
        return await file.text();
    }
    return await new Promise<string>((resolve, reject) => {
        const reader = new FileReader();
        reader.onload = () => resolve(typeof reader.result === "string" ? reader.result : "");
        reader.onerror = () => reject(new Error("文件读取失败"));
        reader.readAsText(file);
    });
}

/**
 * 导入姿势数据弹窗（1:1 对齐影策交互流）：
 * - 顶部 3 步引导卡片直链 `ai-pose-gallery-zh` `data/pose-zh.json` 下载；
 * - 选择 JSON 文件后自动调用 `/import/preview` 解析来源与体系（传递原始 JSON 字符串匹配后端契约）；
 * - 成人向体系默认不勾选并带标签，勾选时展示合规提醒；自动填充默认图片来源根地址并支持自定义。
 */
export function PoseImportModal({ open, onCancel, onPreview, onImport, onImported }: PoseImportModalProps) {
    const { token: antToken } = theme.useToken();
    const fileInputRef = useRef<HTMLInputElement | null>(null);

    const [fileName, setFileName] = useState<string | null>(null);
    const [rawJson, setRawJson] = useState("");
    const [baseUrl, setBaseUrl] = useState(POSE_LIBRARY_DEFAULT_BASE_URL);
    const [previewing, setPreviewing] = useState(false);
    const [importing, setImporting] = useState(false);
    const [errorText, setErrorText] = useState<string | null>(null);
    const [preview, setPreview] = useState<AdminPoseLibraryImportPreview | null>(null);
    const [selectedSystems, setSelectedSystems] = useState<string[]>([]);

    useEffect(() => {
        if (!open) return;
        setFileName(null);
        setRawJson("");
        setBaseUrl(POSE_LIBRARY_DEFAULT_BASE_URL);
        setPreviewing(false);
        setImporting(false);
        setErrorText(null);
        setPreview(null);
        setSelectedSystems([]);
        if (fileInputRef.current) fileInputRef.current.value = "";
    }, [open]);

    const busy = previewing || importing;

    const selectedItemCount = useMemo(() => {
        if (!preview) return 0;
        const selectedSet = new Set(selectedSystems);
        return preview.systems.filter((item) => selectedSet.has(item.name)).reduce((sum, item) => sum + item.count, 0);
    }, [preview, selectedSystems]);

    const hasAdultSelected = useMemo(
        () => selectedSystems.some((name) => isAdultPoseSystem(name)),
        [selectedSystems],
    );

    const handleFileChange = async (event: ChangeEvent<HTMLInputElement>) => {
        const file = event.target.files?.[0];
        event.target.value = "";
        if (!file) return;

        setErrorText(null);
        setPreview(null);
        setSelectedSystems([]);
        setFileName(file.name);

        let text = "";
        try {
            text = (await readFileText(file)).replace(/^\uFEFF/, "").trim();
        } catch {
            setErrorText(`读取文件「${file.name}」失败，请确认文件可读后重试。`);
            return;
        }
        if (!text) {
            setErrorText("所选 JSON 文件为空，请重新选择。");
            return;
        }

        setRawJson(text);
        setPreviewing(true);
        try {
            const result = await onPreview({ data: text });
            setPreview(result);
            setSelectedSystems(result.systems.filter((sys) => !isAdultPoseSystem(sys.name)).map((sys) => sys.name));
            const nextBaseUrl =
                result.source?.baseUrl?.trim() ||
                (result.format === "ai-pose-gallery-zh" ? POSE_LIBRARY_DEFAULT_BASE_URL : "");
            setBaseUrl(nextBaseUrl);
        } catch (error) {
            setErrorText(queryErrorMessage(error, "文件无法解析，请确认是合法的姿势包 JSON"));
        } finally {
            setPreviewing(false);
        }
    };

    const handleToggleSystem = (name: string, checked: boolean) => {
        setSelectedSystems((prev) => {
            if (checked) return prev.includes(name) ? prev : [...prev, name];
            return prev.filter((item) => item !== name);
        });
    };

    const handleImport = async () => {
        if (busy || !preview || !rawJson || selectedSystems.length === 0 || !baseUrl.trim()) return;
        setErrorText(null);
        setImporting(true);
        try {
            const result = await onImport({
                data: rawJson,
                baseUrl: baseUrl.trim(),
                systems: selectedSystems,
            });
            onImported(result);
        } catch (error) {
            setErrorText(queryErrorMessage(error, "导入失败"));
        } finally {
            setImporting(false);
        }
    };

    return (
        <Modal
            title={
                <Space size={8}>
                    <FileJson size={16} style={{ color: antToken.colorPrimary }} />
                    <span>导入姿势数据</span>
                </Space>
            }
            open={open}
            centered
            width="min(640px, calc(100vw - 32px))"
            keyboard={!busy}
            mask={{ closable: !busy }}
            styles={{ body: { maxHeight: "calc(100dvh - 220px)", overflowY: "auto" } }}
            cancelText="取消"
            cancelButtonProps={{ disabled: busy }}
            okText={selectedItemCount > 0 ? `导入 ${selectedItemCount} 条` : "导入"}
            okButtonProps={{ disabled: !preview || selectedSystems.length === 0 || !baseUrl.trim() || previewing }}
            confirmLoading={importing}
            destroyOnHidden
            onCancel={() => {
                if (busy) return;
                onCancel();
            }}
            onOk={() => void handleImport()}
        >
            <Flex vertical gap={16}>
                <Alert
                    type="info"
                    showIcon
                    title="从 ai-pose-gallery-zh 导入"
                    description={
                        <div className="space-y-1.5 text-xs">
                            <ol className="m-0 list-decimal space-y-1 pl-4">
                                <li>
                                    打开{" "}
                                    <a
                                        href={`${POSE_LIBRARY_UPSTREAM_REPO}/blob/main/data/pose-zh.json`}
                                        target="_blank"
                                        rel="noopener noreferrer"
                                    >
                                        data/pose-zh.json
                                    </a>
                                    ，点「Download raw file」下载（约 0.6 MB，只有元数据，不含图片）。
                                </li>
                                <li>在下面选择这个文件，勾选要导入的体系。成人向体系默认不勾选。</li>
                                <li>导入后回到列表点「同步图片」，服务器把图片下载到本站对象存储。</li>
                            </ol>
                            <p className="m-0 opacity-80">
                                也支持通用姿势包（format: yingce-pose-library / pose-library）。
                            </p>
                        </div>
                    }
                />

                <div>
                    <input
                        ref={fileInputRef}
                        type="file"
                        accept="application/json,.json"
                        className="hidden"
                        data-testid="pose-import-file-input"
                        onChange={(event) => void handleFileChange(event)}
                    />
                    <Flex align="center" gap={12} wrap="wrap">
                        <Button
                            icon={<Upload size={14} />}
                            loading={previewing}
                            disabled={importing}
                            onClick={() => fileInputRef.current?.click()}
                        >
                            {fileName ? "重新选择文件" : "选择 JSON 文件"}
                        </Button>
                        {fileName ? (
                            <Typography.Text type="secondary" className="!text-xs">
                                {fileName}
                            </Typography.Text>
                        ) : null}
                    </Flex>
                    {errorText ? <Alert type="error" showIcon title={errorText} className="!mt-3" /> : null}
                </div>

                {previewing ? (
                    <Flex justify="center" className="py-6">
                        <Spin tip="正在解析姿势包体系..." />
                    </Flex>
                ) : null}

                {preview ? (
                    <>
                        <div>
                            <Typography.Text strong className="block">
                                {preview.source?.name || preview.format}
                            </Typography.Text>
                            <Typography.Text type="secondary" className="!mt-1 block !text-xs">
                                共 {preview.total} 条，按体系选择：
                            </Typography.Text>
                            <div className="mt-2.5 flex flex-col gap-2">
                                {preview.systems.length > 0 ? (
                                    preview.systems.map((sys) => {
                                        const adult = isAdultPoseSystem(sys.name);
                                        const checked = selectedSystems.includes(sys.name);
                                        return (
                                            <Flex key={sys.name} align="center" gap={8}>
                                                <Checkbox
                                                    checked={checked}
                                                    disabled={importing}
                                                    onChange={(event) => handleToggleSystem(sys.name, event.target.checked)}
                                                >
                                                    {sys.name}（{sys.count}）
                                                </Checkbox>
                                                {adult ? (
                                                    <Tag color="warning" className="!m-0">
                                                        成人向
                                                    </Tag>
                                                ) : null}
                                            </Flex>
                                        );
                                    })
                                ) : (
                                    <Alert
                                        type="warning"
                                        showIcon
                                        title="未解析出可导入的体系"
                                        description={
                                            preview.invalid?.length
                                                ? preview.invalid.slice(0, 3).join("；")
                                                : "请确认所选 JSON 文件包含有效的姿势体系与图片路径。"
                                        }
                                    />
                                )}
                            </div>
                            {hasAdultSelected ? (
                                <Alert
                                    type="warning"
                                    showIcon
                                    className="!mt-3"
                                    title="已勾选成人向体系"
                                    description="导入后对站点所有登录用户可见，请确认符合本站用户协议和当地法规；之后也可在「按体系管理」里停用。"
                                />
                            ) : null}
                        </div>

                        <div>
                            <Typography.Text strong className="mb-1 block">
                                图片来源地址
                            </Typography.Text>
                            <Input
                                value={baseUrl}
                                disabled={importing}
                                placeholder="https://ai-pose-gallery.anhao.app/"
                                aria-label="图片来源地址"
                                onChange={(event) => setBaseUrl(event.target.value)}
                            />
                            <Typography.Text type="secondary" className="!mt-1 block !text-xs">
                                JSON 里的 thumbs/…、img/… 会拼在这个地址后面下载。默认是作者演示站；服务器访问不了时，把仓库的
                                thumbs/ 和 img/ 目录传到自己的对象存储或静态站，再填那个地址。
                            </Typography.Text>
                        </div>
                    </>
                ) : null}
            </Flex>
        </Modal>
    );
}
