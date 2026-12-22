"use client";

import { useState } from "react";
import { Loader2, Minus, Plus } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import type { Position } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useCreatePositionMutation, useUpdatePositionMutation } from "@/lib/org-hooks";
import { CodeChip, toastError } from "../org-kit";
import { Field } from "../section-kit";

export function PositionDialog({ target, onClose }: { target: { position: Position | null } | null; onClose: () => void }) {
  return (
    <Dialog open={target !== null} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-md" aria-describedby={undefined}>
        {target ? <PositionForm position={target.position} onClose={onClose} /> : null}
      </DialogContent>
    </Dialog>
  );
}

function PositionForm({ position, onClose }: { position: Position | null; onClose: () => void }) {
  const { orgId } = useOrg();
  const create = useCreatePositionMutation(orgId);
  const update = useUpdatePositionMutation(orgId);
  const [name, setName] = useState(position?.name ?? "");
  const [level, setLevel] = useState(position?.level ?? 1);
  const [description, setDescription] = useState(position?.description ?? "");
  const pending = create.isPending || update.isPending;

  const submit = async () => {
    if (!name.trim() || pending) return;
    const payload = { name: name.trim(), level, description: description.trim() };
    try {
      if (position) await update.mutateAsync({ positionId: position.id, ...payload });
      else await create.mutateAsync(payload);
      toast.success(position ? "已保存" : "已新建");
      onClose();
    } catch (error) {
      toastError(error);
    }
  };

  return (
    <form className="grid gap-4" onSubmit={(e) => { e.preventDefault(); void submit(); }}>
      <DialogHeader><DialogTitle>{position ? "编辑岗位" : "新建岗位"}</DialogTitle></DialogHeader>
      <Field label="名称" htmlFor="position-name" aside={position ? <CodeChip code={position.code} /> : null}>
        <Input id="position-name" autoFocus value={name} maxLength={64} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Field label="职级" htmlFor="position-level">
        <div className="flex items-center gap-2">
          <Button type="button" size="icon" variant="outline" aria-label="降低职级" disabled={level <= 0} onClick={() => setLevel(level - 1)}><Minus /></Button>
          <Input
            id="position-level" inputMode="numeric" className="w-20 text-center tabular-nums" value={String(level)}
            onChange={(e) => setLevel(Number(e.target.value.replace(/\D/g, "").slice(0, 3)))}
          />
          <Button type="button" size="icon" variant="outline" aria-label="提高职级" disabled={level >= 999} onClick={() => setLevel(level + 1)}><Plus /></Button>
        </div>
      </Field>
      <Field label="说明" htmlFor="position-desc">
        <Textarea id="position-desc" rows={3} maxLength={500} value={description} onChange={(e) => setDescription(e.target.value)} />
      </Field>
      <DialogFooter>
        <Button type="button" variant="ghost" onClick={onClose}>取消</Button>
        <Button type="submit" disabled={!name.trim() || pending}>
          {pending ? <Loader2 className="animate-spin" /> : null}
          {position ? "保存" : "新建"}
        </Button>
      </DialogFooter>
    </form>
  );
}
