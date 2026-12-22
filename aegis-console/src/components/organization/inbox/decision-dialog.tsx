"use client";

import { useState } from "react";
import { Loader2 } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Textarea } from "@/components/ui/textarea";
import type { ApprovalInstance } from "@/lib/api/organization";
import { Field } from "../section-kit";

export type Decision = { instance: ApprovalInstance; action: "approved" | "rejected" };

export function DecisionDialog({ decision, pending, onClose, onSubmit }: {
  decision: Decision | null;
  pending: boolean;
  onClose: () => void;
  onSubmit: (comment: string) => void;
}) {
  return (
    <Dialog open={decision !== null} onOpenChange={(open) => !open && !pending && onClose()}>
      <DialogContent className="sm:max-w-md" aria-describedby={undefined}>
        {decision ? <DecisionForm decision={decision} pending={pending} onClose={onClose} onSubmit={onSubmit} /> : null}
      </DialogContent>
    </Dialog>
  );
}

function DecisionForm({ decision, pending, onClose, onSubmit }: {
  decision: Decision;
  pending: boolean;
  onClose: () => void;
  onSubmit: (comment: string) => void;
}) {
  const [comment, setComment] = useState("");
  const reject = decision.action === "rejected";
  // 驳回必须写明原因，发起人只看得到这一句
  const blocked = pending || (reject && !comment.trim());
  return (
    <form className="grid gap-4" onSubmit={(e) => { e.preventDefault(); if (!blocked) onSubmit(comment.trim()); }}>
      <DialogHeader>
        <DialogTitle>{reject ? "驳回" : "通过"}</DialogTitle>
        <p className="text-sm break-words text-muted-foreground">{decision.instance.summary}</p>
      </DialogHeader>
      <Field label={reject ? "意见" : "意见（可选）"} htmlFor="decision-comment">
        <Textarea id="decision-comment" autoFocus rows={3} maxLength={500} value={comment} onChange={(e) => setComment(e.target.value)} />
      </Field>
      <DialogFooter>
        <Button type="button" variant="ghost" disabled={pending} onClick={onClose}>取消</Button>
        <Button type="submit" variant={reject ? "destructive" : "default"} disabled={blocked}>
          {pending ? <Loader2 className="animate-spin" /> : null}
          {reject ? "驳回" : "通过"}
        </Button>
      </DialogFooter>
    </form>
  );
}
