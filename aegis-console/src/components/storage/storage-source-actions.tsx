"use client";

import { useState } from "react";
import { Ellipsis, FolderOpen, KeyRound, Pencil, RotateCcw, Stethoscope, Trash2, Unlink, Zap } from "lucide-react";
import { toast } from "sonner";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger
} from "@/components/ui/dropdown-menu";
import type { StorageConfigOverview, StorageProbeResult, StorageSource } from "@/lib/api/storage-center";
import {
  useClearStorageRedirectMutation,
  useDeleteStorageSourceMutation,
  useProbeStorageMutation,
  useResetStorageHealthMutation
} from "@/lib/storage-center-hooks";
import { useStorageScope } from "@/lib/storage-scope";
import { StorageCloudflareWizard } from "./storage-cloudflare-wizard";
import { attempt, errorText } from "./storage-kit";
import { StorageCORSDialog, StorageProbeDialog } from "./storage-source-dialogs";
import { StorageSourceSheet } from "./storage-source-sheet";

/**
 * 存储源的全部操作与它们的弹层。卡片、表格、空状态共用一份，
 * 弹层只在面板里挂一次。
 */
export function useSourceActions({ onBrowse }: { onBrowse?: (source: StorageSource) => void }) {
  const { can } = useStorageScope();
  const [editor, setEditor] = useState<{ source: StorageSource | null } | null>(null);
  const [deleting, setDeleting] = useState<StorageSource | null>(null);
  const [probing, setProbing] = useState<{ name: string; result: StorageProbeResult | null } | null>(null);
  const [cors, setCors] = useState<{ id: number; name: string } | null>(null);
  const [cloudflare, setCloudflare] = useState<{ existing: StorageSource | null } | null>(null);
  const remove = useDeleteStorageSourceMutation();
  const probe = useProbeStorageMutation();
  const reset = useResetStorageHealthMutation();
  const clearRedirect = useClearStorageRedirectMutation();

  async function runProbe(source: StorageSource) {
    setProbing({ name: source.config_name, result: null });
    try {
      const result = await probe.mutateAsync(source.id);
      // 检测期间关掉了弹窗就不再弹出来
      setProbing((current) => (current ? { name: source.config_name, result } : current));
    } catch (error) {
      setProbing(null);
      toast.error(errorText(error, "检测失败"));
    }
  }

  const menu = (item: StorageConfigOverview) => {
    const source = item.config;
    const cooling = item.state === "backoff" || item.state === "degraded";
    const writable = can("config.write");
    const probeable = can("config.probe");
    const browsable = Boolean(onBrowse) && can("file.read");
    if (!writable && !probeable && !browsable && !can("config.delete")) return null;
    return (
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="icon-xs" className="text-muted-foreground" aria-label={`${source.config_name} 的操作`}>
            <Ellipsis />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-40">
          {writable ? (
            <DropdownMenuItem onClick={() => setEditor({ source })}>
              <Pencil />
              编辑
            </DropdownMenuItem>
          ) : null}
          {browsable ? (
            <DropdownMenuItem onClick={() => onBrowse?.(source)}>
              <FolderOpen />
              查看文件
            </DropdownMenuItem>
          ) : null}
          {probeable ? (
            <DropdownMenuItem onClick={() => runProbe(source)}>
              <Stethoscope />
              深度检测
            </DropdownMenuItem>
          ) : null}
          {probeable && cooling ? (
            <DropdownMenuItem onClick={() => attempt(() => reset.mutateAsync(source.id), { success: "已恢复写入", failure: "操作失败" })}>
              <RotateCcw />
              恢复写入
            </DropdownMenuItem>
          ) : null}
          {writable && source.provider === "r2" ? (
            <DropdownMenuItem onClick={() => setCloudflare({ existing: source })}>
              <KeyRound />
              更新凭据
            </DropdownMenuItem>
          ) : null}
          {writable && item.capabilities.cors ? (
            <DropdownMenuItem onClick={() => setCors({ id: source.id, name: source.config_name })}>
              <Zap />
              配置 CORS
            </DropdownMenuItem>
          ) : null}
          {writable && source.redirect_config_id ? (
            <DropdownMenuItem
              onClick={() => attempt(() => clearRedirect.mutateAsync(source.id), { success: "已撤销读取转向", failure: "撤销失败" })}
            >
              <Unlink />
              撤销转向
            </DropdownMenuItem>
          ) : null}
          {can("config.delete") ? (
            <>
              <DropdownMenuSeparator />
              <DropdownMenuItem variant="destructive" onClick={() => setDeleting(source)}>
                <Trash2 />
                删除
              </DropdownMenuItem>
            </>
          ) : null}
        </DropdownMenuContent>
      </DropdownMenu>
    );
  };

  const dialogs = (
    <>
      <StorageSourceSheet
        open={Boolean(editor)}
        onOpenChange={(open) => !open && setEditor(null)}
        source={editor?.source ?? null}
        onSaved={(saved, created) => {
          if (created && can("config.probe")) void runProbe(saved);
        }}
      />
      <StorageProbeDialog
        name={probing?.name ?? ""}
        result={probing?.result ?? null}
        pending={Boolean(probing) && probe.isPending}
        onOpenChange={(open) => !open && setProbing(null)}
      />
      <StorageCloudflareWizard
        open={Boolean(cloudflare)}
        existing={cloudflare?.existing}
        onOpenChange={(open) => !open && setCloudflare(null)}
      />
      <StorageCORSDialog configId={cors?.id ?? null} name={cors?.name ?? ""} onOpenChange={(open) => !open && setCors(null)} />
      <AlertDialog open={Boolean(deleting)} onOpenChange={(open) => !open && setDeleting(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>删除 {deleting?.config_name}？已写入的对象将无法再读取。</AlertDialogTitle>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>取消</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              onClick={async () => {
                if (!deleting) return;
                await attempt(() => remove.mutateAsync(deleting.id), { success: "已删除", failure: "删除失败" });
                setDeleting(null);
              }}
            >
              删除
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );

  return {
    menu,
    dialogs,
    add: () => setEditor({ source: null }),
    edit: (source: StorageSource) => setEditor({ source }),
    connectCloudflare: () => setCloudflare({ existing: null })
  };
}
