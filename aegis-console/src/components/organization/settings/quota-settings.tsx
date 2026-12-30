"use client";

import { useState } from "react";
import { toast } from "sonner";

import { useOrg } from "@/lib/org-context";
import { useOrgQuotaMutation } from "@/lib/org-hooks";
import { QuotaFields, quotaFormOf, quotaPayload, type QuotaForm } from "../lifecycle/quota-fields";
import { SectionCard, toastError } from "../org-kit-base";
import { SaveBar } from "./save-bar";

export function QuotaSettings() {
  const { org } = useOrg();
  const save = useOrgQuotaMutation();
  const [draft, setDraft] = useState<QuotaForm | null>(null);
  const seed = quotaFormOf(org);
  const form = draft ?? seed;
  const dirty = draft !== null && JSON.stringify(draft) !== JSON.stringify(seed);
  return (
    <SectionCard title="配额与有效期">
      <form
        onSubmit={(e) => {
          e.preventDefault();
          if (!dirty || save.isPending) return;
          save.mutate({ orgId: org.id, ...quotaPayload(form) }, {
            onSuccess: () => {
              toast.success("已保存");
              setDraft(null);
            },
            onError: toastError,
          });
        }}
      >
        <QuotaFields
          value={form}
          onChange={setDraft}
          usage={{ memberLimit: org.stats.memberCount, deptLimit: org.stats.deptCount, appLimit: org.stats.appCount }}
        />
        <SaveBar dirty={dirty} pending={save.isPending} onReset={() => setDraft(null)} />
      </form>
    </SectionCard>
  );
}
