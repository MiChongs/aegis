"use client";

import { useState } from "react";
import { ChevronDown, History } from "lucide-react";
import { Pager, Section, StateBlock, errorMessage } from "@/components/users/detail/kit";
import { JsonViewer } from "@/components/ui/json-viewer";
import type { NumberSettingsLog } from "@/lib/api/user-number";
import { formatDateTime } from "@/lib/datetime";
import { useNumberSettingsLogQuery } from "@/lib/user-number-hooks";
import { cn } from "@/lib/utils";

/**
 * 号码设置的改动日志：谁、什么时候、改了哪些项（后端 usernumber.DiffSettings 写的摘要），
 * 展开看改动前后的整份设置。同一时刻只展开一条：两份 Monaco 已经不轻。
 */
export function NumberSettingsLogSection({ appKey }: { appKey: string }) {
  const [page, setPage] = useState(1);
  const [limit, setLimit] = useState(10);
  const [openId, setOpenId] = useState<number | null>(null);
  const query = useNumberSettingsLogQuery(appKey, { page, limit });
  const data = query.data;
  const items = data?.items ?? [];

  return (
    <Section
      title="改动日志"
      icon={History}
      tone="neutral"
      flush
      footer={
        data && data.total > 0 ? (
          <Pager
            page={page}
            limit={limit}
            total={data.total}
            limits={[10, 20, 50]}
            onPage={setPage}
            onLimit={(value) => {
              setLimit(value);
              setPage(1);
            }}
          />
        ) : null
      }
    >
      {query.isLoading ? (
        <div className="py-8 text-center text-xs text-muted-foreground">加载中</div>
      ) : query.error ? (
        <StateBlock kind="error" compact description={errorMessage(query.error)} onRetry={() => void query.refetch()} />
      ) : items.length === 0 ? (
        <StateBlock compact icon={History} title="暂无改动" />
      ) : (
        <ul className={cn("divide-y transition-opacity", query.isFetching && "opacity-60")}>
          {items.map((item) => (
            <LogItem key={item.id} item={item} open={openId === item.id} onToggle={() => setOpenId(openId === item.id ? null : item.id)} />
          ))}
        </ul>
      )}
    </Section>
  );
}

function LogItem({ item, open, onToggle }: { item: NumberSettingsLog; open: boolean; onToggle: () => void }) {
  const summary = item.summary ?? [];
  return (
    <li>
      <button type="button" onClick={onToggle} className="flex w-full items-start gap-3 px-4 py-3 text-left hover:bg-accent/30 sm:px-5">
        <ChevronDown className={cn("mt-0.5 size-3.5 shrink-0 text-muted-foreground transition-transform", open && "rotate-180")} />
        <div className="min-w-0 flex-1 space-y-1">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs">
            <span className="font-medium">{item.operator || "—"}</span>
            <span className="tabular-nums text-muted-foreground">{formatDateTime(item.createdAt)}</span>
          </div>
          {summary.length ? (
            <ul className="space-y-0.5 text-[11px] text-muted-foreground">
              {summary.map((line, index) => (
                <li key={index} className="break-all">
                  {line}
                </li>
              ))}
            </ul>
          ) : (
            <div className="text-[11px] text-muted-foreground">没有改动</div>
          )}
        </div>
      </button>
      {open ? (
        <div className="grid gap-3 border-t bg-muted/20 px-4 py-3 sm:px-5 lg:grid-cols-2">
          <div className="min-w-0 space-y-1.5">
            <div className="text-[11px] font-medium text-muted-foreground">改动前</div>
            <JsonViewer value={JSON.stringify(item.before, null, 2)} height={320} />
          </div>
          <div className="min-w-0 space-y-1.5">
            <div className="text-[11px] font-medium text-muted-foreground">改动后</div>
            <JsonViewer value={JSON.stringify(item.after, null, 2)} height={320} />
          </div>
        </div>
      ) : null}
    </li>
  );
}
