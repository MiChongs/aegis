"use client";

import { useId } from "react";

import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import type { Organization } from "@/lib/api/organization";
import { OrgLogo } from "../org-kit-base";
import { Field, useOrgMeta } from "../section-kit";

export type ProfileForm = {
  name: string;
  kind: string;
  description: string;
  logoURL: string;
  industry: string;
  region: string;
  contactName: string;
  contactEmail: string;
  contactPhone: string;
};

export const EMPTY_PROFILE: ProfileForm = {
  name: "", kind: "", description: "", logoURL: "", industry: "", region: "", contactName: "", contactEmail: "", contactPhone: "",
};

export function profileFormOf(org: Organization): ProfileForm {
  return {
    name: org.name,
    kind: org.kind,
    description: org.description,
    logoURL: org.logoURL,
    industry: org.industry,
    region: org.region,
    contactName: org.contact.name,
    contactEmail: org.contact.email,
    contactPhone: org.contact.phone,
  };
}

export function profilePayload(form: ProfileForm) {
  return {
    name: form.name.trim(),
    kind: form.kind || undefined,
    description: form.description.trim(),
    logoURL: form.logoURL.trim(),
    industry: form.industry.trim(),
    region: form.region.trim(),
    contact: { name: form.contactName.trim(), email: form.contactEmail.trim(), phone: form.contactPhone.trim() },
  };
}

/** 新建向导与设置页共用的资料表单 */
export function OrgProfileFields({ value, onChange, disabled, autoFocus }: {
  value: ProfileForm;
  onChange: (value: ProfileForm) => void;
  disabled?: boolean;
  autoFocus?: boolean;
}) {
  const id = useId();
  const { options } = useOrgMeta();
  const kinds = options("orgKinds");
  const text = (key: keyof ProfileForm, label: string, props?: React.ComponentProps<"input">) => (
    <Field label={label} htmlFor={`${id}-${key}`}>
      <Input id={`${id}-${key}`} maxLength={100} {...props} value={value[key]} onChange={(e) => onChange({ ...value, [key]: e.target.value })} />
    </Field>
  );
  return (
    <fieldset disabled={disabled} className="grid min-w-0 gap-4">
      <div className="flex items-end gap-4">
        <OrgLogo name={value.name || "组"} logoURL={value.logoURL.trim()} size="lg" />
        <div className="min-w-0 flex-1">{text("name", "名称", { required: true, autoFocus })}</div>
      </div>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label="类型" htmlFor={`${id}-kind`}>
          <Select value={value.kind || kinds[0]?.value || ""} onValueChange={(kind) => onChange({ ...value, kind })} disabled={disabled}>
            <SelectTrigger id={`${id}-kind`} className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {kinds.map((k) => <SelectItem key={k.value} value={k.value}>{k.label}</SelectItem>)}
            </SelectContent>
          </Select>
        </Field>
        {text("logoURL", "Logo 地址", { type: "url", maxLength: 500, placeholder: "https://" })}
        {text("industry", "行业")}
        {text("region", "地区")}
      </div>
      <Field label="简介" htmlFor={`${id}-description`}>
        <Textarea
          id={`${id}-description`}
          rows={3}
          maxLength={500}
          value={value.description}
          onChange={(e) => onChange({ ...value, description: e.target.value })}
        />
      </Field>
      <div className="grid gap-4 sm:grid-cols-3">
        {text("contactName", "联系人")}
        {text("contactEmail", "联系邮箱", { type: "email" })}
        {text("contactPhone", "联系电话", { type: "tel" })}
      </div>
    </fieldset>
  );
}
