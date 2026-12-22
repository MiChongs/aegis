"use client";

import { useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import type { DepartmentNode } from "@/lib/api/organization";
import { useMoveDepartmentMutation } from "@/lib/org-hooks";
import { toastError } from "../org-kit-base";
import { moveInTree } from "../org-tree";

/** 移动部门：先改缓存里的树，失败回滚。成功后由 hook 统一失效重取 */
export function useMoveDepartment(orgId: string) {
  const client = useQueryClient();
  const mutation = useMoveDepartmentMutation(orgId);
  const move = async (deptId: string, parentId: string, position?: number) => {
    const queryKey = ["org", orgId, "departments"];
    await client.cancelQueries({ queryKey });
    const snapshot = client.getQueriesData<DepartmentNode[]>({ queryKey });
    client.setQueriesData<DepartmentNode[]>({ queryKey }, (tree) => (tree ? moveInTree(tree, deptId, parentId, position) : tree));
    try {
      await mutation.mutateAsync({ deptId, parentId, position });
      toast.success("已移动");
      return true;
    } catch (error) {
      for (const [key, data] of snapshot) client.setQueryData(key, data);
      void client.invalidateQueries({ queryKey });
      toastError(error);
      return false;
    }
  };
  return { move, isPending: mutation.isPending };
}
