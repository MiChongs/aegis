import type { StorageTarget } from "@/lib/api/storage-center";

/** 每个动作在两个作用域里各自的权限代码。没有应用级代码的动作（存储池）在应用里恒为不可用。 */
export const STORAGE_PERMISSIONS = {
  "config.read": { platform: "platform:storage:config:read", app: "storage:config:read" },
  "config.write": { platform: "platform:storage:config:write", app: "storage:config:write" },
  "config.delete": { platform: "platform:storage:config:delete", app: "storage:config:delete" },
  "config.probe": { platform: "platform:storage:config:probe", app: "storage:config:probe" },
  "pool.read": { platform: "platform:storage:pool:read", app: null },
  "pool.write": { platform: "platform:storage:pool:write", app: null },
  "pool.delete": { platform: "platform:storage:pool:delete", app: null },
  "migration.read": { platform: "platform:storage:migration:read", app: "storage:migration:read" },
  "migration.write": { platform: "platform:storage:migration:write", app: "storage:migration:write" },
  "usage.read": { platform: "system:storage:usage:read", app: "storage:usage:read" },
  "file.read": { platform: "system:storage:file:read", app: "storage:file:read" },
  "file.download": { platform: "system:storage:file:download", app: "storage:file:download" },
  "file.restore": { platform: "system:storage:file:restore", app: "storage:file:restore" },
  "file.delete": { platform: "system:storage:file:delete", app: "storage:file:delete" },
  "file.purge": { platform: "system:storage:purge", app: "storage:file:purge" },
  "rule.read": { platform: "system:storage:rule:read", app: "storage:rule:read" },
  "rule.write": { platform: "system:storage:rule:write", app: "storage:rule:write" },
  "rule.delete": { platform: "system:storage:rule:delete", app: "storage:rule:delete" },
  "cdn.read": { platform: "system:storage:cdn:read", app: "storage:cdn:read" },
  "cdn.write": { platform: "system:storage:cdn:write", app: "storage:cdn:write" },
  "cdn.delete": { platform: "system:storage:cdn:delete", app: "storage:cdn:delete" }
} as const satisfies Record<string, { platform: string; app: string | null }>;

export type StorageAction = keyof typeof STORAGE_PERMISSIONS;

/** 进入某个作用域的存储页所需的权限（任意一项） */
export function storageReadCodes(kind: StorageTarget["kind"]): string[] {
  return (Object.keys(STORAGE_PERMISSIONS) as StorageAction[])
    .filter((action) => action.endsWith(".read"))
    .map((action) => STORAGE_PERMISSIONS[action][kind])
    .filter((code): code is NonNullable<typeof code> => code !== null);
}
