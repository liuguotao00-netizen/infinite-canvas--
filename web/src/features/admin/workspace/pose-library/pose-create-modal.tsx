import { Upload } from "lucide-react";
import { AutoComplete, Button, Col, Flex, Form, Image, Input, Modal, Row, Select, Switch, Tag, Typography, theme } from "antd";
import { type ChangeEvent, useEffect, useMemo, useRef, useState } from "react";

import {
    POSE_LIBRARY_ANGLES,
    type AdminPoseLibraryCreateInput,
    type AdminPoseLibraryUpdatePayload,
} from "@/features/admin";
import { poseLibraryFileUrl } from "@/shared/api/pose-library";
import type { AdminPoseLibraryItem, AdminPoseLibrarySystem } from "@/shared/types/pose-library";

type PoseFormValues = {
    name: string;
    system: string;
    category: string;
    angle: string;
    code?: string;
    groupKey?: string;
    keywords?: string;
    enabled?: boolean;
};

type PoseCreateModalProps = {
    open: boolean;
    item: AdminPoseLibraryItem | null;
    systems: AdminPoseLibrarySystem[];
    submitting: boolean;
    onCancel: () => void;
    onCreate: (input: AdminPoseLibraryCreateInput) => Promise<void>;
    onUpdate: (id: string, payload: AdminPoseLibraryUpdatePayload) => Promise<void>;
};

const MAX_UPLOAD_BYTES = 20 * 1024 * 1024;

function formatFileSize(bytes: number): string {
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

/** 单张手动上传姿势图与行内编辑弹窗（新建走 multipart 直入存储并立即就绪，编辑更新元信息与启用状态）。 */
export function PoseCreateModal({
    open,
    item,
    systems,
    submitting,
    onCancel,
    onCreate,
    onUpdate,
}: PoseCreateModalProps) {
    const { token: antToken } = theme.useToken();
    const [form] = Form.useForm<PoseFormValues>();
    const fileInputRef = useRef<HTMLInputElement | null>(null);
    const inFlightRef = useRef(false);

    const [selectedFile, setSelectedFile] = useState<File | null>(null);
    const [previewUrl, setPreviewUrl] = useState<string | null>(null);
    const [fileError, setFileError] = useState<string | null>(null);

    const isEditing = Boolean(item);

    const systemOptions = useMemo(
        () => Array.from(new Set(systems.map((entry) => entry.system).filter(Boolean))).map((value) => ({ value })),
        [systems],
    );

    const angleOptions = useMemo(() => POSE_LIBRARY_ANGLES.map((value) => ({ value, label: value })), []);

    useEffect(() => {
        if (!open) return;
        form.resetFields();
        form.setFieldsValue({
            name: item?.name ?? "",
            system: item?.system ?? "站点自建",
            category: item?.category ?? "",
            angle: item?.angle ?? "正面",
            code: item?.code ?? "",
            groupKey: item?.groupKey ?? "",
            keywords: item?.keywords ?? "",
            enabled: item?.enabled ?? true,
        });
        setSelectedFile(null);
        setFileError(null);
        if (fileInputRef.current) fileInputRef.current.value = "";
    }, [form, item, open]);

    // 管理本地选图预览 ObjectURL 生命周期，切换文件或关闭弹窗时及时释放。
    useEffect(() => {
        if (!selectedFile || typeof URL === "undefined" || typeof URL.createObjectURL !== "function") {
            setPreviewUrl(null);
            return;
        }
        let url = "";
        try {
            url = URL.createObjectURL(selectedFile);
        } catch {
            setPreviewUrl(null);
            return;
        }
        setPreviewUrl(url);
        return () => {
            if (url && typeof URL.revokeObjectURL === "function") {
                URL.revokeObjectURL(url);
            }
        };
    }, [selectedFile]);

    const handleFileChange = (event: ChangeEvent<HTMLInputElement>) => {
        const nextFile = event.target.files?.[0] ?? null;
        event.target.value = "";
        setFileError(null);
        if (!nextFile) return;
        if (nextFile.size > MAX_UPLOAD_BYTES) {
            setFileError("图片体积不能超过 20 MB，请压缩后重新选择。");
            return;
        }
        setSelectedFile(nextFile);
    };

    const handleOk = async () => {
        if (inFlightRef.current || submitting) return;
        inFlightRef.current = true;
        try {
            const values = await form.validateFields();
            if (!isEditing) {
                if (!selectedFile) {
                    setFileError("请先选择要上传的姿势参考图");
                    return;
                }
                await onCreate({
                    file: selectedFile,
                    name: values.name.trim(),
                    system: values.system.trim(),
                    category: values.category.trim(),
                    angle: values.angle?.trim() || "正面",
                    code: values.code?.trim() || undefined,
                    groupKey: values.groupKey?.trim() || undefined,
                    keywords: values.keywords?.trim() || undefined,
                });
            } else if (item) {
                await onUpdate(item.id, {
                    name: values.name.trim(),
                    system: values.system.trim(),
                    category: values.category.trim(),
                    angle: values.angle?.trim() || item.angle,
                    code: values.code?.trim() ?? "",
                    groupKey: values.groupKey?.trim() || undefined,
                    keywords: values.keywords?.trim() ?? "",
                    enabled: values.enabled,
                });
            }
        } catch {
            // 校验错误由表单提示，接口错误由外层统一提示。
        } finally {
            inFlightRef.current = false;
        }
    };

    return (
        <Modal
            title={isEditing ? "编辑姿势条目" : "上传姿势图"}
            open={open}
            width={620}
            confirmLoading={submitting}
            okText={isEditing ? "保存修改" : "上传并入库"}
            cancelText="取消"
            destroyOnHidden
            onCancel={() => {
                if (submitting) return;
                onCancel();
            }}
            onOk={() => void handleOk()}
        >
            <Form<PoseFormValues> form={form} layout="vertical" requiredMark={false}>
                {isEditing && item ? (
                    <Flex
                        align="center"
                        gap={12}
                        className="mb-4 rounded-lg p-3"
                        style={{
                            background: antToken.colorFillQuaternary,
                            border: `1px solid ${antToken.colorBorderSecondary}`,
                        }}
                    >
                        {item.status === "ready" ? (
                            <Image
                                width={52}
                                height={68}
                                src={poseLibraryFileUrl(item.id, "thumb", item.version)}
                                preview={{ src: poseLibraryFileUrl(item.id, "image", item.version) }}
                                alt={item.name}
                                style={{ objectFit: "contain", borderRadius: antToken.borderRadiusSM, background: antToken.colorBgContainer }}
                            />
                        ) : (
                            <Flex
                                align="center"
                                justify="center"
                                style={{
                                    width: 52,
                                    height: 68,
                                    borderRadius: antToken.borderRadiusSM,
                                    background: antToken.colorBgContainer,
                                    color: antToken.colorTextTertiary,
                                }}
                            >
                                —
                            </Flex>
                        )}
                        <Flex vertical gap={4} className="min-w-0 flex-1">
                            <Flex align="center" gap={6} wrap="wrap">
                                <Typography.Text strong>{item.name}</Typography.Text>
                                <Tag className="!m-0">{item.sourceKey}</Tag>
                                {item.width > 0 && item.height > 0 ? (
                                    <Typography.Text type="secondary" className="!text-xs">
                                        {item.width} × {item.height}
                                    </Typography.Text>
                                ) : null}
                            </Flex>
                            <Typography.Text type="secondary" className="!text-xs">
                                条目 ID：{item.id}
                            </Typography.Text>
                        </Flex>
                    </Flex>
                ) : (
                    <Form.Item
                        label="姿势图片"
                        required
                        validateStatus={fileError ? "error" : undefined}
                        help={fileError || "支持 PNG / JPEG / WebP（20 MB 以内），上传后自动生成缩略图并立即就绪。"}
                    >
                        <Flex align="center" gap={12} wrap="wrap">
                            <input
                                ref={fileInputRef}
                                type="file"
                                accept="image/png,image/jpeg,image/webp"
                                className="hidden"
                                data-testid="pose-upload-file-input"
                                onChange={handleFileChange}
                            />
                            <Button icon={<Upload size={14} />} onClick={() => fileInputRef.current?.click()}>
                                {selectedFile ? "重新选择图片" : "选择图片"}
                            </Button>
                            {selectedFile ? (
                                <Typography.Text type="secondary" className="!text-xs">
                                    {selectedFile.name}（{formatFileSize(selectedFile.size)}）
                                </Typography.Text>
                            ) : null}
                        </Flex>
                        {previewUrl ? (
                            <div
                                className="mt-3 inline-flex items-center justify-center rounded-lg p-2"
                                style={{
                                    border: `1px solid ${antToken.colorBorderSecondary}`,
                                    background: antToken.colorFillQuaternary,
                                }}
                            >
                                <img
                                    src={previewUrl}
                                    alt="姿势图预览"
                                    style={{ maxHeight: 140, maxWidth: 200, objectFit: "contain", borderRadius: antToken.borderRadiusSM }}
                                />
                            </div>
                        ) : null}
                    </Form.Item>
                )}

                <Form.Item name="name" label="姿势名称" rules={[{ required: true, whitespace: true, message: "请填写姿势名称" }]}>
                    <Input maxLength={160} placeholder="例如：自然站立" />
                </Form.Item>

                <Row gutter={12}>
                    <Col xs={24} sm={12}>
                        <Form.Item name="system" label="所属体系" rules={[{ required: true, whitespace: true, message: "请填写所属体系" }]}>
                            <AutoComplete options={systemOptions} placeholder="例如：全身单人・标准系" />
                        </Form.Item>
                    </Col>
                    <Col xs={24} sm={12}>
                        <Form.Item name="category" label="姿势分类" rules={[{ required: true, whitespace: true, message: "请填写姿势分类" }]}>
                            <Input maxLength={80} placeholder="例如：站姿" />
                        </Form.Item>
                    </Col>
                </Row>

                <Row gutter={12}>
                    <Col xs={24} sm={12}>
                        <Form.Item name="angle" label="视角">
                            <Select options={angleOptions} />
                        </Form.Item>
                    </Col>
                    <Col xs={24} sm={12}>
                        <Form.Item
                            name="code"
                            label="编号（可选）"
                            extra={isEditing ? undefined : "编号相同的多张图会合并为同一姿势卡片的不同视角"}
                        >
                            <Input maxLength={40} placeholder="例如：C001" />
                        </Form.Item>
                    </Col>
                </Row>

                <Row gutter={12}>
                    <Col xs={24} sm={12}>
                        <Form.Item name="groupKey" label="分组键（可选）" extra="留空由系统按编号或名称自动聚合">
                            <Input maxLength={120} placeholder="例如：stand-basic-001" />
                        </Form.Item>
                    </Col>
                    <Col xs={24} sm={12}>
                        <Form.Item name="keywords" label="检索关键词（可选）" extra="多个关键词用逗号或空格分隔">
                            <Input maxLength={240} placeholder="例如：站立, 叉腰, 商业棚拍" />
                        </Form.Item>
                    </Col>
                </Row>

                {isEditing ? (
                    <Form.Item name="enabled" label="前台可见状态" valuePropName="checked">
                        <Switch checkedChildren="已启用" unCheckedChildren="已停用" />
                    </Form.Item>
                ) : null}
            </Form>
        </Modal>
    );
}
