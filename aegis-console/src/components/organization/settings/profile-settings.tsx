"use client";

import { useState } from "react";
import { toast } from "sonner";

import { useOrg } from "@/lib/org-context";
import { useUpdateOrganizationMutation } from "@/lib/org-hooks";
import { OrgProfileFields, profileFormOf, profilePayload, type ProfileForm } from "../lifecycle/org-profile-fields";
import { CodeChip, SectionCard, toastError } from "../org-kit-base";
import { SaveBar } from "./save-bar";

export function ProfileSettings() {
  const { org, orgId, can, writable } = useOrg();
  const save = useUpdateOrganizationMutation(orgId);
  const [draft, setDraft] = useState<ProfileForm | null>(null);
  const seed = profileFormOf(org);
  const form = draft ?? seed;
  const editable = writable && can("org:profile:write");
  const dirty = draft !== null && JSON.stringify(draft) !== JSON.stringify(seed);
  return (
    <SectionCard title="资料" actions={<CodeChip code={org.code} />}>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          if (!dirty || save.isPending) return;
          save.mutate(profilePayload(form), {
            onSuccess: () => {
              toast.success("已保存");
              setDraft(null);
            },
            onError: toastError,
          });
        }}
      >
        <OrgProfileFields value={form} onChange={setDraft} disabled={!editable} />
        <SaveBar dirty={dirty} pending={save.isPending} disabled={!form.name.trim()} onReset={() => setDraft(null)} />
      </form>
    </SectionCard>
  );
}
