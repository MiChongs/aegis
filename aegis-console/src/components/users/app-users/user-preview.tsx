"use client";

import * as React from "react";
import Link from "next/link";
import { ArrowDown, ArrowUp, Ban, Copy, Crown, ExternalLink } from "lucide-react";
import { toast } from "sonner";
import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { Sheet, SheetContent, SheetDescription, SheetTitle } from "@/components/ui/sheet";
import { NumberChip } from "@/components/apps/user-number/number-shared";
import { Fact, Facts } from "@/components/users/detail/user-detail-shared";
import type { AdminAppUserItem } from "@/lib/api/types";
import { cn } from "@/lib/utils";
import { displayName, fmtDate, fmtTime, formatCount, initials, regionLabel, relativeTime, vipState } from "./shared";

/**
 * 快速预览：点列表里的一行，在右侧看这个人的要点，不离开列表。
 *
 * 数据直接取列表行（不另发请求），所以打开是瞬时的；要做处置或看流水再进详情页。
 * ↑ / ↓ 在当前页里切换上一位、下一位，回车进详情：逐个核对一批可疑账号时手不用离开键盘。
 */
export function UserPreviewSheet({
  user,
  detailHref,
  onClose,
  onOpenDetail,
  onStep,
  canPrev,
  canNext
}: {
  user: AdminAppUserItem | null;
  detailHref: string | null;
  onClose: () => void;
  onOpenDetail: () => void;
  onStep: (delta: -1 | 1) => void;
  canPrev: boolean;
  canNext: boolean;
}) {
  return (
    <Sheet open={Boolean(user)} onOpenChange={(open) => (open ? null : onClose())}>
      <SheetContent
        side="right"
        className="w-[440px] gap-0 p-0"
        onKeyDown={(event) => {
          if (event.target instanceof HTMLInputElement) return;
          if (event.key === "ArrowDown" || event.key === "j") {
            event.preventDefault();
            if (canNext) onStep(1);
          } else if (event.key === "ArrowUp" || event.key === "k") {
            event.preventDefault();
            if (canPrev) onStep(-1);
          } else if (event.key === "Enter" && detailHref && !(event.target instanceof HTMLButtonElement || event.target instanceof HTMLAnchorElement)) {
            event.preventDefault();
            onOpenDetail();
          }
        }}
      >
        {user ? <PreviewBody user={user} detailHref={detailHref} onStep={onStep} canPrev={canPrev} canNext={canNext} /> : null}
      </SheetContent>
    </Sheet>
  );
}

async function copyText(value: string, label: string) {
  try {
    await navigator.clipboard.writeText(value);
    toast.success(`已复制${label}`);
  } catch {
    toast.error("复制失败");
  }
}

function PreviewBody({
  user,
  detailHref,
  onStep,
  canPrev,
  canNext
}: {
  user: AdminAppUserItem;
  detailHref: string | null;
  onStep: (delta: -1 | 1) => void;
  canPrev: boolean;
  canNext: boolean;
}) {
  const enabled = user.enabled !== false;
  const vip = vipState(user);
  const region = regionLabel(user.registerProvince, user.registerCity);

  return (
    <div className="flex h-full min-h-0 flex-col">
      {/* 身份 */}
      <div className="relative border-b px-5 pt-5 pb-4">
        <div className="flex items-start gap-3.5 pr-10">
          <div className="relative shrink-0">
            <Avatar className="size-14 ring-1 ring-border">
              <AvatarImage src={typeof user.avatar === "string" ? user.avatar : ""} alt="" />
              <AvatarFallback className="text-base font-medium">{initials(user.nickname, user.account)}</AvatarFallback>
            </Avatar>
            <span
              aria-label={enabled ? "正常" : "受限"}
              className={cn("absolute -right-0.5 -bottom-0.5 size-3.5 rounded-full ring-[3px] ring-background", enabled ? "bg-emerald-500" : "bg-red-500")}
            />
          </div>
          <div className="min-w-0 flex-1">
            <SheetTitle className="truncate text-lg leading-7 font-semibold">{displayName(user)}</SheetTitle>
            <SheetDescription className="mt-0.5 flex min-w-0 flex-wrap items-center gap-1.5 text-xs">
              {user.account ? <span className="truncate">@{user.account}</span> : null}
              <NumberChip number={user.number} tier={user.numberTier} />
              <span className="rounded bg-muted px-1 font-mono text-[10px] leading-4">#{user.id}</span>
            </SheetDescription>
            <div className="mt-2.5 flex flex-wrap items-center gap-1.5">
              {enabled ? (
                <span className="inline-flex items-center gap-1 rounded-full bg-emerald-500/10 px-2 py-0.5 text-[11px] font-medium text-emerald-700 dark:text-emerald-400">
                  <span className="size-1.5 rounded-full bg-emerald-500" />
                  正常
                </span>
              ) : (
                <span className="inline-flex items-center gap-1 rounded-full bg-red-500/10 px-2 py-0.5 text-[11px] font-medium text-red-700 dark:text-red-400">
                  <Ban className="size-3" />
                  受限
                </span>
              )}
              {vip === "lifetime" || vip === "active" ? (
                <span className="inline-flex items-center gap-1 rounded-full bg-amber-500/12 px-2 py-0.5 text-[11px] font-medium text-amber-700 dark:text-amber-300">
                  <Crown className="size-3" />
                  {vip === "lifetime" ? "永久会员" : `会员至 ${fmtDate(user.vipExpireAt)}`}
                </span>
              ) : vip === "expired" ? (
                <span className="rounded-full bg-muted px-2 py-0.5 text-[11px] text-muted-foreground">会员已于 {fmtDate(user.vipExpireAt)} 到期</span>
              ) : null}
            </div>
          </div>
        </div>

        <div className="mt-4 flex items-center gap-2">
          {detailHref ? (
            <Button asChild size="sm" className="h-8 flex-1 gap-1.5 text-xs">
              <Link href={detailHref}>
                <ExternalLink className="size-3.5" />
                打开详情
              </Link>
            </Button>
          ) : null}
          {user.publicId ? (
            <Button size="sm" variant="outline" className="h-8 gap-1.5 text-xs" onClick={() => void copyText(String(user.publicId), "对外 ID")}>
              <Copy className="size-3.5" />
              对外 ID
            </Button>
          ) : null}
          <div className="flex items-center rounded-md border">
            <Button size="icon" variant="ghost" className="size-8 rounded-r-none" aria-label="上一位" disabled={!canPrev} onClick={() => onStep(-1)}>
              <ArrowUp className="size-3.5" />
            </Button>
            <span className="h-4 w-px bg-border" aria-hidden />
            <Button size="icon" variant="ghost" className="size-8 rounded-l-none" aria-label="下一位" disabled={!canNext} onClick={() => onStep(1)}>
              <ArrowDown className="size-3.5" />
            </Button>
          </div>
        </div>
      </div>

      {/* 要点 */}
      <div className="min-h-0 flex-1 overflow-y-auto px-5 pb-6">
        <div className="grid grid-cols-2 gap-2 py-4">
          <PreviewStat label="积分" value={formatCount(user.integral)} />
          <PreviewStat label="经验" value={formatCount(user.experience)} />
        </div>

        {!enabled ? (
          <div className="mb-4 rounded-lg border border-red-500/25 bg-red-500/5 px-3 py-2.5 text-xs">
            <div className="font-medium text-red-700 dark:text-red-400">
              {user.disabledEndTime ? `受限至 ${fmtTime(user.disabledEndTime)}` : "长期受限"}
            </div>
            {user.disabledReason ? <div className="mt-1 break-all text-muted-foreground">{user.disabledReason}</div> : null}
          </div>
        ) : null}

        <PreviewSection title="身份">
          <Facts>
            <Fact label="用户 ID" value={String(user.id)} mono />
            <Fact label="对外 ID" value={user.publicId ? String(user.publicId) : undefined} mono />
            <Fact label="号码" value={user.number || undefined} mono />
            <Fact label="账号" value={user.account || undefined} />
          </Facts>
        </PreviewSection>

        <PreviewSection title="联系方式">
          <Facts>
            <Fact label="邮箱" value={user.email || undefined} />
            <Fact label="手机" value={user.phone || undefined} mono />
          </Facts>
        </PreviewSection>

        <PreviewSection title="注册">
          <Facts>
            <Fact label="时间" value={fmtTime(user.registerTime || user.createdAt)} hint={relativeTime(user.registerTime || user.createdAt)} />
            <Fact label="IP" value={user.registerIp || undefined} mono />
            <Fact label="属地" value={region || undefined} />
            <Fact label="运营商" value={user.registerIsp || undefined} />
            <Fact label="标识码" value={user.markcode || undefined} mono />
          </Facts>
        </PreviewSection>
      </div>
    </div>
  );
}

function PreviewStat({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-xl bg-muted/50 px-3 py-2.5">
      <div className="text-[11px] text-muted-foreground">{label}</div>
      <div className="mt-0.5 text-lg leading-6 font-semibold tabular-nums">{value}</div>
    </div>
  );
}

function PreviewSection({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section className="mb-4">
      <h3 className="mb-0.5 text-[11px] font-medium text-muted-foreground">{title}</h3>
      {children}
    </section>
  );
}
