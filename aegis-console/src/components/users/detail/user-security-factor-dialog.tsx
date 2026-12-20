"use client";

/**
 * 用户详情 › 安全：解除或重置安全要素的统一确认弹窗。
 *
 * 关闭两步验证、作废恢复码、删除 Passkey、解绑第三方登录、一次重置多项共用这一个弹窗：
 * 原因写进给用户的站内信；可同时下线全部会话；默认通知用户。
 * 账号没有密码时解除全部第三方登录需要「强制解除」；单个解绑被后端以 40094 拒绝时原地出现同一个勾选。
 */

import { useState } from "react";
import { Fingerprint, Link2, Loader2, ShieldCheck, Ticket, type LucideIcon } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { ApiError } from "@/lib/api-client";
import type { AdminAppUserSecurity } from "@/lib/api/types";
import { SECURITY_LAST_LOGIN_METHOD, type SecurityFactorKey, type SecurityFactorResult } from "@/lib/api/user-security";
import { useUserSecurityFactorMutation, type SecurityFactorAction } from "@/lib/user-security-hooks";
import { cn } from "@/lib/utils";
import { numberValue } from "./user-detail-shared";

const REASON_MAX = 200;

/** 弹窗要处理的对象：单项解除带上展示用的名称，重置由弹窗内勾选。 */
export type SecurityFactorTarget =
  | { kind: "totp" }
  | { kind: "recovery_codes" }
  | { kind: "passkey"; passkeyId: number; name: string }
  | { kind: "oauth_binding"; provider: string; name: string }
  | { kind: "reset" };

type FactorOption = { key: SecurityFactorKey; label: string; icon: LucideIcon; status: string; present: boolean };

function factorOptions(security?: AdminAppUserSecurity): FactorOption[] {
  const totpOn = Boolean(security?.twoFactor?.enabled);
  const codesLeft = numberValue(security?.recoveryCodes?.remaining);
  const passkeys = numberValue(security?.passkeys?.count);
  const bindings = numberValue(security?.oauth2Bindings);
  return [
    { key: "totp", label: "两步验证", icon: ShieldCheck, status: totpOn ? "已启用，恢复码一并作废" : "未启用", present: totpOn },
    {
      key: "recovery_codes",
      label: "恢复码",
      icon: Ticket,
      status: security?.recoveryCodes?.enabled ? `剩余 ${codesLeft} 个` : "未生成",
      present: Boolean(security?.recoveryCodes?.enabled)
    },
    { key: "passkeys", label: "全部 Passkey", icon: Fingerprint, status: passkeys > 0 ? `${passkeys} 个` : "无", present: passkeys > 0 },
    {
      key: "oauth_bindings",
      label: "全部第三方登录",
      icon: Link2,
      status: bindings > 0 ? security?.oauth2Providers?.join("、") || `${bindings} 个` : "无",
      present: bindings > 0
    }
  ];
}

/** 打开重置时默认勾上能证明身份的两项：两步验证与 Passkey。第三方登录影响登录方式，留给管理员自己选。 */
function defaultFactors(security?: AdminAppUserSecurity): SecurityFactorKey[] {
  return factorOptions(security)
    .filter((item) => item.present && (item.key === "totp" || item.key === "passkeys"))
    .map((item) => item.key);
}

function copyOf(target: SecurityFactorTarget, security?: AdminAppUserSecurity): { title: string; description: string; confirm: string } {
  switch (target.kind) {
    case "totp":
      return {
        title: "关闭两步验证？",
        description: "用户的身份验证器与全部恢复码立即失效，下次登录不再要求动态码。用户可在客户端重新绑定。",
        confirm: "关闭两步验证"
      };
    case "recovery_codes":
      return {
        title: "作废恢复码？",
        description: `作废剩余的 ${numberValue(security?.recoveryCodes?.remaining)} 个恢复码。两步验证保持开启，用户可凭动态码重新生成。`,
        confirm: "作废恢复码"
      };
    case "passkey":
      return {
        title: `删除 Passkey「${target.name}」？`,
        description: "用户无法再用这个通行密钥登录，需要在客户端重新注册。",
        confirm: "删除 Passkey"
      };
    case "oauth_binding":
      return {
        title: `解绑${target.name}？`,
        description: "用户无法再用该第三方账号登录，可在客户端重新绑定。",
        confirm: "解绑"
      };
    case "reset":
      return {
        title: "重置安全要素",
        description: "用于用户丢失设备、无法通过验证的情况。选中的要素立即清除，用户需要在客户端重新设置。",
        confirm: "确认重置"
      };
  }
}

function resultMessage(result: SecurityFactorResult): string {
  const parts: string[] = [];
  if (result.totpDisabled) parts.push("已关闭两步验证");
  if (result.recoveryCodesRevoked > 0) parts.push(`作废 ${result.recoveryCodesRevoked} 个恢复码`);
  if (result.passkeysRemoved > 0) parts.push(`删除 ${result.passkeysRemoved} 个 Passkey`);
  if (result.oauthUnbound.length) parts.push(`解绑 ${result.oauthUnbound.join("、")}`);
  if (!parts.length) parts.push("没有需要清除的项");
  if (result.sessionsRevoked) parts.push("已下线全部会话");
  if (result.notified) parts.push("已通知用户");
  return parts.join("，");
}

type Props = {
  appKey: string;
  userId: number;
  security?: AdminAppUserSecurity;
  target: SecurityFactorTarget | null;
  onOpenChange: (open: boolean) => void;
  /** 操作成功后调用（弹窗随即关闭），如关掉同一对象的详情侧栏 */
  onDone?: (target: SecurityFactorTarget) => void;
};

export function UserSecurityFactorDialog({ appKey, userId, security, target, onOpenChange, onDone }: Props) {
  return (
    <Dialog open={Boolean(target)} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        {/* 每次打开按目标重新挂载，表单回到初始值 */}
        {target ? (
          <FactorForm
            key={target.kind === "passkey" ? `passkey-${target.passkeyId}` : target.kind === "oauth_binding" ? `oauth-${target.provider}` : target.kind}
            appKey={appKey}
            userId={userId}
            security={security}
            target={target}
            onClose={() => onOpenChange(false)}
            onDone={onDone}
          />
        ) : null}
      </DialogContent>
    </Dialog>
  );
}

function FactorForm({
  appKey,
  userId,
  security,
  target,
  onClose,
  onDone
}: Omit<Props, "target" | "onOpenChange"> & { target: SecurityFactorTarget; onClose: () => void }) {
  const mutation = useUserSecurityFactorMutation(appKey, userId);
  const [reason, setReason] = useState("");
  const [revokeSessions, setRevokeSessions] = useState(false);
  const [notify, setNotify] = useState(true);
  const [force, setForce] = useState(false);
  const [forceRequired, setForceRequired] = useState(false);
  const [factors, setFactors] = useState<SecurityFactorKey[]>(() => defaultFactors(security));

  const copy = copyOf(target, security);
  const options = factorOptions(security);
  const forceNeeded = forceRequired || (target.kind === "reset" && factors.includes("oauth_bindings") && !security?.hasPassword);
  const disabled = mutation.isPending || (target.kind === "reset" && factors.length === 0) || (forceNeeded && !force);

  function toggleFactor(key: SecurityFactorKey, checked: boolean) {
    setFactors((prev) => (checked ? [...prev, key] : prev.filter((item) => item !== key)));
  }

  function actionOf(): SecurityFactorAction {
    switch (target.kind) {
      case "passkey":
        return { kind: "passkey", passkeyId: target.passkeyId };
      case "oauth_binding":
        return { kind: "oauth_binding", provider: target.provider };
      case "reset":
        return { kind: "reset", factors };
      default:
        return { kind: target.kind };
    }
  }

  async function handleSubmit() {
    try {
      const result = await mutation.mutateAsync({
        action: actionOf(),
        options: { reason: reason.trim() || undefined, revokeSessions, notify, force: forceNeeded ? force : undefined }
      });
      toast.success(resultMessage(result));
      onDone?.(target);
      onClose();
    } catch (err) {
      if (err instanceof ApiError && err.code === SECURITY_LAST_LOGIN_METHOD) {
        setForceRequired(true);
        toast.error(err.message);
        return;
      }
      toast.error(err instanceof ApiError ? err.message : "操作失败");
    }
  }

  return (
    <>
      <DialogHeader>
        <DialogTitle>{copy.title}</DialogTitle>
        <DialogDescription>{copy.description}</DialogDescription>
      </DialogHeader>
      <div className="flex flex-col gap-4">
        {target.kind === "reset" ? (
          <div className="grid gap-2">
            {options.map((item) => {
              const checked = factors.includes(item.key);
              return (
                <label
                  key={item.key}
                  className={cn(
                    "flex items-center gap-3 rounded-lg border px-3 py-2.5 text-sm transition-colors",
                    checked ? "border-destructive/40 bg-destructive/5" : "hover:bg-muted/50"
                  )}
                >
                  <Checkbox checked={checked} onCheckedChange={(value) => toggleFactor(item.key, value === true)} />
                  <item.icon className="size-4 shrink-0 text-muted-foreground" />
                  <span className="min-w-0 flex-1 font-medium">{item.label}</span>
                  <span className={cn("max-w-[45%] truncate text-xs", item.present ? "text-muted-foreground" : "text-muted-foreground/60")} title={item.status}>
                    {item.status}
                  </span>
                </label>
              );
            })}
          </div>
        ) : null}

        <div className="flex flex-col gap-1.5">
          <div className="flex items-baseline justify-between">
            <Label htmlFor="security-factor-reason" className="text-xs text-muted-foreground">
              原因（写进给用户的站内信）
            </Label>
            <span className="text-xs text-muted-foreground tabular-nums">
              {reason.length} / {REASON_MAX}
            </span>
          </div>
          <Textarea
            id="security-factor-reason"
            rows={2}
            maxLength={REASON_MAX}
            value={reason}
            onChange={(event) => setReason(event.target.value)}
            placeholder="例如：用户丢失手机，经人工核验身份后解除"
          />
        </div>

        <div className="grid gap-2.5">
          <label className="flex items-start gap-2.5 text-sm">
            <Checkbox checked={revokeSessions} onCheckedChange={(value) => setRevokeSessions(value === true)} className="mt-0.5" />
            <span className="flex flex-col">
              <span>同时下线全部会话</span>
              <span className="text-xs text-muted-foreground">所有设备需要重新登录</span>
            </span>
          </label>
          <label className="flex items-start gap-2.5 text-sm">
            <Checkbox checked={notify} onCheckedChange={(value) => setNotify(value === true)} className="mt-0.5" />
            <span className="flex flex-col">
              <span>通知用户</span>
              <span className="text-xs text-muted-foreground">发送站内信，写明调整了哪些项与原因</span>
            </span>
          </label>
        </div>

        {forceNeeded ? (
          <label className="flex items-start gap-2.5 rounded-lg border border-amber-500/30 bg-amber-500/5 p-3 text-sm">
            <Checkbox checked={force} onCheckedChange={(value) => setForce(value === true)} className="mt-0.5" />
            <span className="flex flex-col gap-0.5">
              <span className="font-medium">强制解除</span>
              <span className="text-xs text-muted-foreground">该账号没有设置密码，解除后用户将无法用第三方登录进入账号，需要先通过找回或重置密码恢复。</span>
            </span>
          </label>
        ) : null}
      </div>
      <DialogFooter>
        <Button variant="outline" onClick={onClose} disabled={mutation.isPending}>
          取消
        </Button>
        <Button variant="destructive" disabled={disabled} onClick={() => void handleSubmit()}>
          {mutation.isPending ? <Loader2 className="animate-spin" /> : null}
          {copy.confirm}
        </Button>
      </DialogFooter>
    </>
  );
}
