"use client";

import { QuestionCircleOutlined } from "@ant-design/icons";
import { InputNumber, Switch, Tooltip } from "antd";
import type { ReactNode } from "react";

export function SectionHeading({ title, description }: { title: string; description?: string }) {
    return (
        <header className="admin-model-editor-section-heading">
            <h2 className="inline-flex items-center gap-1.5">
                <span>{title}</span>
                {description ? (
                    <Tooltip title={description}>
                        <QuestionCircleOutlined className="cursor-help text-sm opacity-45" aria-label={description} />
                    </Tooltip>
                ) : null}
            </h2>
        </header>
    );
}

export function Field({ label, children }: { label: string; children: ReactNode }) {
    return (
        <label className="admin-capability-field">
            <span className="admin-capability-field-label">{label}</span>
            {children}
        </label>
    );
}

export function NumberField({
    label,
    value,
    min = 0,
    max,
    stacked = false,
    disabled,
    onChange,
}: {
    label: string;
    value?: number;
    min?: number;
    max?: number;
    stacked?: boolean;
    disabled?: boolean;
    onChange: (value: number) => void;
}) {
    return (
        <label className={`admin-capability-number-field${stacked ? " is-stacked" : ""}`}>
            <span className="admin-capability-field-label">{label}</span>
            <InputNumber
                className="w-full"
                disabled={disabled}
                min={min}
                max={max}
                precision={0}
                value={value}
                onChange={(next) => onChange(Number(next) || 0)}
            />
        </label>
    );
}

export function ParameterField({
    label,
    description,
    supported,
    disabled,
    onChange,
}: {
    label: string;
    description: string;
    supported: boolean;
    disabled?: boolean;
    onChange: (supported: boolean) => void;
}) {
    return (
        <div className="admin-capability-parameter-field">
            <div className="min-w-0">
                <div className="admin-capability-parameter-field-title">{label}</div>
                <div className="admin-capability-parameter-field-desc">{description}</div>
            </div>
            <label className="admin-capability-parameter-switch">
                <span>支持</span>
                <Switch size="small" disabled={disabled} checked={supported} onChange={onChange} />
            </label>
        </div>
    );
}

export function BooleanField({
    label,
    supported,
    defaultChecked,
    disabled,
    onChange,
}: {
    label: string;
    supported: boolean;
    defaultChecked: boolean;
    disabled?: boolean;
    onChange: (next: { supported: boolean; default: boolean }) => void;
}) {
    return (
        <div className="admin-capability-boolean-field">
            <div className="min-w-0">
                <div className="admin-capability-boolean-field-title">{label}</div>
                <div className="admin-capability-boolean-field-desc">可发送参数与默认值</div>
            </div>
            <div className="admin-capability-boolean-switches">
                <label className="admin-capability-parameter-switch">
                    <span>支持</span>
                    <Switch
                        size="small"
                        disabled={disabled}
                        checked={supported}
                        onChange={(next) => onChange({ supported: next, default: next ? defaultChecked : false })}
                    />
                </label>
                <label className="admin-capability-parameter-switch">
                    <span>默认</span>
                    <Switch
                        size="small"
                        disabled={disabled || !supported}
                        checked={defaultChecked}
                        onChange={(next) => onChange({ supported, default: next })}
                    />
                </label>
            </div>
        </div>
    );
}

export function ProtocolParameterCard({
    step,
    title,
    description,
    children,
    className = "",
}: {
    step: string;
    title: string;
    description: string;
    children: ReactNode;
    className?: string;
}) {
    return (
        <section className={`admin-capability-protocol-card${className ? ` ${className}` : ""}`}>
            <header className="admin-capability-protocol-card-heading">
                <span>{step}</span>
                <div className="min-w-0 flex-1">
                    <h3 className="admin-capability-protocol-card-title">
                        <span>{title}</span>
                        <CardHeadingHelp description={description} />
                    </h3>
                </div>
            </header>
            <div className="admin-capability-protocol-fields">{children}</div>
        </section>
    );
}

function CardHeadingHelp({ description }: { description: string }) {
    if (!description.trim()) return null;
    return (
        <Tooltip title={description}>
            <button type="button" className="admin-capability-card-help" aria-label={description}>
                <QuestionCircleOutlined />
            </button>
        </Tooltip>
    );
}

export function ReferenceCard({
    step,
    title,
    description,
    children,
}: {
    step?: number;
    title: string;
    description: string;
    children: ReactNode;
}) {
    return (
        <section className="admin-capability-reference-card">
            <header className="admin-capability-reference-card-heading">
                <h3 className="admin-capability-reference-card-title">
                    {step != null ? <span className="admin-capability-step-badge">{step}</span> : null}
                    <span>{title}</span>
                    <CardHeadingHelp description={description} />
                </h3>
            </header>
            <div className="admin-capability-reference-fields">{children}</div>
        </section>
    );
}
