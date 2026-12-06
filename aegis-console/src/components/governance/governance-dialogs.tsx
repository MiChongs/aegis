"use client";

import { useMemo, useState } from "react";
import { toast } from "sonner";
import { CalendarClock, Gavel, Loader2, Plus, ShieldAlert, Trash2 } from "lucide-react";
import { Segmented } from "@/components/traffic/traffic-kit";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import type {
  GovernanceAction,
  GovernanceAttachment,
  GovernanceCase,
  GovernanceCatalog,
  GovernanceCredit,
  GovernanceEvidenceKind,
  GovernanceNotice,
  GovernanceRestrictions,
  GovernanceSeverity,
  GovernanceState
} from "@/lib/api/platform-governance";
import { fromLocalInputValue, toLocalInputValue } from "@/lib/datetime";
import {
  useAddEvidenceMutation,
  useApplyGovernanceMutation,
  useBatchGovernanceMutation,
  useCloseCaseMutation,
  useCreateCaseMutation,
  useCreateNoticeMutation,
  useCreateScheduleMutation,
  useCreateStrikeMutation,
  useExtendNoticeMutation,
  useReviewNoticeMutation,
  useUpdateCaseMutation
} from "@/lib/platform-governance-hooks";
import { cn } from "@/lib/utils";
import {
  ACTION_LABEL,
  AttachmentList,
  AttachmentPicker,
  CAPABILITIES,
  CATEGORY_LABEL,
  EMPTY_RESTRICTIONS,
  NOTICE_ITEM_META,
  SEVERITY_META,
  STATE_META,
  StateBadge,
  errorText,
  formatSeconds
} from "./governance-kit";

/* ───────────────────────── 治理动作 ───────────────────────── */

export type GovernanceTargetApp = { appid: number; name: string; appKey?: string; state?: GovernanceState };

const TONE_BAR: Record<string, string> = {
  emerald: "bg-emerald-500",
  amber: "bg-amber-500",
  sky: "bg-sky-500",
  violet: "bg-violet-500",
  rose: "bg-rose-500",
  muted: "bg-muted-foreground",
  primary: "bg-primary"
};

const REASON_CHIPS = ["批量注册异常", "刷量与作弊", "接口滥用", "违规内容", "支付风险", "安全事件处置", "运营方申请下线"];

/**
 * 治理动作面板：立即执行、批量执行、预约执行同一套表单。
 *
 * 档位卡片按轻重排列、颜色与状态徽标一致；有危险权限要求的档位在没有权限时直接禁用，
 * 而不是让人点了才吃 403。有信用分时，建议档位卡片上加一个「建议」标记。
 */
export function GovernanceActionDialog({
  open,
  onOpenChange,
  targets,
  catalog,
  canDanger,
  credit,
  cases,
  defaultCaseId,
  defaultAction,
  allowSchedule = true
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  targets: GovernanceTargetApp[];
  catalog?: GovernanceCatalog;
  canDanger: boolean;
  credit?: GovernanceCredit;
  cases?: GovernanceCase[];
  defaultCaseId?: number;
  defaultAction?: GovernanceAction;
  allowSchedule?: boolean;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[92vh] overflow-y-auto sm:max-w-2xl">
        {open ? (
          <ActionForm
            targets={targets}
            catalog={catalog}
            canDanger={canDanger}
            credit={credit}
            cases={cases}
            defaultCaseId={defaultCaseId}
            defaultAction={defaultAction}
            allowSchedule={allowSchedule && targets.length === 1}
            onDone={() => onOpenChange(false)}
          />
        ) : null}
      </DialogContent>
    </Dialog>
  );
}

function ActionForm({
  targets,
  catalog,
  canDanger,
  credit,
  cases,
  defaultCaseId,
  defaultAction,
  allowSchedule,
  onDone
}: {
  targets: GovernanceTargetApp[];
  catalog?: GovernanceCatalog;
  canDanger: boolean;
  credit?: GovernanceCredit;
  cases?: GovernanceCase[];
  defaultCaseId?: number;
  defaultAction?: GovernanceAction;
  allowSchedule: boolean;
  onDone: () => void;
}) {
  const single = targets.length === 1 ? targets[0] : null;
  const states = catalog?.states ?? [];
  const durations = catalog?.durations ?? [];
  const initial = defaultAction ?? (credit?.recommendation ? states.find((s) => s.key === credit.recommendation)?.action : undefined) ?? "freeze";

  const [action, setAction] = useState<GovernanceAction>(initial);
  const [restrictions, setRestrictions] = useState<GovernanceRestrictions>({ ...EMPTY_RESTRICTIONS, blockRegister: true });
  const [durationSeconds, setDurationSeconds] = useState<number>(7 * 86400);
  const [customEnd, setCustomEnd] = useState("");
  const [reason, setReason] = useState("");
  const [note, setNote] = useState("");
  const [caseId, setCaseId] = useState<string>(defaultCaseId ? String(defaultCaseId) : "none");
  const [revokeSessions, setRevokeSessions] = useState(true);
  const [notifyAdmins, setNotifyAdmins] = useState(true);
  const [mode, setMode] = useState<"now" | "schedule">("now");
  const [executeAt, setExecuteAt] = useState(() => toLocalInputValue(new Date(Date.now() + 24 * 3_600_000)));

  const apply = useApplyGovernanceMutation();
  const batch = useBatchGovernanceMutation();
  const schedule = useCreateScheduleMutation();
  const pending = apply.isPending || batch.isPending || schedule.isPending;

  const meta = states.find((item) => item.action === action);
  const isRestore = action === "restore";
  const permanent = Boolean(meta?.permanent);
  const openCases = (cases ?? []).filter((item) => item.status !== "closed");

  const submit = async () => {
    const endAt = durationSeconds === -1 ? fromLocalInputValue(customEnd) : undefined;
    const payload = {
      action,
      reason: reason.trim(),
      note: note.trim() || undefined,
      restrictions: action === "restrict" ? restrictions : undefined,
      durationSeconds: isRestore || permanent || durationSeconds <= 0 ? undefined : durationSeconds,
      endAt: isRestore || permanent ? undefined : endAt,
      revokeSessions: isRestore ? false : revokeSessions,
      notifyAdmins,
      caseId: caseId !== "none" ? Number(caseId) : undefined
    };
    try {
      if (mode === "schedule" && single) {
        const at = fromLocalInputValue(executeAt);
        if (!at) {
          toast.error("请选择执行时间");
          return;
        }
        if (payload.endAt) {
          toast.error("预约的期限请选时长，从执行时刻起算");
          return;
        }
        await schedule.mutateAsync({ appKey: single.appKey || single.appid, executeAt: at, action: payload });
        toast.success(`已预约：${ACTION_LABEL[action]}`);
      } else if (single) {
        await apply.mutateAsync({ appKey: single.appKey || single.appid, payload });
        toast.success(`已对「${single.name}」执行${ACTION_LABEL[action]}`);
      } else {
        const result = await batch.mutateAsync({ ...payload, caseId: undefined, appids: targets.map((item) => item.appid) });
        if (result.failed > 0) {
          toast.warning(`成功 ${result.succeeded} 个，失败 ${result.failed} 个`, {
            description: result.items
              .filter((item) => !item.ok)
              .map((item) => `${item.appName || item.appid}：${item.error}`)
              .join("；")
          });
        } else {
          toast.success(`已对 ${result.succeeded} 个应用执行${ACTION_LABEL[action]}`);
        }
      }
      onDone();
    } catch (error) {
      toast.error(errorText(error, "治理动作执行失败"));
    }
  };

  return (
    <>
      <DialogHeader>
        <DialogTitle className="flex items-center gap-2">
          <Gavel className="size-4" />
          {single ? `治理「${single.name}」` : `批量治理 ${targets.length} 个应用`}
        </DialogTitle>
        <DialogDescription>平台强制执行，应用管理员无法撤销</DialogDescription>
      </DialogHeader>

      <div className="space-y-5">
        {allowSchedule ? (
          <Segmented
            value={mode}
            onChange={setMode}
            options={[
              { value: "now", label: "立即执行" },
              { value: "schedule", label: "预约执行" }
            ]}
          />
        ) : null}

        <div className="grid grid-cols-2 gap-2 sm:grid-cols-3">
          {states.map((item) => {
            const locked = item.requiresDanger && !canDanger;
            const selected = action === item.action;
            const recommended = credit?.recommendation === item.key;
            const m = STATE_META[item.key];
            return (
              <button
                key={item.key}
                type="button"
                disabled={locked}
                onClick={() => setAction(item.action)}
                className={cn(
                  "relative flex min-w-0 flex-col items-start gap-1.5 rounded-xl border p-3 text-left transition-colors",
                  "focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none disabled:cursor-not-allowed disabled:opacity-45",
                  selected ? "border-foreground/30 bg-muted/60 shadow-xs" : "border-border hover:bg-muted/40"
                )}
              >
                <span className="flex w-full items-center justify-between gap-1">
                  <StateBadge state={item.key} size="sm" />
                  {recommended ? <span className="text-[10px] font-medium text-primary">建议</span> : null}
                </span>
                <span className="line-clamp-2 text-[11px] leading-4 text-muted-foreground">{item.description}</span>
                <span className="flex items-center gap-1.5 text-[10px] text-muted-foreground">
                  {item.permanent ? <span>永久</span> : null}
                  {item.requiresDanger ? (
                    <span className="inline-flex items-center gap-0.5 text-rose-500">
                      <ShieldAlert className="size-3" />
                      危险权限
                    </span>
                  ) : null}
                </span>
                {selected ? <span className={cn("absolute inset-x-3 top-0 h-0.5 rounded-full", TONE_BAR[m.tone])} /> : null}
              </button>
            );
          })}
        </div>

        {action === "restrict" ? (
          <div className="space-y-2">
            <Label className="text-xs">停用的能力</Label>
            <div className="grid grid-cols-2 gap-1.5 sm:grid-cols-3">
              {(catalog?.capabilities ?? []).map((capability) => (
                <label
                  key={capability.key}
                  className={cn(
                    "flex cursor-pointer items-center gap-2 rounded-lg border px-2.5 py-2 text-xs transition-colors",
                    restrictions[capability.field] ? "border-rose-500/40 bg-rose-500/5" : "border-border hover:bg-muted/40"
                  )}
                >
                  <Checkbox
                    checked={restrictions[capability.field]}
                    onCheckedChange={(checked) => setRestrictions((prev) => ({ ...prev, [capability.field]: checked === true }))}
                  />
                  {capability.name}
                </label>
              ))}
            </div>
          </div>
        ) : meta && !isRestore ? (
          <div className="flex flex-wrap items-center gap-1.5 rounded-lg bg-muted/40 px-3 py-2 text-[11px] text-muted-foreground">
            停用
            {CAPABILITIES.filter((c) => meta.restrictions[c.field]).map((c) => (
              <span key={c.field} className="rounded border border-border/70 bg-background px-1.5 leading-5 text-foreground">
                {c.label}
              </span>
            ))}
          </div>
        ) : null}

        {!isRestore && !permanent ? (
          <div className="space-y-2">
            <Label className="text-xs">期限{mode === "schedule" ? "（从执行时刻起算）" : ""}</Label>
            <div className="flex flex-wrap items-center gap-2">
              <Segmented
                value={String(durationSeconds)}
                onChange={(value) => setDurationSeconds(Number(value))}
                options={[
                  ...durations.map((item) => ({ value: String(item.seconds), label: item.label })),
                  ...(mode === "now" ? [{ value: "-1", label: "指定时间" }] : [])
                ]}
              />
              {durationSeconds === -1 ? (
                <Input type="datetime-local" className="h-8 w-52 text-xs" value={customEnd} onChange={(event) => setCustomEnd(event.target.value)} />
              ) : null}
            </div>
          </div>
        ) : null}

        {mode === "schedule" ? (
          <div className="space-y-2">
            <Label className="text-xs">执行时间</Label>
            <div className="flex flex-wrap items-center gap-2">
              <Input type="datetime-local" className="h-8 w-52 text-xs" value={executeAt} onChange={(event) => setExecuteAt(event.target.value)} />
              {[
                { label: "1 小时后", ms: 3_600_000 },
                { label: "明天", ms: 24 * 3_600_000 },
                { label: "3 天后", ms: 3 * 24 * 3_600_000 },
                { label: "7 天后", ms: 7 * 24 * 3_600_000 }
              ].map((item) => (
                <Button
                  key={item.label}
                  type="button"
                  variant="ghost"
                  size="sm"
                  className="h-7 text-xs"
                  onClick={() => setExecuteAt(toLocalInputValue(new Date(Date.now() + item.ms)))}
                >
                  {item.label}
                </Button>
              ))}
            </div>
          </div>
        ) : null}

        <div className="space-y-2">
          <Label className="text-xs">
            理由{!isRestore ? <span className="ml-0.5 text-rose-500">*</span> : null}
            <span className="ml-1 font-normal text-muted-foreground">对被治理方可见</span>
          </Label>
          <Textarea rows={3} value={reason} onChange={(event) => setReason(event.target.value)} />
          <div className="flex flex-wrap gap-1">
            {REASON_CHIPS.map((chip) => (
              <button
                key={chip}
                type="button"
                className="rounded-full border border-border px-2 py-0.5 text-[11px] text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
                onClick={() => setReason((prev) => (prev.trim() ? `${prev.trim()}；${chip}` : chip))}
              >
                {chip}
              </button>
            ))}
          </div>
        </div>

        <div className="grid gap-3 sm:grid-cols-2">
          <div className="space-y-2">
            <Label className="text-xs">内部备注</Label>
            <Textarea rows={2} value={note} onChange={(event) => setNote(event.target.value)} />
          </div>
          {single ? (
            <div className="space-y-2">
              <Label className="text-xs">依据案件</Label>
              <Select value={caseId} onValueChange={setCaseId}>
                <SelectTrigger className="h-9 text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="none">不关联</SelectItem>
                  {openCases.map((item) => (
                    <SelectItem key={item.id} value={String(item.id)}>
                      #{item.id} {item.title}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          ) : null}
        </div>

        <div className="flex flex-wrap gap-x-6 gap-y-2">
          {!isRestore ? (
            <label className="flex items-center gap-2 text-xs">
              <Switch checked={revokeSessions} onCheckedChange={setRevokeSessions} />
              下线全部在线用户
            </label>
          ) : null}
          <label className="flex items-center gap-2 text-xs">
            <Switch checked={notifyAdmins} onCheckedChange={setNotifyAdmins} />
            通知应用管理员
          </label>
        </div>
      </div>

      <DialogFooter>
        <Button variant="outline" onClick={onDone} disabled={pending}>
          取消
        </Button>
        <Button onClick={submit} disabled={pending || (!isRestore && reason.trim().length < 4)}>
          {pending ? <Loader2 className="size-4 animate-spin" /> : mode === "schedule" ? <CalendarClock className="size-4" /> : null}
          {mode === "schedule" ? `预约${ACTION_LABEL[action]}` : `确认${ACTION_LABEL[action]}`}
        </Button>
      </DialogFooter>
    </>
  );
}

/* ───────────────────────── 立案 / 编辑案件 ───────────────────────── */

export function CaseDialog({
  open,
  onOpenChange,
  appKey,
  initial,
  onCreated
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  appKey?: string;
  initial?: GovernanceCase;
  onCreated?: (item: GovernanceCase) => void;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-xl">
        {open ? <CaseForm appKey={appKey} initial={initial} onCreated={onCreated} onDone={() => onOpenChange(false)} /> : null}
      </DialogContent>
    </Dialog>
  );
}

function CaseForm({ appKey, initial, onCreated, onDone }: { appKey?: string; initial?: GovernanceCase; onCreated?: (item: GovernanceCase) => void; onDone: () => void }) {
  const [title, setTitle] = useState(initial?.title ?? "");
  const [category, setCategory] = useState(initial?.category ?? "policy");
  const [severity, setSeverity] = useState<GovernanceSeverity>(initial?.severity ?? "medium");
  const [summary, setSummary] = useState(initial?.summary ?? "");
  const [publicSummary, setPublicSummary] = useState(initial?.publicSummary ?? "");
  const [assignToMe, setAssignToMe] = useState(true);
  const create = useCreateCaseMutation();
  const update = useUpdateCaseMutation();
  const pending = create.isPending || update.isPending;

  const submit = async () => {
    const payload = { title, category, severity, summary, publicSummary, assignToMe };
    try {
      if (initial) {
        await update.mutateAsync({ caseId: initial.id, payload });
        toast.success("案件已保存");
      } else if (appKey) {
        const created = await create.mutateAsync({ appKey, payload });
        toast.success(`已立案 #${created.id}`);
        onCreated?.(created);
      }
      onDone();
    } catch (error) {
      toast.error(errorText(error, "保存案件失败"));
    }
  };

  return (
    <>
      <DialogHeader>
        <DialogTitle>{initial ? `编辑案件 #${initial.id}` : "立案"}</DialogTitle>
      </DialogHeader>
      <div className="space-y-4">
        <div className="space-y-2">
          <Label className="text-xs">标题</Label>
          <Input value={title} onChange={(event) => setTitle(event.target.value)} />
        </div>
        <div className="grid gap-3 sm:grid-cols-2">
          <div className="space-y-2">
            <Label className="text-xs">违规类别</Label>
            <Select value={category} onValueChange={setCategory}>
              <SelectTrigger className="h-9 text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {Object.entries(CATEGORY_LABEL).map(([key, label]) => (
                  <SelectItem key={key} value={key}>
                    {label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-2">
            <Label className="text-xs">严重度</Label>
            <Segmented
              value={severity}
              onChange={setSeverity}
              options={(Object.keys(SEVERITY_META) as GovernanceSeverity[]).map((key) => ({ value: key, label: SEVERITY_META[key].label }))}
            />
          </div>
        </div>
        <div className="space-y-2">
          <Label className="text-xs">内部案情</Label>
          <Textarea rows={4} value={summary} onChange={(event) => setSummary(event.target.value)} />
        </div>
        <div className="space-y-2">
          <Label className="text-xs">
            对外说明<span className="ml-1 font-normal text-muted-foreground">应用侧可见</span>
          </Label>
          <Textarea rows={2} value={publicSummary} onChange={(event) => setPublicSummary(event.target.value)} />
        </div>
        {!initial ? (
          <label className="flex items-center gap-2 text-xs">
            <Switch checked={assignToMe} onCheckedChange={setAssignToMe} />
            由我承办
          </label>
        ) : null}
      </div>
      <DialogFooter>
        <Button variant="outline" onClick={onDone} disabled={pending}>
          取消
        </Button>
        <Button onClick={submit} disabled={pending || title.trim().length < 2}>
          {pending ? <Loader2 className="size-4 animate-spin" /> : null}
          {initial ? "保存" : "立案"}
        </Button>
      </DialogFooter>
    </>
  );
}

/* ───────────────────────── 下发整改通知 ───────────────────────── */

export function NoticeDialog({
  open,
  onOpenChange,
  appKey,
  cases,
  defaultCaseId,
  capabilities
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  appKey: string;
  cases?: GovernanceCase[];
  defaultCaseId?: number;
  capabilities?: GovernanceCatalog["capabilities"];
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[92vh] overflow-y-auto sm:max-w-2xl">
        {open ? (
          <NoticeForm appKey={appKey} cases={cases} defaultCaseId={defaultCaseId} capabilities={capabilities} onDone={() => onOpenChange(false)} />
        ) : null}
      </DialogContent>
    </Dialog>
  );
}

function NoticeForm({
  appKey,
  cases,
  defaultCaseId,
  capabilities,
  onDone
}: {
  appKey: string;
  cases?: GovernanceCase[];
  defaultCaseId?: number;
  capabilities?: GovernanceCatalog["capabilities"];
  onDone: () => void;
}) {
  const [caseId, setCaseId] = useState(defaultCaseId ? String(defaultCaseId) : "none");
  const [title, setTitle] = useState("");
  const [content, setContent] = useState("");
  const [items, setItems] = useState<string[]>([""]);
  const [days, setDays] = useState("7");
  const [escalation, setEscalation] = useState<"none" | "restrict" | "freeze" | "suspend">("freeze");
  const [escalationDuration, setEscalationDuration] = useState("604800");
  const [escRestrictions, setEscRestrictions] = useState<GovernanceRestrictions>({ ...EMPTY_RESTRICTIONS, blockRegister: true });
  const [notifyAdmins, setNotifyAdmins] = useState(true);
  const create = useCreateNoticeMutation();
  const openCases = (cases ?? []).filter((item) => item.status !== "closed");

  const submit = async () => {
    try {
      await create.mutateAsync({
        appKey,
        payload: {
          caseId: caseId !== "none" ? Number(caseId) : undefined,
          title,
          content,
          items: items.map((item) => item.trim()).filter(Boolean),
          deadlineDays: Number(days),
          escalation:
            escalation === "none"
              ? undefined
              : {
                  action: escalation,
                  durationSeconds: Number(escalationDuration) || undefined,
                  restrictions: escalation === "restrict" ? escRestrictions : undefined
                },
          notifyAdmins
        }
      });
      toast.success("整改通知已下发");
      onDone();
    } catch (error) {
      toast.error(errorText(error, "下发整改通知失败"));
    }
  };

  return (
    <>
      <DialogHeader>
        <DialogTitle>下发整改通知</DialogTitle>
      </DialogHeader>
      <div className="space-y-4">
        <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_12rem]">
          <div className="space-y-2">
            <Label className="text-xs">标题</Label>
            <Input value={title} onChange={(event) => setTitle(event.target.value)} />
          </div>
          <div className="space-y-2">
            <Label className="text-xs">依据案件</Label>
            <Select value={caseId} onValueChange={setCaseId}>
              <SelectTrigger className="h-9 text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="none">不关联</SelectItem>
                {openCases.map((item) => (
                  <SelectItem key={item.id} value={String(item.id)}>
                    #{item.id} {item.title}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        </div>
        <div className="space-y-2">
          <Label className="text-xs">说明</Label>
          <Textarea rows={2} value={content} onChange={(event) => setContent(event.target.value)} />
        </div>
        <div className="space-y-2">
          <Label className="text-xs">整改要求</Label>
          <div className="space-y-1.5">
            {items.map((item, index) => (
              <div key={index} className="flex items-center gap-2">
                <span className="w-5 shrink-0 text-right text-[11px] text-muted-foreground tabular-nums">{index + 1}</span>
                <Input
                  className="h-8 text-xs"
                  value={item}
                  onChange={(event) => setItems((prev) => prev.map((v, i) => (i === index ? event.target.value : v)))}
                />
                <Button
                  type="button"
                  size="icon"
                  variant="ghost"
                  className="size-8 shrink-0"
                  aria-label="删除这一条"
                  disabled={items.length <= 1}
                  onClick={() => setItems((prev) => prev.filter((_, i) => i !== index))}
                >
                  <Trash2 className="size-3.5" />
                </Button>
              </div>
            ))}
          </div>
          <Button type="button" variant="ghost" size="sm" className="h-7 gap-1 text-xs" onClick={() => setItems((prev) => [...prev, ""])}>
            <Plus className="size-3.5" />
            添加一条
          </Button>
        </div>
        <div className="space-y-2">
          <Label className="text-xs">整改期限</Label>
          <Segmented
            value={days}
            onChange={setDays}
            options={["1", "3", "7", "14", "30"].map((value) => ({ value, label: `${value} 天` }))}
          />
        </div>
        <div className="space-y-2 rounded-xl border border-border/70 p-3">
          <Label className="text-xs">逾期未整改</Label>
          <Segmented
            value={escalation}
            onChange={setEscalation}
            options={[
              { value: "none", label: "只标记逾期" },
              { value: "restrict", label: "部分受限" },
              { value: "freeze", label: "冻结" },
              { value: "suspend", label: "停运" }
            ]}
          />
          {escalation === "restrict" ? (
            <div className="grid grid-cols-2 gap-1.5 sm:grid-cols-3">
              {(capabilities ?? []).map((capability) => (
                <label key={capability.key} className="flex items-center gap-2 rounded-lg border px-2 py-1.5 text-xs">
                  <Checkbox
                    checked={escRestrictions[capability.field]}
                    onCheckedChange={(checked) => setEscRestrictions((prev) => ({ ...prev, [capability.field]: checked === true }))}
                  />
                  {capability.name}
                </label>
              ))}
            </div>
          ) : null}
          {escalation !== "none" ? (
            <Segmented
              value={escalationDuration}
              onChange={setEscalationDuration}
              options={[86400, 3 * 86400, 7 * 86400, 30 * 86400, 0].map((s) => ({ value: String(s), label: formatSeconds(s) }))}
            />
          ) : null}
        </div>
        <label className="flex items-center gap-2 text-xs">
          <Switch checked={notifyAdmins} onCheckedChange={setNotifyAdmins} />
          通知应用管理员
        </label>
      </div>
      <DialogFooter>
        <Button variant="outline" onClick={onDone} disabled={create.isPending}>
          取消
        </Button>
        <Button onClick={submit} disabled={create.isPending || title.trim().length < 2 || items.every((item) => !item.trim())}>
          {create.isPending ? <Loader2 className="size-4 animate-spin" /> : null}
          下发
        </Button>
      </DialogFooter>
    </>
  );
}

/* ───────────────────────── 整改验收 ───────────────────────── */

export function NoticeReviewDialog({ notice, onOpenChange }: { notice: GovernanceNotice | null; onOpenChange: (open: boolean) => void }) {
  return (
    <Dialog open={Boolean(notice)} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[92vh] overflow-y-auto sm:max-w-2xl">
        {notice ? <NoticeReviewForm notice={notice} onDone={() => onOpenChange(false)} /> : null}
      </DialogContent>
    </Dialog>
  );
}

function NoticeReviewForm({ notice, onDone }: { notice: GovernanceNotice; onDone: () => void }) {
  const reviewable = notice.items.filter((item) => item.status === "submitted");
  const [decisions, setDecisions] = useState<Record<number, { decision: "accepted" | "rejected"; note: string }>>(() =>
    Object.fromEntries(reviewable.map((item) => [item.id, { decision: "accepted" as const, note: "" }]))
  );
  const review = useReviewNoticeMutation();

  const submit = async () => {
    try {
      await review.mutateAsync({
        noticeId: notice.id,
        items: reviewable.map((item) => ({ id: item.id, decision: decisions[item.id].decision, note: decisions[item.id].note }))
      });
      toast.success("验收结果已提交");
      onDone();
    } catch (error) {
      toast.error(errorText(error, "验收失败"));
    }
  };

  return (
    <>
      <DialogHeader>
        <DialogTitle>验收整改：{notice.title}</DialogTitle>
      </DialogHeader>
      <ol className="space-y-3">
        {notice.items.map((item) => {
          const state = decisions[item.id];
          const meta = NOTICE_ITEM_META[item.status];
          return (
            <li key={item.id} className="space-y-2 rounded-xl border border-border/70 p-3">
              <div className="flex items-start justify-between gap-3">
                <p className="text-sm font-medium">
                  <span className="mr-1.5 text-muted-foreground tabular-nums">{item.seq}.</span>
                  {item.requirement}
                </p>
                <span className="shrink-0 text-[11px] text-muted-foreground">{meta.label}</span>
              </div>
              {item.response ? <p className="rounded-lg bg-muted/40 px-3 py-2 text-xs whitespace-pre-wrap">{item.response}</p> : null}
              <AttachmentList items={item.attachments} />
              {state ? (
                <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
                  <Segmented
                    value={state.decision}
                    onChange={(decision) => setDecisions((prev) => ({ ...prev, [item.id]: { ...prev[item.id], decision } }))}
                    options={[
                      { value: "accepted", label: "通过" },
                      { value: "rejected", label: "退回" }
                    ]}
                  />
                  <Input
                    className="h-8 flex-1 text-xs"
                    placeholder={state.decision === "rejected" ? "退回原因" : "验收意见"}
                    value={state.note}
                    onChange={(event) => setDecisions((prev) => ({ ...prev, [item.id]: { ...prev[item.id], note: event.target.value } }))}
                  />
                </div>
              ) : item.reviewNote ? (
                <p className="text-[11px] text-muted-foreground">验收意见：{item.reviewNote}</p>
              ) : null}
            </li>
          );
        })}
      </ol>
      <DialogFooter>
        <Button variant="outline" onClick={onDone} disabled={review.isPending}>
          取消
        </Button>
        <Button
          onClick={submit}
          disabled={
            review.isPending ||
            reviewable.length === 0 ||
            reviewable.some((item) => decisions[item.id]?.decision === "rejected" && decisions[item.id].note.trim().length < 2)
          }
        >
          {review.isPending ? <Loader2 className="size-4 animate-spin" /> : null}
          提交验收
        </Button>
      </DialogFooter>
    </>
  );
}

export function NoticeExtendDialog({ notice, onOpenChange }: { notice: GovernanceNotice | null; onOpenChange: (open: boolean) => void }) {
  const [days, setDays] = useState("3");
  const extend = useExtendNoticeMutation();
  const submit = async () => {
    if (!notice) return;
    const base = Math.max(Date.now(), new Date(notice.deadlineAt).getTime());
    try {
      await extend.mutateAsync({ noticeId: notice.id, deadlineAt: new Date(base + Number(days) * 86_400_000).toISOString() });
      toast.success("已延期");
      onOpenChange(false);
    } catch (error) {
      toast.error(errorText(error, "延期失败"));
    }
  };
  return (
    <Dialog open={Boolean(notice)} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>整改延期</DialogTitle>
        </DialogHeader>
        <Segmented value={days} onChange={setDays} options={["1", "3", "7", "14"].map((value) => ({ value, label: `延 ${value} 天` }))} />
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            取消
          </Button>
          <Button onClick={submit} disabled={extend.isPending}>
            {extend.isPending ? <Loader2 className="size-4 animate-spin" /> : null}
            延期
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/* ───────────────────────── 记分 ───────────────────────── */

export function StrikeDialog({
  open,
  onOpenChange,
  appKey,
  cases,
  points
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  appKey: string;
  cases?: GovernanceCase[];
  points?: Record<GovernanceSeverity, number>;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        {open ? <StrikeForm appKey={appKey} cases={cases} points={points} onDone={() => onOpenChange(false)} /> : null}
      </DialogContent>
    </Dialog>
  );
}

function StrikeForm({
  appKey,
  cases,
  points,
  onDone
}: {
  appKey: string;
  cases?: GovernanceCase[];
  points?: Record<GovernanceSeverity, number>;
  onDone: () => void;
}) {
  const presets = points ?? { low: 5, medium: 10, high: 20, critical: 40 };
  const [severity, setSeverity] = useState<GovernanceSeverity>("medium");
  const [value, setValue] = useState(String(presets.medium));
  const [category, setCategory] = useState("policy");
  const [reason, setReason] = useState("");
  const [caseId, setCaseId] = useState("none");
  const create = useCreateStrikeMutation();

  const submit = async () => {
    try {
      await create.mutateAsync({
        appKey,
        payload: { points: Number(value), severity, category, reason, caseId: caseId !== "none" ? Number(caseId) : undefined }
      });
      toast.success("已记分");
      onDone();
    } catch (error) {
      toast.error(errorText(error, "记分失败"));
    }
  };

  return (
    <>
      <DialogHeader>
        <DialogTitle>记违规分</DialogTitle>
      </DialogHeader>
      <div className="space-y-4">
        <div className="space-y-2">
          <Label className="text-xs">严重度</Label>
          <Segmented
            value={severity}
            onChange={(next) => {
              setSeverity(next);
              setValue(String(presets[next]));
            }}
            options={(Object.keys(SEVERITY_META) as GovernanceSeverity[]).map((key) => ({
              value: key,
              label: `${SEVERITY_META[key].label} ${presets[key]}`
            }))}
          />
        </div>
        <div className="grid gap-3 sm:grid-cols-[8rem_minmax(0,1fr)]">
          <div className="space-y-2">
            <Label className="text-xs">分值</Label>
            <Input type="number" min={1} max={100} value={value} onChange={(event) => setValue(event.target.value)} />
          </div>
          <div className="space-y-2">
            <Label className="text-xs">违规类别</Label>
            <Select value={category} onValueChange={setCategory}>
              <SelectTrigger className="h-9 text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {Object.entries(CATEGORY_LABEL).map(([key, label]) => (
                  <SelectItem key={key} value={key}>
                    {label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        </div>
        <div className="space-y-2">
          <Label className="text-xs">理由</Label>
          <Textarea rows={3} value={reason} onChange={(event) => setReason(event.target.value)} />
        </div>
        {(cases ?? []).length > 0 ? (
          <div className="space-y-2">
            <Label className="text-xs">依据案件</Label>
            <Select value={caseId} onValueChange={setCaseId}>
              <SelectTrigger className="h-9 text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="none">不关联</SelectItem>
                {(cases ?? []).map((item) => (
                  <SelectItem key={item.id} value={String(item.id)}>
                    #{item.id} {item.title}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        ) : null}
      </div>
      <DialogFooter>
        <Button variant="outline" onClick={onDone} disabled={create.isPending}>
          取消
        </Button>
        <Button onClick={submit} disabled={create.isPending || reason.trim().length < 4 || !(Number(value) > 0)}>
          {create.isPending ? <Loader2 className="size-4 animate-spin" /> : null}
          记分
        </Button>
      </DialogFooter>
    </>
  );
}

/* ───────────────────────── 结案 ───────────────────────── */

export function CloseCaseDialog({
  item,
  suggestedPoints,
  onOpenChange
}: {
  item: GovernanceCase | null;
  suggestedPoints: number;
  onOpenChange: (open: boolean) => void;
}) {
  return (
    <Dialog open={Boolean(item)} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        {item ? <CloseCaseForm item={item} suggestedPoints={suggestedPoints} onDone={() => onOpenChange(false)} /> : null}
      </DialogContent>
    </Dialog>
  );
}

function CloseCaseForm({ item, suggestedPoints, onDone }: { item: GovernanceCase; suggestedPoints: number; onDone: () => void }) {
  const [outcome, setOutcome] = useState<"violated" | "rectified" | "dismissed">(item.status === "enforced" ? "violated" : "rectified");
  const [note, setNote] = useState("");
  const [points, setPoints] = useState(String(suggestedPoints));
  const close = useCloseCaseMutation();
  const strike = outcome === "dismissed" ? 0 : outcome === "violated" ? Number(points) || 0 : 0;

  const submit = async () => {
    try {
      const result = await close.mutateAsync({ caseId: item.id, outcome, note, strikePoints: strike });
      toast.success(result.strike ? `已结案，记 ${result.strike.points} 分` : "已结案");
      onDone();
    } catch (error) {
      toast.error(errorText(error, "结案失败"));
    }
  };

  return (
    <>
      <DialogHeader>
        <DialogTitle>结案 #{item.id}</DialogTitle>
      </DialogHeader>
      <div className="space-y-4">
        <Segmented
          value={outcome}
          onChange={setOutcome}
          options={[
            { value: "violated", label: "违规成立" },
            { value: "rectified", label: "整改完成" },
            { value: "dismissed", label: "不成立" }
          ]}
        />
        {outcome === "violated" ? (
          <div className="space-y-2">
            <Label className="text-xs">记分</Label>
            <Input type="number" min={0} max={100} className="w-32" value={points} onChange={(event) => setPoints(event.target.value)} />
          </div>
        ) : null}
        <div className="space-y-2">
          <Label className="text-xs">结案说明</Label>
          <Textarea rows={3} value={note} onChange={(event) => setNote(event.target.value)} />
        </div>
      </div>
      <DialogFooter>
        <Button variant="outline" onClick={onDone} disabled={close.isPending}>
          取消
        </Button>
        <Button onClick={submit} disabled={close.isPending || note.trim().length < 4}>
          {close.isPending ? <Loader2 className="size-4 animate-spin" /> : null}
          结案
        </Button>
      </DialogFooter>
    </>
  );
}

/* ───────────────────────── 证据 ───────────────────────── */

export function EvidenceDialog({ caseId, open, onOpenChange }: { caseId: number; open: boolean; onOpenChange: (open: boolean) => void }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">{open ? <EvidenceForm caseId={caseId} onDone={() => onOpenChange(false)} /> : null}</DialogContent>
    </Dialog>
  );
}

function EvidenceForm({ caseId, onDone }: { caseId: number; onDone: () => void }) {
  const [kind, setKind] = useState<GovernanceEvidenceKind>("text");
  const [title, setTitle] = useState("");
  const [content, setContent] = useState("");
  const [url, setUrl] = useState("");
  const [files, setFiles] = useState<GovernanceAttachment[]>([]);
  const [visibleToApp, setVisibleToApp] = useState(false);
  const add = useAddEvidenceMutation();

  const valid = useMemo(() => {
    if (kind === "text") return content.trim().length > 0;
    if (kind === "link") return /^https?:\/\//.test(url.trim());
    if (kind === "file") return files.length === 1;
    return true;
  }, [kind, content, url, files]);

  const submit = async () => {
    try {
      await add.mutateAsync({
        caseId,
        payload: { kind, title, content, url: kind === "link" ? url : undefined, attachment: kind === "file" ? files[0] : undefined, visibleToApp }
      });
      toast.success("证据已添加");
      onDone();
    } catch (error) {
      toast.error(errorText(error, "添加证据失败"));
    }
  };

  return (
    <>
      <DialogHeader>
        <DialogTitle>添加证据</DialogTitle>
      </DialogHeader>
      <div className="space-y-4">
        <Segmented
          value={kind}
          onChange={setKind}
          options={[
            { value: "text", label: "文字" },
            { value: "link", label: "链接" },
            { value: "file", label: "附件" },
            { value: "metrics", label: "指标快照" }
          ]}
        />
        <div className="space-y-2">
          <Label className="text-xs">标题</Label>
          <Input value={title} onChange={(event) => setTitle(event.target.value)} />
        </div>
        {kind === "link" ? (
          <div className="space-y-2">
            <Label className="text-xs">链接</Label>
            <Input value={url} placeholder="https://" onChange={(event) => setUrl(event.target.value)} />
          </div>
        ) : null}
        {kind === "file" ? <AttachmentPicker value={files} onChange={setFiles} scope={{ kind: "platform" }} max={1} /> : null}
        {kind !== "metrics" ? (
          <div className="space-y-2">
            <Label className="text-xs">{kind === "text" ? "内容" : "说明"}</Label>
            <Textarea rows={kind === "text" ? 5 : 2} value={content} onChange={(event) => setContent(event.target.value)} />
          </div>
        ) : null}
        <label className="flex items-center gap-2 text-xs">
          <Switch checked={visibleToApp} onCheckedChange={setVisibleToApp} />
          应用侧可见
        </label>
      </div>
      <DialogFooter>
        <Button variant="outline" onClick={onDone} disabled={add.isPending}>
          取消
        </Button>
        <Button onClick={submit} disabled={add.isPending || !valid}>
          {add.isPending ? <Loader2 className="size-4 animate-spin" /> : null}
          添加
        </Button>
      </DialogFooter>
    </>
  );
}

/* ───────────────────────── 带理由的确认 ───────────────────────── */

/** 需要一句理由的确认（撤销记分、取消计划、撤销通知、重新打开案件、强制下线）。 */
export function ReasonDialog({
  open,
  title,
  description,
  confirmLabel,
  minLength = 0,
  destructive,
  pending,
  onOpenChange,
  onConfirm
}: {
  open: boolean;
  title: string;
  description?: string;
  confirmLabel: string;
  minLength?: number;
  destructive?: boolean;
  pending?: boolean;
  onOpenChange: (open: boolean) => void;
  onConfirm: (reason: string) => void | Promise<void>;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        {open ? (
          <ReasonForm
            title={title}
            description={description}
            confirmLabel={confirmLabel}
            minLength={minLength}
            destructive={destructive}
            pending={pending}
            onCancel={() => onOpenChange(false)}
            onConfirm={onConfirm}
          />
        ) : null}
      </DialogContent>
    </Dialog>
  );
}

function ReasonForm({
  title,
  description,
  confirmLabel,
  minLength,
  destructive,
  pending,
  onCancel,
  onConfirm
}: {
  title: string;
  description?: string;
  confirmLabel: string;
  minLength: number;
  destructive?: boolean;
  pending?: boolean;
  onCancel: () => void;
  onConfirm: (reason: string) => void | Promise<void>;
}) {
  const [reason, setReason] = useState("");
  return (
    <>
      <DialogHeader>
        <DialogTitle>{title}</DialogTitle>
        {description ? <DialogDescription>{description}</DialogDescription> : null}
      </DialogHeader>
      <Textarea rows={3} value={reason} placeholder={minLength > 0 ? "理由" : "理由（选填）"} onChange={(event) => setReason(event.target.value)} />
      <DialogFooter>
        <Button variant="outline" onClick={onCancel} disabled={pending}>
          取消
        </Button>
        <Button variant={destructive ? "destructive" : "default"} disabled={pending || reason.trim().length < minLength} onClick={() => void onConfirm(reason.trim())}>
          {pending ? <Loader2 className="size-4 animate-spin" /> : null}
          {confirmLabel}
        </Button>
      </DialogFooter>
    </>
  );
}
