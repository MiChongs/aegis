import { redirect } from "next/navigation";

import { OrgDirectory } from "@/components/organization/directory/org-directory";
import { legacyOrgHref } from "@/components/organization/org-sections";
import { SectionPage } from "@/components/organization/section-kit";

type Props = { searchParams: Promise<Record<string, string | string[] | undefined>> };

const first = (value: string | string[] | undefined) => (Array.isArray(value) ? value[0] : value) ?? null;

/** 组织目录。旧书签的 `?org=` 与 `?tab=` 在这里换成新地址 */
export default async function OrganizationPage({ searchParams }: Props) {
  const params = await searchParams;
  const org = first(params.org);
  const tab = first(params.tab);
  if (org) redirect(legacyOrgHref(org, tab));
  if (tab === "invitations" || tab === "approvals") redirect(`/organization/inbox?tab=${tab}`);
  return (
    <SectionPage title="组织">
      <OrgDirectory />
    </SectionPage>
  );
}
