"use client";

import Link from "next/link";
import { Archive, ArrowUpRight, FolderTree, Gauge, MoreHorizontal, Pause, Play, Trash2 } from "lucide-react";

import { Button } from "@/components/ui/button";
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import type { Organization } from "@/lib/api/organization";
import { orgHref } from "../org-sections";
import type { OrgAction } from "./org-dialogs";

export function OrgRowMenu({ org, can, onAction, showOpen = true, className }: {
  org: Organization;
  can: (permission: string) => boolean;
  onAction: (action: OrgAction) => void;
  showOpen?: boolean;
  className?: string;
}) {
  const status = can("org:status:write");
  const move = can("org:suborg:write") && org.status !== "archived";
  const quota = can("org:quota");
  const remove = can("org:delete");
  if (!showOpen && !status && !move && !quota && !remove) return null;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button size="icon-sm" variant="ghost" aria-label={`${org.name} 的操作`} className={className}>
          <MoreHorizontal />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-40">
        {showOpen ? (
          <DropdownMenuItem asChild>
            <Link href={orgHref(org.id)}>
              <ArrowUpRight />
              打开
            </Link>
          </DropdownMenuItem>
        ) : null}
        {move ? (
          <DropdownMenuItem onSelect={() => onAction({ kind: "move", org })}>
            <FolderTree />
            调整上级
          </DropdownMenuItem>
        ) : null}
        {quota ? (
          <DropdownMenuItem onSelect={() => onAction({ kind: "quota", org })}>
            <Gauge />
            配额与有效期
          </DropdownMenuItem>
        ) : null}
        {status ? (
          <>
            {org.status !== "active" ? (
              <DropdownMenuItem onSelect={() => onAction({ kind: "status", status: "active", orgs: [org] })}>
                <Play />
                恢复
              </DropdownMenuItem>
            ) : (
              <DropdownMenuItem onSelect={() => onAction({ kind: "status", status: "suspended", orgs: [org] })}>
                <Pause />
                停用
              </DropdownMenuItem>
            )}
            {org.status !== "archived" ? (
              <DropdownMenuItem onSelect={() => onAction({ kind: "status", status: "archived", orgs: [org] })}>
                <Archive />
                归档
              </DropdownMenuItem>
            ) : null}
          </>
        ) : null}
        {remove ? (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem variant="destructive" onSelect={() => onAction({ kind: "delete", org })}>
              <Trash2 />
              删除
            </DropdownMenuItem>
          </>
        ) : null}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
