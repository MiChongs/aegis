"use client";

import { createContext, useContext, type ReactNode } from "react";
import type { TicketKind } from "@/lib/api/tickets";
import { feedbackDeskHref } from "@/lib/feedback-routing";

// 反馈台按当前类型决定称呼、查询条件和详情链接。

export type DeskConfig = {
  kind: TicketKind;
  /** 单条叫什么：工单 / 反馈 */
  noun: string;
  /** 对方叫什么：提单人 / 反馈人 */
  person: string;
  /**
   * 反馈台的列表、统计与应用栏计数是否排除新功能提议。意见反馈排除：提议在「新功能提议」页签里
   * 按阶段处理（desk-proposals.tsx），不和普通反馈混在一起。
   */
  proposals?: "exclude";
};

export const DESK_CONFIG: Record<TicketKind, DeskConfig> = {
  ticket: { kind: "ticket", noun: "工单", person: "提单人" },
  feedback: { kind: "feedback", noun: "反馈", person: "反馈人", proposals: "exclude" }
};

const DeskContext = createContext<DeskConfig>(DESK_CONFIG.feedback);

export function DeskProvider({ kind, children }: { kind: TicketKind; children: ReactNode }) {
  return <DeskContext.Provider value={DESK_CONFIG[kind]}>{children}</DeskContext.Provider>;
}

export function useDesk() {
  return useContext(DeskContext);
}

/** 某条工单 / 反馈的站内深链 */
export function deskLink(config: DeskConfig, id: number) {
  return feedbackDeskHref(config.kind, { id });
}

/** 某条新功能提议在提议页里的深链 */
export function proposalLink(id: number) {
  return `/feedback?tab=proposals&pid=${id}`;
}
