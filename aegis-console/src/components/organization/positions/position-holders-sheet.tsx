"use client";

import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import type { Position } from "@/lib/api/organization";
import { MemberRoster } from "../member-roster";
import { CodeChip } from "../org-kit";

export function PositionHoldersSheet({ position, onClose }: { position: Position | null; onClose: () => void }) {
  return (
    <Sheet open={position !== null} onOpenChange={(open) => !open && onClose()}>
      <SheetContent className="w-full gap-0 p-0 sm:max-w-md" aria-describedby={undefined}>
        {position ? (
          <>
            <SheetHeader className="gap-2 border-b p-5 pr-14">
              <SheetTitle>{position.name}</SheetTitle>
              <div className="flex items-center gap-2 text-xs text-muted-foreground tabular-nums">
                <CodeChip code={position.code} />
                <span>职级 {position.level}</span>
                <span>{position.memberCount} 人</span>
              </div>
            </SheetHeader>
            <div className="min-h-0 flex-1 overflow-y-auto p-5">
              <MemberRoster key={position.id} filter={{ positionId: position.id }} empty="暂无持有人" />
            </div>
          </>
        ) : null}
      </SheetContent>
    </Sheet>
  );
}
