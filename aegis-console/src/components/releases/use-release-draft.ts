"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { toast } from "sonner";
import { ApiError } from "@/lib/api-client";
import type {
  Release,
  ReleaseAssetMeta,
  ReleaseNotesFormat,
  ReleaseRolloutPlan,
  ReleaseRule,
  ReleaseSavePayload,
  ReleaseTargeting,
  ReleaseUpdateType,
  ReleaseVisibility
} from "@/lib/api/types";
import { useAuthStore } from "@/lib/auth-store";
import { inspectPackage, releasePackageInfo, type PackageInfo } from "@/lib/package-inspector/inspect";
import { hashBlob } from "@/lib/package-inspector/sha256";
import { useToolCatalogQuery } from "@/lib/release-hooks";
import { inspectReleaseAssetUrl, toPackageInfo } from "@/lib/release-inspect";
import { UPLOAD_MAX_BYTES, isUploadAborted, uploadReleaseAsset } from "@/lib/release-upload";
import { computeAssetIssues, isAssetBusy, type AssetItem } from "./release-assets";
import { RELEASE_NOTES_MAX } from "./release-notes-editor";
import { emptyPlan, planError } from "./release-rollout";
import { emptyRule, pruneRule, ruleError } from "./release-rule-builder";
import { COMMON_ABIS } from "./release-shared";
import { toToolChangeRows, toToolChanges, validateToolChangeRows, type ToolChangeRow } from "./release-tool-changes";

/**
 * 版本草稿：表单、安装包处理与提交前校验。界面在 release-editor.tsx。
 *
 * 安装包在浏览器里解析并算 SHA-256，直传对象存储（不支持时分片经服务器）；外部地址由服务端读取。
 * 解析结果自动填进空着的字段，手动改过的字段不再被后续安装包覆盖。
 */

export type ReleaseForm = {
  version: string;
  versionCode: string;
  title: string;
  notesFormat: ReleaseNotesFormat;
  notes: string;
  notesMarkdown: string;
  toolChanges: ToolChangeRow[];
  platform: string;
  minOsVersion: string;
  updateType: ReleaseUpdateType;
  minSupportedCode: string;
  channelId: string;
  visibility: ReleaseVisibility;
  rolloutBps: number;
  plan: ReleaseRolloutPlan;
  audienceIds: number[];
  excludeAudienceIds: number[];
  brands: string[];
  minOsName: string;
  maxOsName: string;
  rule: ReleaseRule;
  testerUserIds: number[];
  testerDeviceIds: string[];
  excludeUserIds: number[];
  excludeDeviceIds: string[];
  regions: string[];
  locales: string[];
  deviceModels: string[];
  abis: string[];
  minOsApi: string;
  maxOsApi: string;
  minSourceCode: string;
  maxSourceCode: string;
};

/** 自动填写过的字段 → 来源文件名；用户手动改过的字段会从这里移除 */
export type AutoMap = Partial<Record<keyof ReleaseForm, string>>;

export type ReleaseFormErrors = Partial<Record<keyof ReleaseForm | "assets", string>>;

let rowSeq = 0;
const nextKey = () => `asset-${++rowSeq}`;

function toForm(item?: Release | null): ReleaseForm {
  const t = item?.targeting ?? {};
  return {
    version: item?.version ?? "",
    versionCode: item?.versionCode ? String(item.versionCode) : "",
    title: item?.title ?? "",
    // 新版本默认用 Markdown 写；已有版本沿用它保存时的格式
    notesFormat: item ? (item.notesFormat ?? "html") : "markdown",
    notes: item?.notes ?? "",
    notesMarkdown: item?.notesMarkdown ?? "",
    toolChanges: toToolChangeRows(item?.toolChanges),
    platform: item?.platform ?? "android",
    minOsVersion: item?.minOsVersion ?? "",
    updateType: item?.updateType ?? "optional",
    minSupportedCode: item?.minSupportedCode ? String(item.minSupportedCode) : "",
    channelId: item?.channel?.id ? String(item.channel.id) : "none",
    visibility: item?.visibility ?? "public",
    rolloutBps: item?.rolloutBps ?? 10_000,
    plan: item?.rolloutPlan ?? emptyPlan(),
    audienceIds: t.audienceIds ?? [],
    excludeAudienceIds: t.excludeAudienceIds ?? [],
    brands: t.brands ?? [],
    minOsName: t.minOsVersionName ?? "",
    maxOsName: t.maxOsVersionName ?? "",
    rule: t.rule ?? emptyRule(),
    testerUserIds: t.testerUserIds ?? [],
    testerDeviceIds: t.testerDeviceIds ?? [],
    excludeUserIds: t.excludeUserIds ?? [],
    excludeDeviceIds: t.excludeDeviceIds ?? [],
    regions: t.regions ?? [],
    locales: t.locales ?? [],
    deviceModels: t.deviceModels ?? [],
    abis: t.abis ?? [],
    minOsApi: t.minOsVersion ? String(t.minOsVersion) : "",
    maxOsApi: t.maxOsVersion ? String(t.maxOsVersion) : "",
    minSourceCode: t.minSourceVersionCode ? String(t.minSourceVersionCode) : "",
    maxSourceCode: t.maxSourceVersionCode ? String(t.maxSourceVersionCode) : ""
  };
}

function toAssetRows(item?: Release | null): AssetItem[] {
  return (item?.assets ?? []).map((asset) => ({
    key: nextKey(),
    id: asset.id || undefined,
    abi: asset.abi,
    label: asset.label ?? "",
    url: asset.url ?? asset.downloadUrl,
    fileSize: asset.fileSize,
    sha256: asset.sha256 ?? "",
    downloadUrl: asset.downloadUrl,
    meta: asset.meta ?? undefined,
    fileName: asset.meta?.fileName,
    phase: "done",
    progress: 1,
    external: !(asset.url ?? "").startsWith("storage://")
  }));
}

const toInt = (value: string) => {
  const n = Number(value.trim());
  return Number.isFinite(n) && n > 0 ? Math.trunc(n) : 0;
};

/** 与保存相关的部分，用于判断有没有未保存的改动 */
function snapshot(form: ReleaseForm, assets: AssetItem[]) {
  // 工具变更行的 key 每次生成都不同，只比内容
  const tools = form.toolChanges.map((row) => [row.toolId, row.type, row.notesText]);
  return JSON.stringify({ form: { ...form, toolChanges: tools }, assets: assets.map((a) => [a.id, a.abi, a.label, a.url, a.fileSize, a.sha256]) });
}

export type ReleaseFormField = keyof ReleaseForm | "assets";

export function targetingOf(form: ReleaseForm): ReleaseTargeting {
  return {
    testerUserIds: form.testerUserIds,
    testerDeviceIds: form.testerDeviceIds,
    excludeUserIds: form.excludeUserIds,
    excludeDeviceIds: form.excludeDeviceIds,
    regions: form.regions.map((v) => v.toUpperCase()),
    locales: form.locales,
    deviceModels: form.deviceModels,
    abis: form.abis,
    brands: form.brands,
    minOsVersion: toInt(form.minOsApi),
    maxOsVersion: toInt(form.maxOsApi),
    minOsVersionName: form.minOsName.trim(),
    maxOsVersionName: form.maxOsName.trim(),
    minSourceVersionCode: toInt(form.minSourceCode),
    maxSourceVersionCode: toInt(form.maxSourceCode),
    audienceIds: form.audienceIds,
    excludeAudienceIds: form.excludeAudienceIds,
    rule: pruneRule(form.rule)
  };
}

/** 安装包自述，发布检查据此核对版本与签名 */
function assetMeta(row: AssetItem): ReleaseAssetMeta | undefined {
  const info = row.info;
  if (!info) return row.meta;
  return {
    kind: info.kind,
    fileName: info.fileName,
    appName: info.appName,
    packageName: info.packageName,
    versionName: info.versionName,
    versionCode: info.versionCode,
    minSdk: info.minSdk,
    targetSdk: info.targetSdk,
    minOsLabel: info.minOsLabel,
    nativeAbis: info.nativeAbis,
    signerSha256: info.signer?.sha256
  };
}

export function useReleaseDraft(appKey: string, item?: Release | null) {
  const token = useAuthStore((s) => s.accessToken);
  const [state, setState] = useState<{ form: ReleaseForm; auto: AutoMap }>(() => ({ form: toForm(item), auto: {} }));
  const { form, auto } = state;
  const [assets, setAssets] = useState<AssetItem[]>(() => toAssetRows(item));
  const [errors, setErrors] = useState<ReleaseFormErrors>({});
  const assetsRef = useRef(assets);
  // 空串为应用默认存储；上传流程是异步的，取开始上传那一刻的选择
  const [storageName, setStorageName] = useState("");
  const storageNameRef = useRef(storageName);
  const [initial] = useState(() => snapshot(toForm(item), toAssetRows(item)));

  useEffect(() => {
    assetsRef.current = assets;
  }, [assets]);

  useEffect(() => {
    storageNameRef.current = storageName;
  }, [storageName]);

  // 卸载时中止所有上传、释放图标占用的 object URL
  useEffect(
    () => () => {
      for (const row of assetsRef.current) {
        row.abort?.abort();
        releasePackageInfo(row.info);
      }
    },
    []
  );

  const toolCatalog = useToolCatalogQuery(appKey);
  const busyRows = assets.filter(isAssetBusy);
  const failedRows = assets.filter((a) => a.phase === "error");
  const dirty = snapshot(form, assets) !== initial;
  const versionCode = toInt(form.versionCode);
  const issues = useMemo(() => computeAssetIssues(assets, versionCode), [assets, versionCode]);

  const patch = <K extends keyof ReleaseForm>(key: K, value: ReleaseForm[K]) => {
    setState((s) => {
      const nextAuto = { ...s.auto };
      delete nextAuto[key];
      return { form: { ...s.form, [key]: value }, auto: nextAuto };
    });
    setErrors((e) => ({ ...e, [key]: undefined }));
  };

  const updateAsset = useCallback((key: string, changes: Partial<AssetItem>) => {
    setAssets((rows) => rows.map((row) => (row.key === key ? { ...row, ...changes } : row)));
  }, []);

  /** 上传流程的收尾：卡片在上传途中改用了外部地址时不再写回上传结果 */
  const finishUpload = useCallback((key: string, changes: Partial<AssetItem>) => {
    setAssets((rows) => rows.map((row) => (row.key === key && !row.external ? { ...row, ...changes } : row)));
  }, []);

  /** 用安装包信息填写空着的、或此前同样是自动填写的字段 */
  const autofill = useCallback((info: PackageInfo) => {
    setState((s) => {
      const form = { ...s.form };
      const auto = { ...s.auto };
      const fill = (key: keyof ReleaseForm, value?: string) => {
        if (!value) return;
        const current = String(form[key] ?? "");
        if (current && !auto[key]) return;
        (form as Record<string, unknown>)[key] = value;
        auto[key] = info.fileName;
      };
      fill("version", info.versionName);
      fill("versionCode", info.versionCode ? String(info.versionCode) : undefined);
      if (info.kind !== "unknown") fill("platform", info.platform);
      fill("minOsVersion", info.minOsLabel);
      return { form, auto };
    });
    setErrors((e) => ({ ...e, version: undefined, versionCode: undefined, assets: undefined }));
  }, []);

  const processFile = useCallback(
    async (key: string, file: File) => {
      const abort = new AbortController();
      updateAsset(key, { phase: "parsing", progress: 0, error: undefined, note: undefined, abort });
      let info: PackageInfo | undefined;
      try {
        info = await inspectPackage(file);
      } catch (error) {
        updateAsset(key, { note: error instanceof Error ? error.message : "无法解析" });
      }
      if (info) {
        const parsed = info;
        updateAsset(key, { info: parsed, abi: parsed.abi });
        autofill(parsed);
        // 同类型的旧包（已上传完成、不在处理中）由新文件替换
        const replaced = assetsRef.current.find((row) => row.key !== key && row.abi === parsed.abi && row.phase === "done");
        if (replaced) {
          setAssets((rows) => rows.filter((row) => row.key !== replaced.key));
          releasePackageInfo(replaced.info);
          toast.info(`已用 ${file.name} 替换原有的 ${parsed.abi} 安装包`);
        }
      }
      try {
        updateAsset(key, { phase: "hashing", progress: 0 });
        const sha256 = await hashBlob(file, (done, total) => updateAsset(key, { progress: done / total }), abort.signal);
        updateAsset(key, { sha256, phase: "uploading", progress: 0 });
        if (!token) throw new Error("登录状态已失效，请重新登录");
        const outcome = await uploadReleaseAsset(file, {
          token,
          appKey,
          sha256,
          contentType: file.name.toLowerCase().endsWith(".apk") ? "application/vnd.android.package-archive" : file.type,
          configName: storageNameRef.current,
          onProgress: (fraction) => updateAsset(key, { progress: fraction }),
          onStoring: () => updateAsset(key, { phase: "storing" }),
          signal: abort.signal
        });
        finishUpload(key, {
          phase: "done",
          progress: 1,
          url: outcome.result.reference,
          downloadUrl: outcome.result.downloadUrl,
          fileSize: outcome.result.fileSize,
          mode: outcome.mode,
          note: outcome.fallbackReason,
          abort: undefined
        });
      } catch (error) {
        finishUpload(key, {
          phase: "error",
          abort: undefined,
          error: isUploadAborted(error) ? "已取消上传" : error instanceof ApiError || error instanceof Error ? error.message : "上传失败"
        });
      }
    },
    [appKey, autofill, finishUpload, token, updateAsset]
  );

  /** 服务端读取外部下载地址：下载、算大小与 SHA-256、解析安装包 */
  const inspectAsset = useCallback(
    async (key: string) => {
      const row = assetsRef.current.find((r) => r.key === key);
      const url = row?.url.trim();
      if (!row || !url || isAssetBusy(row)) return;
      if (!token) {
        updateAsset(key, { error: "登录状态已失效，请重新登录" });
        return;
      }
      const abort = new AbortController();
      updateAsset(key, { phase: "fetching", progress: 0, received: 0, total: 0, error: undefined, mismatches: undefined, abort });
      try {
        const result = await inspectReleaseAssetUrl(url, {
          token,
          appKey,
          fileSize: row.localFileSize,
          sha256: row.localSha256,
          signal: abort.signal,
          onProgress: (received, total) => updateAsset(key, { received, total, progress: total ? received / total : 0 })
        });
        const remote = result.info ? toPackageInfo(result.info) : undefined;
        // 由本地文件改来的卡片：远端与本地一致时保留本地解析结果（浏览器端能画出矢量图标）
        const keepLocal = Boolean(row.info && row.localSha256 && result.mismatches.length === 0);
        const info = keepLocal ? row.info : (remote ?? row.info);
        if (!keepLocal && remote && row.info) releasePackageInfo(row.info);
        updateAsset(key, {
          phase: "done",
          progress: 1,
          abort: undefined,
          url: result.url,
          checkedUrl: result.url,
          downloadUrl: result.url,
          fileName: result.fileName,
          fileSize: result.fileSize,
          sha256: result.sha256,
          info,
          abi: info?.abi ?? result.abi,
          mismatches: result.mismatches.length ? result.mismatches : undefined,
          error: result.parseError ? `已下载并计算校验值，但无法解析安装包：${result.parseError}` : undefined
        });
        setErrors((e) => ({ ...e, assets: undefined }));
        if (remote && !keepLocal) autofill(remote);
      } catch (error) {
        updateAsset(key, {
          phase: "done",
          progress: 1,
          abort: undefined,
          error: isUploadAborted(error) ? "已取消读取" : error instanceof Error ? error.message : "读取失败"
        });
      }
    },
    [appKey, autofill, token, updateAsset]
  );

  /** 本地文件改用外部下载地址：停止上传，保留解析结果、大小与 SHA-256，读取时用来核对远端文件 */
  function switchToExternal(row: AssetItem) {
    row.abort?.abort();
    updateAsset(row.key, {
      external: true,
      file: undefined,
      url: "",
      downloadUrl: undefined,
      mode: undefined,
      note: undefined,
      error: undefined,
      phase: "done",
      progress: 1,
      abort: undefined,
      checkedUrl: undefined,
      localFileSize: row.fileSize,
      localSha256: row.sha256
    });
  }

  const addFiles = useCallback(
    (files: File[]) => {
      const accepted: Array<{ key: string; file: File }> = [];
      for (const file of files) {
        if (file.size > UPLOAD_MAX_BYTES) {
          toast.error(`${file.name} 超过 2 GB，无法上传`);
          continue;
        }
        if (assetsRef.current.some((row) => row.file && row.file.name === file.name && row.file.size === file.size)) {
          toast.info(`${file.name} 已经在列表里`);
          continue;
        }
        accepted.push({ key: nextKey(), file });
      }
      if (!accepted.length) return;
      setAssets((rows) => [
        ...rows,
        ...accepted.map(({ key, file }) => ({
          key,
          abi: "universal",
          label: "",
          url: "",
          fileSize: file.size,
          sha256: "",
          fileName: file.name,
          file,
          phase: "parsing" as const,
          progress: 0
        }))
      ]);
      setErrors((e) => ({ ...e, assets: undefined }));
      for (const { key, file } of accepted) void processFile(key, file);
    },
    [processFile]
  );

  function removeAsset(row: AssetItem) {
    row.abort?.abort();
    releasePackageInfo(row.info);
    setAssets((rows) => rows.filter((r) => r.key !== row.key));
  }

  function addExternal() {
    setAssets((rows) => [
      ...rows,
      {
        key: nextKey(),
        abi: COMMON_ABIS.find((abi) => !rows.some((r) => r.abi === abi)) ?? "universal",
        label: "",
        url: "",
        fileSize: 0,
        sha256: "",
        phase: "done",
        progress: 1,
        external: true
      }
    ]);
  }

  function validate(): { payload: ReleaseSavePayload } | { field: ReleaseFormField } {
    const next: ReleaseFormErrors = {};
    if (!form.version.trim()) next.version = "填写版本名";
    if (!versionCode) next.versionCode = "填写正整数版本码";
    const minSupported = toInt(form.minSupportedCode);
    if (minSupported && versionCode && minSupported > versionCode) next.minSupportedCode = "不能高于本版本码";
    const abis = assets.map((row) => row.abi.trim().toLowerCase());
    if (busyRows.length) next.assets = "还有安装包在处理，请等处理完成";
    else if (failedRows.length) next.assets = "有安装包上传失败，请重试或移除";
    else if (assets.some((row) => !row.abi.trim() || !row.url.trim())) next.assets = "每个安装包都需要类型与下载地址";
    else if (new Set(abis).size !== abis.length) next.assets = "安装包类型不能重复";
    const minOs = toInt(form.minOsApi);
    const maxOs = toInt(form.maxOsApi);
    if (minOs && maxOs && minOs > maxOs) next.minOsApi = "下限不能高于上限";
    const minSrc = toInt(form.minSourceCode);
    const maxSrc = toInt(form.maxSourceCode);
    if (minSrc && maxSrc && minSrc > maxSrc) next.minSourceCode = "下限不能高于上限";
    if (form.notesFormat === "markdown" && [...form.notesMarkdown].length > RELEASE_NOTES_MAX) {
      next.notes = `更新说明不超过 ${RELEASE_NOTES_MAX} 个字符`;
    }
    if (form.toolChanges.length) {
      const toolError = validateToolChangeRows(form.toolChanges, toolCatalog.data?.tools ?? []);
      if (toolError) next.toolChanges = toolError;
    }
    const planIssue = planError(form.plan);
    if (planIssue) next.plan = planIssue;
    const ruleIssue = ruleError(form.rule);
    if (ruleIssue) next.rule = ruleIssue;
    setErrors(next);
    const field = Object.keys(next)[0] as ReleaseFormField | undefined;
    if (field) return { field };

    const seeded = toForm(item);
    const planChanged = !item || JSON.stringify(form.plan) !== JSON.stringify(seeded.plan);
    const bpsChanged = !item || form.rolloutBps !== seeded.rolloutBps;
    return {
      payload: {
      version: form.version.trim(),
      versionCode,
      title: form.title.trim(),
      notesFormat: form.notesFormat,
      ...(form.notesFormat === "markdown" ? { notesMarkdown: form.notesMarkdown } : { notes: form.notes }),
      toolChanges: toToolChanges(form.toolChanges),
      platform: form.platform,
      minOsVersion: form.minOsVersion.trim(),
      updateType: form.updateType,
      minSupportedCode: minSupported,
      channelId: form.channelId === "none" ? null : Number(form.channelId),
      visibility: form.visibility,
      // 比例与计划只在改过时提交：编辑期间计划可能已经自动推进，带回旧值会把它倒回去
      ...(planChanged ? { rolloutPlan: form.plan } : {}),
      ...(bpsChanged && !form.plan.enabled ? { rolloutBps: form.rolloutBps } : {}),
      targeting: targetingOf(form),
      assets: assets.map((row) => ({
        id: row.id,
        abi: row.abi.trim().toLowerCase(),
        label: row.label.trim(),
        url: row.url.trim(),
        fileSize: row.fileSize || 0,
        sha256: row.sha256.trim().toLowerCase(),
        meta: assetMeta(row)
      }))
      }
    };
  }

  /** 名称卡片上的进度；没有在处理的安装包时为 1 */
  const progress = busyRows.length ? busyRows.reduce((sum, row) => sum + row.progress, 0) / busyRows.length : 1;

  return {
    form,
    auto,
    errors,
    assets,
    issues,
    busyRows,
    failedRows,
    progress,
    dirty,
    versionCode,
    storageName,
    setStorageName,
    patch,
    validate,
    addFiles,
    addExternal,
    removeAsset,
    updateAsset: (key: string, changes: Partial<AssetItem>) => {
      updateAsset(key, changes);
      setErrors((e) => ({ ...e, assets: undefined }));
    },
    retryAsset: (row: AssetItem) => (row.external ? void inspectAsset(row.key) : row.file && void processFile(row.key, row.file)),
    inspectAsset,
    switchToExternal
  };
}

export type ReleaseDraft = ReturnType<typeof useReleaseDraft>;
