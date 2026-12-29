import type { AIGatewayRequest, AIGatewaySettings } from "@/lib/api/ai-gateway";

export const welcomeLimits = [
  { key: "minAccountHours", label: "注册满", unit: "小时", max: 8760 },
  { key: "ipDailyLimit", label: "同一 IP 每日上限", unit: "份", max: 1000000 },
  { key: "deviceDailyLimit", label: "同一设备每日上限", unit: "份", max: 1000000 },
  { key: "appDailyLimit", label: "应用每日上限", unit: "份", max: 1000000 }
] as const;

export const disconnectLimits = [
  { key: "windowMinutes", label: "统计窗口", unit: "分钟", max: 1440 },
  { key: "threshold", label: "触发次数", unit: "次", max: 10000 },
  { key: "cooldownMinutes", label: "冷却时间", unit: "分钟", max: 10080 }
] as const;

export function protectionDraft(settings?: AIGatewaySettings) {
  const gift = settings?.welcome;
  const guard = settings?.disconnectGuard;
  return {
    requireOAuth: gift?.requireOAuth ?? false,
    minAccountHours: String(gift?.minAccountHours ?? 0),
    ipDailyLimit: String(gift?.ipDailyLimit ?? 3),
    deviceDailyLimit: String(gift?.deviceDailyLimit ?? 1),
    appDailyLimit: String(gift?.appDailyLimit ?? 100),
    guardEnabled: guard?.enabled ?? true,
    windowMinutes: String(guard?.windowMinutes ?? 5),
    threshold: String(guard?.threshold ?? 3),
    cooldownMinutes: String(guard?.cooldownMinutes ?? 15)
  };
}

type ProtectionDraft = ReturnType<typeof protectionDraft>;

export function protectionError(draft: ProtectionDraft) {
  for (const fields of [welcomeLimits, disconnectLimits]) {
    const min = fields === disconnectLimits && draft.guardEnabled ? 1 : 0;
    for (const field of fields) {
      const raw = draft[field.key].trim();
      if (!/^\d+$/.test(raw) || Number(raw) < min || Number(raw) > field.max) {
        return `${field.label}应为 ${min} 到 ${field.max} 之间的整数`;
      }
    }
  }
}

export function settlementBasis(record: Pick<AIGatewayRequest, "status" | "errorCode" | "usageEstimated">) {
  switch (record.status) {
    case "reserved": return "等待上游结果，额度暂扣中";
    case "expired": return "暂扣已到期，额度已放回";
    case "refunded": return "已按原扣费明细退款";
    case "aborted": return "客户端中途断开，按输入和已生成内容估算用量";
    case "failed":
      if (record.errorCode === "client_closed") return "客户端在收到结果前断开，额度已放回";
      if (record.errorCode === "40519") return "通道达到上限，额度已放回";
      return "调用失败，额度已放回";
    case "succeeded": return record.usageEstimated ? "按估算用量结算" : "按本次实际用量结算";
  }
}
