import { redirect } from "next/navigation";

import { orgHref } from "@/components/organization/org-sections";

export default async function OrganizationIndexPage({ params }: { params: Promise<{ orgId: string }> }) {
  redirect(orgHref((await params).orgId));
}
