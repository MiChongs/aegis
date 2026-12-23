"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useAdminToken } from "@/lib/admin-hooks";
import * as finance from "@/lib/api/finance";
import type {
  FinanceFormat,
  FinanceListExport,
  FinanceQuery,
  FinanceSection,
  FinanceSettings,
  FinanceStatementUpload
} from "@/lib/api/finance";

const FINANCE_KEYS = {
  report: ["finance-report"] as const,
  settings: ["finance-settings"] as const,
  reconciliation: ["finance-reconciliation"] as const
};

export function useFinanceReportQuery(appKey: string | undefined, query: FinanceQuery) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [...FINANCE_KEYS.report, token, appKey, query],
    queryFn: () => finance.getFinanceReport(token!, appKey!, query),
    enabled: Boolean(token && appKey),
    // 同一应用内换时间窗沿用上一份；换应用不沿用，否则会把别的应用的钱显示出来
    placeholderData: (previous, previousQuery) =>
      previousQuery?.queryKey[FINANCE_KEYS.report.length + 1] === appKey ? previous : undefined
  });
}

export function useFinanceSettingsQuery(appKey?: string) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [...FINANCE_KEYS.settings, token, appKey],
    queryFn: () => finance.getFinanceSettings(token!, appKey!),
    enabled: Boolean(token && appKey)
  });
}

/** 费率、税率与目标参与报表计算，保存后两边一起失效 */
export function useUpdateFinanceSettingsMutation(appKey: string) {
  const token = useAdminToken();
  const client = useQueryClient();
  return useMutation({
    mutationFn: (payload: FinanceSettings) => finance.updateFinanceSettings(token!, appKey, payload),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: FINANCE_KEYS.settings });
      void client.invalidateQueries({ queryKey: FINANCE_KEYS.report });
    }
  });
}

/** 对账要扫全部流水，不随窗口聚焦重跑 */
export function useFinanceReconciliationQuery(appKey: string | undefined, days: number) {
  const token = useAdminToken();
  return useQuery({
    queryKey: [...FINANCE_KEYS.reconciliation, token, appKey, days],
    queryFn: () => finance.getFinanceReconciliation(token!, appKey!, days),
    enabled: Boolean(token && appKey),
    staleTime: 60_000,
    refetchOnWindowFocus: false
  });
}

export function useMatchStatementMutation(appKey: string) {
  const token = useAdminToken();
  return useMutation({
    mutationFn: (upload: FinanceStatementUpload) => finance.matchFinanceStatement(token!, appKey, upload)
  });
}

export function useDownloadStatementMutation(appKey: string) {
  const token = useAdminToken();
  return useMutation({
    mutationFn: (upload: FinanceStatementUpload) => finance.downloadFinanceStatement(token!, appKey, upload)
  });
}

export function useExportFinanceReportMutation(appKey: string) {
  const token = useAdminToken();
  return useMutation({
    mutationFn: (query: FinanceQuery & { format: FinanceFormat; sections?: FinanceSection[] }) =>
      finance.exportFinanceReport(token!, appKey, query)
  });
}

export function useExportFinanceListMutation(appKey: string) {
  const token = useAdminToken();
  return useMutation({
    mutationFn: (query: FinanceListExport) => finance.exportFinanceList(token!, appKey, query)
  });
}
