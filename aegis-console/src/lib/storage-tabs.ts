import {
  Activity,
  BarChart3,
  Database,
  FolderOpen,
  Gauge,
  Globe,
  Layers,
  ShieldCheck,
  Truck,
  type LucideIcon
} from "lucide-react";
import type { StorageTarget } from "@/lib/api/storage-center";
import { STORAGE_PERMISSIONS, type StorageAction } from "@/lib/storage-permissions";

/** 存储中心的页签。侧边栏子项与页面页签都由这一份派生，不会出现一边有、另一边没有。 */

export type StorageTab = "overview" | "sources" | "pools" | "migrations" | "files" | "rules" | "cdn" | "usage" | "events";

type StorageTabMeta = {
  key: StorageTab;
  title: string;
  icon: LucideIcon;
  /** 进入页签需要的动作 */
  action: StorageAction;
};

const TABS: StorageTabMeta[] = [
  { key: "overview", title: "概览", icon: Gauge, action: "config.read" },
  { key: "sources", title: "存储源", icon: Database, action: "config.read" },
  { key: "pools", title: "存储池", icon: Layers, action: "pool.read" },
  { key: "files", title: "文件", icon: FolderOpen, action: "file.read" },
  { key: "rules", title: "上传规则", icon: ShieldCheck, action: "rule.read" },
  { key: "cdn", title: "CDN 与防盗链", icon: Globe, action: "cdn.read" },
  { key: "migrations", title: "迁移", icon: Truck, action: "migration.read" },
  { key: "usage", title: "用量", icon: BarChart3, action: "usage.read" },
  { key: "events", title: "运行事件", icon: Activity, action: "config.read" }
];

/** 某个作用域拥有的页签；没有对应权限代码的（应用级的存储池）不列 */
export function storageTabs(kind: StorageTarget["kind"]): Array<StorageTabMeta & { permission: string }> {
  return TABS.flatMap((tab) => {
    const permission = STORAGE_PERMISSIONS[tab.action][kind];
    return permission ? [{ ...tab, permission }] : [];
  });
}

/** 旧页面 `/storage?tab=` 的键 → 现在的页签 */
export const LEGACY_STORAGE_TABS: Record<string, StorageTab> = { global: "sources" };
