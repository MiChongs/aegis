"use client";

import { providerLabel } from "@/components/apps/cloud-storage/cloud-storage-shared";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import type { ReleaseStorageOption, ReleaseStorageTargets } from "@/lib/api/types";

const DEFAULT_TARGET = "__default__";

function optionLabel(option: ReleaseStorageOption) {
  const parts = [option.configName, option.poolId ? "存储池" : providerLabel(option.provider)];
  if (!option.poolId) parts.push(option.scope === "global" ? "平台级" : "应用级");
  if (!option.enabled) parts.push("未启用");
  return parts.join(" · ");
}

/** 安装包写入哪个存储：应用级与平台级存储配置、存储池，留空为应用默认存储。只影响之后开始的上传。 */
export function ReleaseStorageSelect({
  targets,
  value,
  onChange
}: {
  targets?: ReleaseStorageTargets;
  value: string;
  onChange: (value: string) => void;
}) {
  // 按名称指定存储，同名时服务端取排在前面的那个
  const options = (targets?.options ?? []).filter(
    (option, index, all) => all.findIndex((entry) => entry.configName === option.configName) === index
  );
  const fallback = targets?.default;
  const defaultLabel = fallback
    ? `默认存储（${fallback.name} · ${fallback.kind === "pool" ? "存储池" : providerLabel(fallback.provider)}）`
    : "默认存储";

  return (
    <div className="space-y-1.5">
      <div className="flex items-center gap-3">
        <Label htmlFor="release-storage" className="shrink-0 text-xs">
          上传到
        </Label>
        <Select value={value || DEFAULT_TARGET} onValueChange={(next) => onChange(next === DEFAULT_TARGET ? "" : next)}>
          <SelectTrigger id="release-storage" className="h-8 min-w-0 flex-1 text-xs">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={DEFAULT_TARGET}>{defaultLabel}</SelectItem>
            {options.map((option) => (
              <SelectItem
                key={option.poolId ? `pool-${option.poolId}` : `config-${option.configId}`}
                value={option.configName}
                disabled={!option.enabled}
              >
                {optionLabel(option)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      {!value && targets?.defaultError ? <p className="text-xs text-destructive">{targets.defaultError}</p> : null}
    </div>
  );
}
