"use client";

import { useState } from "react";
import { usePathname, useRouter } from "next/navigation";
import { ChevronsUpDown, LayoutGrid, Loader2 } from "lucide-react";

import { CommandDialog, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/ui/command";
import { useOrg } from "@/lib/org-context";
import { useOrganizationsQuery } from "@/lib/org-hooks";
import { useDebouncedValue } from "@/lib/use-debounced-value";
import { OrgLogo, OrgStatusBadge, RoleBadge } from "./org-kit-base";
import { ORG_SECTIONS, orgHref } from "./org-sections";

/** 当前分区；切换组织时停留在同一分区 */
export function useOrgSectionKey() {
  const key = usePathname().split("/")[3];
  return ORG_SECTIONS.find((s) => s.key === key)?.key ?? "overview";
}

export function OrgSwitcher() {
  const { org } = useOrg();
  const router = useRouter();
  const section = useOrgSectionKey();
  const [open, setOpen] = useState(false);
  const [keyword, setKeyword] = useState("");
  const search = useDebouncedValue(keyword.trim(), 200);
  const { data, isFetching } = useOrganizationsQuery({ keyword: search || undefined, page: 1, limit: 30 }, { enabled: open });
  const items = data?.items ?? [];

  const go = (href: string) => {
    setOpen(false);
    setKeyword("");
    router.push(href);
  };

  return (
    <>
      <button
        type="button"
        aria-haspopup="dialog"
        aria-label={`${org.name}，切换组织`}
        onClick={() => setOpen(true)}
        className="group -mx-1.5 flex min-w-0 items-center gap-1.5 rounded-lg px-1.5 text-left outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring/50"
      >
        <span className="truncate text-lg font-semibold tracking-tight sm:text-xl">{org.name}</span>
        <ChevronsUpDown className="size-4 shrink-0 text-muted-foreground group-hover:text-foreground" />
      </button>
      <CommandDialog open={open} onOpenChange={setOpen} title="切换组织" description="搜索组织" shouldFilter={false} className="top-[20%] translate-y-0 sm:max-w-xl">
        <CommandInput value={keyword} onValueChange={setKeyword} placeholder="搜索组织" />
        <CommandList className="max-h-[min(60dvh,24rem)]">
          <CommandEmpty>
            {isFetching ? <Loader2 className="mx-auto size-4 animate-spin text-muted-foreground" /> : "暂无结果"}
          </CommandEmpty>
          <CommandGroup>
            {items.map((item) => (
              <CommandItem key={item.id} value={item.id} onSelect={() => go(orgHref(item.id, section))}>
                <OrgLogo name={item.name} logoURL={item.logoURL} size="sm" />
                <span className="grid min-w-0 flex-1">
                  <span className="truncate font-medium">{item.name}</span>
                  <span className="truncate font-mono text-xs text-muted-foreground">
                    {[item.parentName, item.code].filter(Boolean).join(" / ")}
                  </span>
                </span>
                {item.effectiveStatus !== "active" ? <OrgStatusBadge status={item.effectiveStatus} /> : null}
                {item.viewerRole ? <RoleBadge role={item.viewerRole} /> : null}
                {item.id === org.id ? <span className="text-xs text-muted-foreground">当前</span> : null}
              </CommandItem>
            ))}
          </CommandGroup>
          {search ? null : (
            <CommandGroup className="border-t">
              <CommandItem value="__all__" onSelect={() => go("/organization")}>
                <LayoutGrid />
                全部组织
              </CommandItem>
            </CommandGroup>
          )}
        </CommandList>
      </CommandDialog>
    </>
  );
}
