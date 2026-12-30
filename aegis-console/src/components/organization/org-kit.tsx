"use client";

// 组织各分区共用件的唯一出口：标识与版面在 org-kit-base，选择器在 org-pickers，权限勾选在 org-permission-tree。

export * from "./org-kit-base";
export { AdminPicker, DeptPicker, MemberPicker } from "./org-pickers";
export { PermissionTree } from "./org-permission-tree";
