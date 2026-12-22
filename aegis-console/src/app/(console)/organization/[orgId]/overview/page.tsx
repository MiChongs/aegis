import { OrgOverviewView } from "@/components/organization/overview/org-overview";
import { SectionPage } from "@/components/organization/section-kit";

export default function OrganizationOverviewPage() {
  return (
    <SectionPage title="概览">
      <OrgOverviewView />
    </SectionPage>
  );
}
