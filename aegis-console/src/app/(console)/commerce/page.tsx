"use client";

import { Suspense, useMemo, useState } from "react";
import { NuqsAdapter } from "nuqs/adapters/next/app";
import { AppPicker } from "@/components/access/pickers";
import {
  COMMERCE_TABS,
  financeQueryOf,
  resolveRange,
  useCommerceState,
  type CommerceState,
  type OpenLedger,
  type SetCommerceState
} from "@/components/commerce/commerce-state";
import { ExportReportDialog } from "@/components/commerce/finance/export-dialog";
import { FinanceOverview } from "@/components/commerce/finance/finance-overview";
import { FinanceReportViews } from "@/components/commerce/finance/finance-report";
import { FinanceToolbar } from "@/components/commerce/finance/finance-toolbar";
import { ReconcilePanel } from "@/components/commerce/finance/reconcile-panel";
import { ReceiptLocaleSelect } from "@/components/commerce/receipt-locale-select";
import { CommerceSettingsPanel } from "@/components/commerce/wallet-config-panel";
import { VipTransactionsPanel } from "@/components/commerce/vip-transactions-panel";
import { WalletTransactionsPanel } from "@/components/commerce/wallet-transactions-panel";
import { PaymentOrdersPanel } from "@/components/payment/payment-orders-panel";
import { PaymentRefundsPanel } from "@/components/payment/payment-refunds-panel";
import { errorText } from "@/components/releases/release-shared";
import { Button } from "@/components/ui/button";
import { EmptyState, LoadingState } from "@/components/ui/data-state";
import { WidgetBoundary } from "@/components/ui/error-boundary";
import { SectionHeading } from "@/components/ui/section-heading";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useAdminAppCommerceSettingsQuery, useAdminAppsQuery } from "@/lib/admin-hooks";
import { useAppScopeStore } from "@/lib/app-scope-store";
import { usePaymentReceiptCapabilityQuery } from "@/lib/commerce-hooks";
import { useFinanceReportQuery } from "@/lib/finance-hooks";
import { useAppPermissionChecker } from "@/lib/permissions";
import { cn } from "@/lib/utils";

/**
 * 交易中心。
 *
 * 与 `/apps/{appKey}?tab=payment` 的分工是**配置 vs 运营**：那边是渠道密钥、限额这类应用配置，
 * 这里看已经发生的钱。概览与财务报表读同一份报表（docs/finance.md），两页不会对不上。
 */
export default function CommercePage() {
  return (
    <Suspense fallback={<LoadingState title="正在加载交易中心" />}>
      <WidgetBoundary title="交易中心">
        <NuqsAdapter>
          <CommerceCenter />
        </NuqsAdapter>
      </WidgetBoundary>
    </Suspense>
  );
}

const RECEIPT_TABS = new Set<CommerceState["tab"]>(["orders", "refunds", "wallet"]);

function CommerceCenter() {
  const [state, setState] = useCommerceState();
  const apps = useAdminAppsQuery();
  const lastAppKey = useAppScopeStore((store) => store.lastAppKey);
  const setLastAppKey = useAppScopeStore((store) => store.setLastAppKey);
  const list = apps.data ?? [];
  const app = list.find((item) => item.appKey === (state.app ?? lastAppKey)) ?? list[0];
  const can = useAppPermissionChecker(app?.id);

  const capability = usePaymentReceiptCapabilityQuery(app?.id);
  const [localeOverride, setLocaleOverride] = useState<string | null>(null);
  const receiptLocale = localeOverride ?? capability.data?.defaultLocale ?? "en";
  const receiptLocaleLabel = capability.data?.locales?.find((item) => item.tag === receiptLocale)?.nativeName ?? receiptLocale;
  // 钱包币种来自应用级交易设置，与凭证上印的是同一个值
  const walletCurrency = useAdminAppCommerceSettingsQuery(app?.appKey).data?.walletCurrency || "CNY";

  if (apps.isPending) return <LoadingState title="正在加载交易中心" />;
  if (!app) {
    return (
      <div className="page-stack">
        <SectionHeading title="交易中心" />
        <EmptyState title="暂无应用" />
      </div>
    );
  }

  const appKey = app.appKey;
  const openLedger: OpenLedger = (tab, filter) => void setState({ tab, status: filter?.status ?? null, q: filter?.q ?? null });
  // 同一页签内再次下钻时换 key，让列表按新的初始筛选重挂
  const ledgerKey = `${appKey}:${state.status ?? ""}:${state.q ?? ""}`;
  const ledger = {
    appId: app.id,
    appKey,
    receiptLocale,
    receiptLocaleLabel,
    initial: { status: state.status, q: state.q }
  };

  return (
    <div className="page-stack">
      <SectionHeading
        title="交易中心"
        action={
          <AppPicker
            className="w-40 sm:w-56"
            value={[app.id]}
            onChange={([id]) => {
              const next = list.find((item) => item.id === id);
              if (!next) return;
              setLastAppKey(next.appKey);
              setLocaleOverride(null);
              void setState({ app: next.appKey, currency: null, status: null, q: null });
            }}
          />
        }
      />
      <Tabs
        value={state.tab}
        onValueChange={(tab) => void setState({ tab: tab as CommerceState["tab"], status: null, q: null })}
        className="gap-4"
      >
        <div className="flex items-center justify-between gap-3">
          <div className="min-w-0 overflow-x-auto">
            <TabsList>
              {COMMERCE_TABS.map((tab) => (
                <TabsTrigger
                  key={tab.value}
                  // 窄屏上页签排不下：把当前页签滚到看得见的位置
                  ref={state.tab === tab.value ? (node) => node?.scrollIntoView({ inline: "nearest", block: "nearest" }) : undefined}
                  value={tab.value}
                  className="px-3"
                >
                  {tab.label}
                </TabsTrigger>
              ))}
            </TabsList>
          </div>
          {RECEIPT_TABS.has(state.tab) ? (
            <div className="hidden sm:block">
              <ReceiptLocaleSelect appId={app.id} value={receiptLocale} onChange={setLocaleOverride} />
            </div>
          ) : null}
        </div>
        <TabsContent value="overview">
          <FinanceTab appKey={appKey} state={state} setState={setState} openLedger={openLedger} canExport={can("app:commerce:export")} />
        </TabsContent>
        <TabsContent value="finance">
          <FinanceTab appKey={appKey} state={state} setState={setState} openLedger={openLedger} canExport={can("app:commerce:export")} />
        </TabsContent>
        <TabsContent value="orders">
          <PaymentOrdersPanel key={ledgerKey} {...ledger} />
        </TabsContent>
        <TabsContent value="refunds">
          <PaymentRefundsPanel key={ledgerKey} {...ledger} />
        </TabsContent>
        <TabsContent value="wallet">
          <WalletTransactionsPanel
            key={ledgerKey}
            appKey={appKey}
            receiptLocale={receiptLocale}
            receiptLocaleLabel={receiptLocaleLabel}
            walletCurrency={walletCurrency}
            initialKeyword={state.q}
          />
        </TabsContent>
        <TabsContent value="vip">
          <VipTransactionsPanel key={appKey} appId={app.id} appKey={appKey} />
        </TabsContent>
        <TabsContent value="reconcile">
          <ReconcilePanel key={appKey} appKey={appKey} canExport={can("app:commerce:export")} openLedger={openLedger} />
        </TabsContent>
        <TabsContent value="wallet-config">
          <CommerceSettingsPanel key={appKey} appKey={appKey} walletCurrency={walletCurrency} />
        </TabsContent>
      </Tabs>
    </div>
  );
}

/** 概览与财务报表共用的一份取数与范围条 */
function FinanceTab({
  appKey,
  state,
  setState,
  openLedger,
  canExport
}: {
  appKey: string;
  state: CommerceState;
  setState: SetCommerceState;
  openLedger: OpenLedger;
  canExport: boolean;
}) {
  const query = useMemo(() => financeQueryOf(state), [state]);
  const report = useFinanceReportQuery(appKey, query);
  const data = report.data;
  return (
    <div className="flex flex-col gap-4">
      <FinanceToolbar state={state} setState={setState} report={data}>
        {canExport ? <ExportReportDialog appKey={appKey} query={query} rangeLabel={resolveRange(state.range).label} /> : null}
      </FinanceToolbar>
      {report.isPending ? (
        <FinanceSkeleton />
      ) : !data ? (
        <div className="flex h-72 flex-col items-center justify-center gap-3 rounded-2xl border bg-card">
          <p className="text-sm text-muted-foreground">{errorText(report.error, "报表加载失败")}</p>
          <Button size="sm" variant="outline" onClick={() => void report.refetch()}>
            重试
          </Button>
        </div>
      ) : (
        <div className={cn("transition-opacity", report.isPlaceholderData && "opacity-60")}>
          {state.tab === "finance" ? (
            <FinanceReportViews report={data} state={state} setState={setState} openLedger={openLedger} />
          ) : (
            <FinanceOverview appKey={appKey} report={data} setState={setState} openLedger={openLedger} />
          )}
        </div>
      )}
    </div>
  );
}

function FinanceSkeleton() {
  return (
    <div className="flex flex-col gap-4">
      <Skeleton className="h-96 w-full rounded-2xl" />
      <Skeleton className="h-48 w-full rounded-2xl" />
      <div className="grid gap-4 lg:grid-cols-2">
        <Skeleton className="h-72 w-full rounded-2xl" />
        <Skeleton className="h-72 w-full rounded-2xl" />
      </div>
    </div>
  );
}
