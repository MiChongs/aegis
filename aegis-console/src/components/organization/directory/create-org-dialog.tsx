"use client";

import { useId, useState, type ReactNode } from "react";
import { useRouter } from "next/navigation";
import { Check, Copy, FileText, ListTree, Loader2, type LucideIcon } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import type { CreateOrgPayload } from "@/lib/api/organization";
import { useCreateOrganizationMutation } from "@/lib/org-hooks";
import { cn } from "@/lib/utils";
import { useOrgListAccess } from "../lifecycle/org-access";
import { OrgPicker } from "../lifecycle/org-picker";
import { EMPTY_PROFILE, OrgProfileFields, profilePayload, type ProfileForm } from "../lifecycle/org-profile-fields";
import { EMPTY_QUOTA, QuotaFields, quotaPayload } from "../lifecycle/quota-fields";
import { toastError } from "../org-kit-base";
import { PlatformAdminPicker } from "../org-pickers";
import { orgHref } from "../org-sections";
import { outlineDuplicates, parseOutline } from "../org-tree";
import { OutlineEditor } from "../outline-editor";
import { Field, useOrgMeta } from "../section-kit";

type Start = "blank" | "outline" | "copy";
type CopyFlags = { departments: boolean; positions: boolean; roles: boolean; approvalChains: boolean };

const STARTS: { value: Start; label: string; icon: LucideIcon }[] = [
  { value: "blank", label: "空白", icon: FileText },
  { value: "outline", label: "录入部门", icon: ListTree },
  { value: "copy", label: "复制组织", icon: Copy },
];

const COPY_ITEMS: { key: keyof CopyFlags; label: string }[] = [
  { key: "departments", label: "部门" },
  { key: "positions", label: "岗位" },
  { key: "roles", label: "角色" },
  { key: "approvalChains", label: "审批流程" },
];

export function CreateOrgDialog({ parentId: initialParent = "", onClose }: { parentId?: string; onClose: () => void }) {
  const router = useRouter();
  const formId = useId();
  const { options } = useOrgMeta();
  const { summary, canPlatform } = useOrgListAccess();
  const create = useCreateOrganizationMutation();

  const [step, setStep] = useState(0);
  const [profile, setProfile] = useState<ProfileForm>(EMPTY_PROFILE);
  const [parentId, setParentId] = useState(initialParent);
  const [start, setStart] = useState<Start>("blank");
  const [outline, setOutline] = useState("");
  const [copyId, setCopyId] = useState("");
  const [copyFlags, setCopyFlags] = useState<CopyFlags>({ departments: true, positions: true, roles: true, approvalChains: true });
  const [owner, setOwner] = useState<number[]>([]);
  const [quota, setQuota] = useState(EMPTY_QUOTA);

  const canOwner = canPlatform("org:transfer");
  const canQuota = canPlatform("org:quota");
  const steps = ["资料", "起始架构", ...(canOwner || canQuota ? ["所有者与配额"] : [])];
  const last = step === steps.length - 1;
  const departments = parseOutline(outline);

  const profileReady = profile.name.trim() !== "" && Boolean(parentId || summary?.canCreateRoot);
  const startReady =
    start === "blank" ||
    (start === "outline" ? departments.length > 0 && outlineDuplicates(departments).length === 0 : copyId !== "" && Object.values(copyFlags).some(Boolean));
  const ready = step === 0 ? profileReady : step === 1 ? startReady : true;

  const submit = () => {
    const payload: CreateOrgPayload = {
      ...profilePayload(profile),
      kind: profile.kind || options("orgKinds")[0]?.value,
      parentId: parentId || undefined,
      ...(start === "outline" ? { departments } : {}),
      ...(start === "copy" ? { copyFrom: { orgId: copyId, ...copyFlags } } : {}),
      ...(canOwner && owner[0] ? { ownerAdminId: owner[0] } : {}),
    };
    // 没填就不提交，交给服务端的默认值
    if (canQuota && Object.values(quota).some(Boolean)) {
      const { expiresAt, ...limits } = quotaPayload(quota);
      Object.assign(payload, { quota: limits, expiresAt });
    }
    create.mutate(payload, {
      onSuccess: (org) => {
        toast.success("组织已创建");
        onClose();
        router.push(orgHref(org.id, start === "blank" ? "overview" : "structure"));
      },
      onError: toastError,
    });
  };

  return (
    <Dialog open onOpenChange={(open) => !open && !create.isPending && onClose()}>
      <DialogContent aria-describedby={undefined} className="flex max-h-[min(90dvh,48rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-3xl">
        <header className="grid gap-4 border-b px-6 pt-5 pb-4">
          <DialogTitle className="text-base">新建组织</DialogTitle>
          <ol className="flex items-center gap-2 overflow-x-auto text-sm">
            {steps.map((title, i) => (
              <li key={title} aria-current={i === step ? "step" : undefined} className="flex shrink-0 items-center gap-2">
                {i > 0 ? <span aria-hidden className={cn("h-px w-6 sm:w-10", i <= step ? "bg-foreground" : "bg-border")} /> : null}
                <button
                  type="button"
                  disabled={i >= step || create.isPending}
                  onClick={() => setStep(i)}
                  className={cn("flex items-center gap-2 rounded-md outline-none focus-visible:ring-2 focus-visible:ring-ring/50", i > step && "text-muted-foreground")}
                >
                  <span
                    className={cn(
                      "grid size-6 place-items-center rounded-full border text-xs font-medium tabular-nums",
                      i <= step && "border-foreground bg-foreground text-background",
                    )}
                  >
                    {i < step ? <Check className="size-3.5" /> : i + 1}
                  </span>
                  <span className={cn(i === step && "font-medium")}>{title}</span>
                </button>
              </li>
            ))}
          </ol>
        </header>

        <form
          id={formId}
          className="min-h-0 flex-1 overflow-y-auto px-6 py-5"
          onSubmit={(e) => {
            e.preventDefault();
            if (!ready || create.isPending) return;
            if (last) submit();
            else setStep(step + 1);
          }}
        >
          {step === 0 ? (
            <div className="grid gap-4">
              <OrgProfileFields value={profile} onChange={setProfile} autoFocus />
              <Field label="上级组织">
                <OrgPicker value={parentId} onChange={setParentId} placeholder={summary?.canCreateRoot ? "顶级组织" : "选择组织"} />
              </Field>
            </div>
          ) : null}

          {step === 1 ? (
            <div className="grid gap-5">
              <RadioGroup value={start} onValueChange={(v) => setStart(v as Start)} aria-label="起始架构" className="grid gap-3 sm:grid-cols-3">
                {STARTS.map(({ value, label, icon: Icon }) => (
                  <label
                    key={value}
                    className="flex cursor-pointer items-center gap-3 rounded-xl border p-3 text-sm font-medium transition-colors hover:bg-accent has-[[data-state=checked]]:border-foreground"
                  >
                    <span className="grid size-9 place-items-center rounded-lg bg-muted text-muted-foreground">
                      <Icon className="size-4" />
                    </span>
                    <span className="flex-1">{label}</span>
                    <RadioGroupItem value={value} />
                  </label>
                ))}
              </RadioGroup>
              {start === "outline" ? <OutlineEditor value={outline} onChange={setOutline} /> : null}
              {start === "copy" ? (
                <div className="grid gap-4">
                  <Field label="来源组织">
                    <OrgPicker value={copyId} onChange={setCopyId} />
                  </Field>
                  <FlagGroup label="复制内容">
                    {COPY_ITEMS.map(({ key, label }) => (
                      <label key={key} className="flex cursor-pointer items-center gap-2 rounded-lg border px-3 py-2 text-sm has-[[data-state=checked]]:border-foreground/40">
                        <Checkbox checked={copyFlags[key]} onCheckedChange={(on) => setCopyFlags({ ...copyFlags, [key]: on === true })} />
                        {label}
                      </label>
                    ))}
                  </FlagGroup>
                </div>
              ) : null}
            </div>
          ) : null}

          {step === 2 ? (
            <div className="grid gap-4">
              {canOwner ? (
                <Field label="所有者">
                  <PlatformAdminPicker value={owner} onChange={setOwner} placeholder="我自己" />
                </Field>
              ) : null}
              {canQuota ? <QuotaFields value={quota} onChange={setQuota} /> : null}
            </div>
          ) : null}
        </form>

        <footer className="flex items-center justify-between gap-2 border-t px-6 py-4">
          <Button type="button" variant="ghost" disabled={create.isPending} onClick={onClose}>取消</Button>
          <div className="flex gap-2">
            {step > 0 ? (
              <Button type="button" variant="outline" disabled={create.isPending} onClick={() => setStep(step - 1)}>上一步</Button>
            ) : null}
            <Button type="submit" form={formId} disabled={!ready || create.isPending}>
              {create.isPending ? <Loader2 className="animate-spin" /> : null}
              {last ? "创建" : "下一步"}
            </Button>
          </div>
        </footer>
      </DialogContent>
    </Dialog>
  );
}

function FlagGroup({ label, children }: { label: string; children: ReactNode }) {
  return (
    <fieldset className="grid gap-1.5">
      <legend className="mb-1.5 text-xs text-muted-foreground">{label}</legend>
      <div className="flex flex-wrap gap-2">{children}</div>
    </fieldset>
  );
}
