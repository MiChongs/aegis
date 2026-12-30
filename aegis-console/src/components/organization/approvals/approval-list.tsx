"use client";

import type { ReactNode } from "react";
import { ChevronRight } from "lucide-react";

import { Checkbox } from "@/components/ui/checkbox";
import type { ApprovalInstance } from "@/lib/api/organization";
import { cn } from "@/lib/utils";
import { PersonAvatar } from "../org-kit";
import { Panel, TimeText, placeholders } from "../section-kit";
import { ApprovalStatus, TriggerTag } from "./approval-kit";

export const APPROVAL_PLACEHOLDER: ApprovalInstance[] = placeholders(5, (i) => ({
  id: `p-${i}`, chainName: "", orgId: "", orgName: "组织名称", triggerType: "member_join", summary: "申请内容的一句话说明文字",
  requesterId: 0, requesterName: "发起人", requesterAvatar: "", subjectData: {}, steps: [], currentStep: 0, totalSteps: 1, status: "pending",
  stepsResult: [], pendingApprovers: [], executeStatus: "", createdAt: "2026-01-01T00:00:00Z", updatedAt: "2026-01-01T00:00:00Z",
}));

export function ApprovalList({ items, showOrg, stale, selection, onOpen, actions }: {
  items: ApprovalInstance[];
  showOrg?: boolean;
  stale?: boolean;
  selection?: { ids: string[]; onChange: (ids: string[]) => void };
  onOpen: (instance: ApprovalInstance) => void;
  actions?: (instance: ApprovalInstance) => ReactNode;
}) {
  return (
    <Panel className={cn("transition-opacity", stale && "opacity-60")}>
      <ul className="divide-y">
        {items.map((item) => {
          const checked = selection?.ids.includes(item.id) ?? false;
          return (
            <li key={item.id} className={cn("flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-3 transition-colors hover:bg-accent/50", checked && "bg-accent")}>
              {selection ? (
                <Checkbox
                  aria-label={`选择 ${item.summary}`}
                  checked={checked}
                  onCheckedChange={(on) => selection.onChange(on === true ? [...selection.ids, item.id] : selection.ids.filter((id) => id !== item.id))}
                />
              ) : null}
              <button
                type="button"
                onClick={() => onOpen(item)}
                className="flex min-w-0 flex-1 basis-56 items-center gap-3 rounded-lg text-left outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
              >
                <PersonAvatar name={item.requesterName} avatar={item.requesterAvatar} size="md" />
                <span className="grid min-w-0 flex-1 gap-1.5">
                  <span className="truncate text-sm font-medium">{item.summary}</span>
                  <span className="flex min-w-0 flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
                    <TriggerTag trigger={item.triggerType} />
                    {showOrg ? <span className="max-w-40 truncate">{item.orgName}</span> : null}
                    <span>{item.requesterName}</span>
                    <TimeText value={item.createdAt} />
                  </span>
                </span>
              </button>
              <span className="flex flex-wrap items-center gap-1.5"><ApprovalStatus instance={item} /></span>
              {actions?.(item) ?? <ChevronRight aria-hidden className="size-4 text-muted-foreground" />}
            </li>
          );
        })}
      </ul>
    </Panel>
  );
}
