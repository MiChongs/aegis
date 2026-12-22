"use client";

import { Suspense } from "react";
import { Plus } from "lucide-react";
import { NuqsAdapter } from "nuqs/adapters/next/app";
import { AppPicker } from "@/components/access/pickers";
import { ReleaseAudiences } from "@/components/releases/release-audiences";
import { ReleaseBoard } from "@/components/releases/release-board";
import { ReleaseChannels } from "@/components/releases/release-channels";
import { ReleaseClients } from "@/components/releases/release-clients";
import { ReleaseEditor } from "@/components/releases/release-editor";
import { ReleaseHistory } from "@/components/releases/release-history";
import { Block, RELEASE_PERMISSIONS } from "@/components/releases/release-shared";
import { ReleaseSimulator } from "@/components/releases/release-simulator";
import { RELEASE_TABS, useReleaseState, type ReleaseState } from "@/components/releases/release-state";
import { ReleaseToolCatalog } from "@/components/releases/release-tool-catalog";
import { ReleaseWorkspace } from "@/components/releases/release-workspace";
import { Button } from "@/components/ui/button";
import { EmptyState, LoadingState } from "@/components/ui/data-state";
import { WidgetBoundary } from "@/components/ui/error-boundary";
import { SectionHeading } from "@/components/ui/section-heading";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useAdminAppsQuery } from "@/lib/admin-hooks";
import { useAppScopeStore } from "@/lib/app-scope-store";
import { useAppPermissionChecker } from "@/lib/permissions";

export default function ReleasesPage() {
  return (
    <Suspense fallback={<LoadingState title="正在加载发布中心" />}>
      <WidgetBoundary title="发布中心">
        <NuqsAdapter>
          <ReleaseCenter />
        </NuqsAdapter>
      </WidgetBoundary>
    </Suspense>
  );
}

function ReleaseCenter() {
  const [state, setState] = useReleaseState();
  const apps = useAdminAppsQuery();
  const lastAppKey = useAppScopeStore((store) => store.lastAppKey);
  const setLastAppKey = useAppScopeStore((store) => store.setLastAppKey);
  const list = apps.data ?? [];
  const app = list.find((item) => item.appKey === (state.app ?? lastAppKey)) ?? list[0];
  const can = useAppPermissionChecker(app?.id);

  if (apps.isPending) return <LoadingState title="正在加载发布中心" />;
  if (!app) {
    return (
      <div className="page-stack">
        <SectionHeading eyebrow="Releases" title="发布" />
        <EmptyState title="暂无应用" />
      </div>
    );
  }
  const appKey = app.appKey;

  if (state.edit) {
    const editId = state.edit === "new" ? null : Number(state.edit) || null;
    return (
      <ReleaseEditor
        key={`${appKey}:${state.edit}`}
        appKey={appKey}
        can={can}
        releaseId={editId}
        onClose={() => void setState({ edit: null })}
        onSaved={(release) => void setState({ edit: null, id: release.id })}
      />
    );
  }
  if (state.id) return <ReleaseWorkspace key={`${appKey}:${state.id}`} appKey={appKey} can={can} releaseId={state.id} state={state} setState={setState} />;

  const openRelease = (id: number) => void setState({ id });
  return (
    <div className="page-stack">
      <SectionHeading
        title="发布"
        action={
          <div className="flex flex-wrap items-center justify-end gap-2">
            <AppPicker
              className="w-40 sm:w-56"
              value={[app.id]}
              onChange={([id]) => {
                const next = list.find((item) => item.id === id);
                if (!next) return;
                setLastAppKey(next.appKey);
                void setState({ app: next.appKey, q: null, status: null, platform: null, channel: null, page: null });
              }}
            />
            {can(RELEASE_PERMISSIONS.write) ? (
              <Button onClick={() => void setState({ edit: "new" })}>
                <Plus className="size-4" />
                新建版本
              </Button>
            ) : null}
          </div>
        }
      />
      <Tabs value={state.tab} onValueChange={(tab) => void setState({ tab: tab as ReleaseState["tab"] })} className="gap-4">
        <div className="overflow-x-auto">
          <TabsList>
            {RELEASE_TABS.map((tab) => (
              <TabsTrigger key={tab.value} value={tab.value} className="px-3">
                {tab.label}
              </TabsTrigger>
            ))}
          </TabsList>
        </div>
        <TabsContent value="versions">
          <ReleaseBoard key={appKey} appKey={appKey} can={can} state={state} setState={setState} />
        </TabsContent>
        <TabsContent value="channels">
          <ReleaseChannels key={appKey} appKey={appKey} />
        </TabsContent>
        <TabsContent value="audiences">
          <ReleaseAudiences key={appKey} appKey={appKey} can={can} />
        </TabsContent>
        <TabsContent value="clients">
          <ReleaseClients key={appKey} appKey={appKey} />
        </TabsContent>
        <TabsContent value="simulate">
          <ReleaseSimulator key={appKey} appKey={appKey} />
        </TabsContent>
        <TabsContent value="history">
          <Block title="操作历史">
            <ReleaseHistory key={appKey} appKey={appKey} onOpen={openRelease} />
          </Block>
        </TabsContent>
        <TabsContent value="tools">
          <ReleaseToolCatalog key={appKey} appKey={appKey} />
        </TabsContent>
      </Tabs>
    </div>
  );
}
