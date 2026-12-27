const BYTE_UNITS = ["B", "KB", "MB", "GB", "TB"] as const;

type ByteFormatOptions = {
    /** 非正数或非有限值时的回退文本，默认 `"0 B"`。 */
    zeroText?: string;
    /** 单位索引上限（默认到 TB）。 */
    maxUnitIndex?: number;
    /** 非字节单位的小数位计算；默认固定 2 位。 */
    fractionDigits?: (value: number, unitIndex: number) => number;
};

/** 唯一 1024 进制字节换算逻辑（供存储容量与媒体大小统一复用）。 */
export function formatByteSize(bytes: number, options?: ByteFormatOptions): string {
    if (!Number.isFinite(bytes) || bytes <= 0) {
        return options?.zeroText ?? "0 B";
    }
    const maxIndex = Math.min(options?.maxUnitIndex ?? BYTE_UNITS.length - 1, BYTE_UNITS.length - 1);
    let value = bytes;
    let index = 0;
    while (value >= 1024 && index < maxIndex) {
        value /= 1024;
        index += 1;
    }
    const digits = index === 0 ? 0 : (options?.fractionDigits ? options.fractionDigits(value, index) : 2);
    return `${value.toFixed(digits)} ${BYTE_UNITS[index]}`;
}

/** 将字节数格式化为人类可读容量（账号/管理端统一使用）。 */
export function formatStorageBytes(bytes: number) {
    return formatByteSize(bytes);
}
