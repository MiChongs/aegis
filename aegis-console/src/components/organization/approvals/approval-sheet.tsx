"use client";

import type { ReactNode } from "react";

import { Sheet, SheetContent, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import type { ApprovalInstance } from "@/lib/api/organization";
import { ApprovalStatus, TriggerTag } from "./approval-kit";
import { ApprovalTimeline } from "./approval-timeline";

/** 审批详情抽屉，组织内记录与收件箱共用；能做什么由调用方给 */
export function ApprovalSheet({ instance, showOrg, actions, onClose }: {
  instance: ApprovalInstance | null;
  showOrg?: boolean;
  actions?: ReactNode;
  onClose: () => void;
}) {
  return (
    <Sheet open={instance !== null} onOpenChange={(open) => !open && onClose()}>
      <SheetContent className="w-full gap-0 p-0 sm:max-w-lg" aria-describedby={undefined}>
        {instance ? (
          <>
            <SheetHeader className="gap-2.5 border-b p-5 pr-14">
              <SheetTitle className="leading-snug break-words">{instance.summary}</SheetTitle>
              <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
                <ApprovalStatus instance={instance} />
                <TriggerTag trigger={instance.triggerType} />
                {showOrg ? <span>{instance.orgName}</span> : null}
              </div>
            </SheetHeader>
            <div className="min-h-0 flex-1 overflow-y-auto p-5"><ApprovalTimeline instance={instance} /></div>
            {actions ? <SheetFooter className="flex-row flex-wrap justify-end border-t px-5 py-3">{actions}</SheetFooter> : null}
          </>
        ) : null}
      </SheetContent>
    </Sheet>
  );
}
