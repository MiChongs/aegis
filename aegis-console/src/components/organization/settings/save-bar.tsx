import { Loader2 } from "lucide-react";

import { Button } from "@/components/ui/button";

/** 有未保存的改动时才出现 */
export function SaveBar({ dirty, pending, disabled, onReset }: { dirty: boolean; pending: boolean; disabled?: boolean; onReset: () => void }) {
  if (!dirty) return null;
  return (
    <div className="sticky bottom-3 z-10 mt-5 flex items-center justify-end gap-2 rounded-xl border bg-popover p-2.5">
      <span className="mr-auto pl-1.5 text-sm text-muted-foreground">有未保存的改动</span>
      <Button type="button" size="sm" variant="outline" disabled={pending} onClick={onReset}>还原</Button>
      <Button type="submit" size="sm" disabled={pending || disabled}>
        {pending ? <Loader2 className="animate-spin" /> : null}
        保存
      </Button>
    </div>
  );
}
