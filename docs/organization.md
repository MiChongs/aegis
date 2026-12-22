# 组织架构

> 组织是平台的**租户边界**：管理员、应用与资源归属于组织，组织内部由自己的角色体系治理；
> 平台上持有组织权限的管理员对**全部组织**生效。

## 标识与代码

对外一律使用 UUID，自增主键不出网；例外是 `adminId` 与 `appId`（属于管理员与应用两个既有主键空间）。
全部资源路径挂在组织之下：`/api/admin/system/organizations/{orgId}/departments/{deptId}`，归属由路径携带、服务层校验。

代码全部由系统生成，接口不接收，也没有录入入口：

| 对象 | 形态 | 计数 |
|---|---|---|
| 组织 | `ORG001001` | 全局序列 `org_code_seq` |
| 部门 / 岗位 / 角色 | `D0001` / `P001` / `r0001` | `org_counters`，每个组织各自计数 |
| 工号 | `E00001`，前缀与位数在组织规则里改 | 同上；可关闭自动发放 |

由数据库触发器在代码为空时发放并跳过已占用的值，任何写入路径（界面、导入、复制组织、MCP）都不会写出空代码或重号。
升级前手填的代码原样保留。重新加入的成员沿用原工号。

## 权限

有效权限 `Access` 由三层叠加，服务端判定与控制台按钮显隐读的是同一个对象
（`GET /organizations/{orgId}/access`）：

| 层 | 来源 | 判定 |
|---|---|---|
| 平台级 | 平台角色、个人授权、临时权限里的 `org:*`，对全部组织生效 | `CanPlatform` |
| 全组织 | 组织内置角色 + 全组织授予的自定义角色 | `CanWide` |
| 部门范围 | 限定部门的角色授予、部门负责人与其代理人、协作组、「只看所在部门」；含子部门 | `CanDept` |

列表、树、导出一律按范围过滤，看不到的部门与成员不会出现在结果里。

### 谁能管理所有组织

- 超级管理员；
- 平台角色里含组织权限的管理员。给角色勾选「组织架构」下的权限点即可，持有哪一项就能对所有组织做哪一项；
  持有任意一项（只有 `org:create` 的除外）的人看得到所有组织。

两项权限只在平台级存在：`org:create`（创建顶级组织）与 `org:quota`（配额与有效期）——组织不能给自己放宽配额。

### 权限点

| 分组 | 权限点 |
|---|---|
| 组织 | `org:read` `org:profile:write` `org:rules:write` `org:suborg:write` `org:status:write` `org:transfer` `org:delete` |
| 部门 | `org:dept:read` `org:dept:write` `org:dept:delete` |
| 成员 | `org:member:read` `org:member:write` `org:member:invite` `org:member:remove` `org:member:role` |
| 岗位与角色 | `org:position:read` `org:position:write` `org:role:read` `org:role:write` `org:role:grant` |
| 应用与协作 | `org:app:read` `org:app:bind` `org:collab:read` `org:collab:write` |
| 审批与数据 | `org:approval:read` `org:approval:manage` `org:import` `org:export` `org:activity:read` |

`org:dept:*` 与 `org:member:*` 可以限定到部门，其余只能对整个组织授予。
目录在 `internal/domain/organization/roles.go`，平台侧的同一批代码在 `internal/authz/tree_org.go`，两份由测试核对。

### 内置角色

| 角色 | 能力 |
|---|---|
| `owner` | 全部；一个组织恰好一个，只能通过转让更换 |
| `admin` | 除删除组织、转让所有权外的全部 |
| `manager` | 管理部门、成员与协作组，查看其余 |
| `member` | 查看组织、部门、成员、岗位、应用、协作组 |
| `viewer` | 查看组织、部门、成员 |

部门负责人在所辖子树内自动拥有编辑部门、编辑与邀请成员的权限（组织规则「负责人管理本部门」可关）；
代理人在代理到期前拥有同样的权限。

### 防提权

1. 不能授出自己没有的权限：建角色、改角色、授予角色、设协作组、任命负责人都按自己的全组织权限核对（40389）。
2. 只能管理层级低于自己的人，不能改自己的角色（40397、40398）。
3. 停用、移除、改角色影响整个人：目标所在的部门必须全部在自己范围内。
4. MCP 密钥同样约束：判定取「签发人此刻的权限 ∩ 密钥范围」，超级管理员的密钥也不例外（40164、40165）。
5. 每次写操作锁住组织行、在事务内重新读取权限，撤销授权立即生效。

## 数据模型

### 部门树：物化路径 + 闭包表

两者同时维护，各管一类查询：

| 结构 | 形态 | 擅长 |
|---|---|---|
| 物化路径 | `path = '/1/5/12/'` | 子树范围查询（`LIKE` 前缀）、**环检测**（一次字符串比较） |
| 闭包表 | `(ancestor, descendant, depth)` | 带层数的关系：直接下级、祖先链、第 N 层后代 |

**必须在同一事务里一起改**。任何一边漏更新，树的两个视图就会互相打架。

移动部门时闭包表的重建是两步：

```sql
-- 1. 切断子树与所有旧祖先的连线（子树内部连线保持不动）
DELETE FROM department_closure
 WHERE descendant_id IN (SELECT descendant_id FROM department_closure WHERE ancestor_id = $node)
   AND ancestor_id NOT IN (SELECT descendant_id FROM department_closure WHERE ancestor_id = $node);

-- 2. 新祖先链 × 子树 的笛卡尔积
INSERT INTO department_closure (ancestor_id, descendant_id, depth)
SELECT sup.ancestor_id, sub.descendant_id, sup.depth + sub.depth + 1
  FROM department_closure sup CROSS JOIN department_closure sub
 WHERE sup.descendant_id = $newParent AND sub.ancestor_id = $node;
```

物化路径同步重写：子树内每个节点的新路径 = `新自身路径 || 它相对旧自身路径的后缀`。
对节点自己后缀为空，恰好还原成新路径。

**环检测**：新父节点若落在被移动节点的子树内（`newParent.path` 以 `node.path` 开头），
这次移动会把子树从树上剪下来接到自己身上，形成谁都够不着的环，直接拒绝。

### 删除部门的三种策略

删除非空部门必须由操作者显式选择处置方式：

| 策略 | 行为 |
|---|---|
| `restrict`（默认） | 有子部门或成员时拒绝 |
| `reparent` | 子部门上移一层挂到被删部门的父节点 |
| `cascade` | 连同整棵子树删除，成员退回组织但**保留组织籍** |

> 旧实现靠 `ON DELETE SET NULL`，删一个中层部门会把整棵子树静默甩到根 —— 这是数据事故。
> 现在父子外键是 `RESTRICT`，级联删除时先断开 `parent_id` 引用再整批删
>（同一条 DELETE 里删父子的先后顺序不确定，不断开会随机失败）。

### 组织成员是独立的一层

管理员**先入组织，再决定进哪些部门**。没有这层的话，「已加入公司但还没分配部门」
这种再常见不过的状态无处安放，组织角色也没有落脚点。

数据库层用复合外键锁死归属：

```sql
department_members(department_id, org_id) → departments(id, org_id)   -- 部门必属于该组织
department_members(org_id, admin_id)      → org_members(org_id, admin_id)  -- 成员必是该组织成员
```

跨组织串人在数据库层面即不可能，不依赖服务层记得校验。


## 组织状态

| 状态 | 平台管理员 | 组织成员 |
|---|---|---|
| 正常 `active` | 可写 | 可写 |
| 停用 `suspended`、到期 `expired` | 可写 | 只读 |
| 归档 `archived` | 只读（可恢复） | 只读 |

到期是现算的（`expiresAt` 已过），不靠定时任务改状态。有下级组织的不能删除（40940）。

## 组织规则

存在 `organizations.settings.rules`，每一项都有执行点：

| 规则 | 执行点 |
|---|---|
| 工号：自动发放、前缀、位数 | 数据库函数 `org_next_employee_no` |
| 负责人管理本部门 | `OrgAccessControl.Resolve` |
| 成员可见范围：全部 / 所在部门 | `OrgAccessControl.Resolve` |
| 邀请有效期（1–90 天） | `CreateInvitations`、`ResendInvitation` |
| 允许成员自行退出 | `OrganizationService.Leave` |

## 配额与有效期

成员、部门、应用三项上限与有效期由平台设置，0 为不限。写入前在组织行锁内计数，并发不会超额（40945–40947）。
部门另有自己的人数上限（40975）。

## 审批

场景：成员加入、成员离开、新建部门、删除部门、调整角色、绑定应用。一个场景同时只有一条启用的流程，最多 10 步，
审批人可以是部门负责人（逐级向上找）、岗位、指定成员或组织角色。

1. 命中流程的写操作先在事务里**预检**（做一遍再回滚），通不过的当场报错，不会让人批一件做不成的事。
2. 通过后落一张审批单，接口返回体带 `approval`，表示尚未生效。步骤是提交时的**快照**，之后改流程不影响在途审批。
3. 最后一步通过即**自动执行**：抢占、业务写入、完成标记在同一个事务，不会执行两次。
   执行时条件已变（如配额满了）记为 `failed` 与原因，处理后可以重试。
4. 后台循环接管中断的执行。审批人离开组织时，他的待办转给其余审批人或所有者。
5. 平台管理员的操作不经审批。有「管理审批流程」权限的人可以把待办转交给其他在职成员，平台管理员还可以转给自己。

驳回必须写原因，申请人可以撤回，相同内容的申请不能重复提交（40943）。

## 导入导出

XLSX 一张表，一行是一个部门或一个成员的任职，部门按名称路径（`技术中心/平台组`）匹配、不存在时自动建。
导入先预检，有致命问题时整份不导入。
导出按调用者的可见范围过滤。

## 实时事件

`org.invitation.*`、`org.approval.*`、`org.member.*`、`org.role.granted`，推给相关管理员并写入管理员收件箱。

## 升级（迁移 000215）

- 旧的合并权限点展开一次：如 `org:member:write` 展开为编辑、移除、调整角色；之后收窄的权限不会被重新放大。
- 平台侧拆出来的**写**权限由原 `org:write` 继续覆盖；拆出来的**读**权限（岗位、角色、审批、协作组、应用、日志）各自独立，
  只勾了「查看部门」的平台角色要看这些需另外勾选。
- 权限模板并入自定义角色：标记为默认的角色会自动授予新成员。
- 在途审批保留步骤；待办落到组织所有者，可再转交。

## 源码索引

| 内容 | 位置 |
|---|---|
| 权限目录、规则、树 | `internal/domain/organization/` |
| 有效权限与策略同步 | `internal/service/org_access_control.go` |
| 组织、部门、绑定 | `internal/service/organization_service.go` |
| 成员、邀请 / 岗位、角色、协作组 | `internal/service/org_member_service.go` / `org_role_service.go` |
| 受审批约束的动作与审批流转 | `internal/service/org_actions.go` |
| 导入导出 | `internal/service/org_import_export.go` |
| 数据访问 | `internal/repository/postgres/org_store*.go` |
| 路由 | `internal/transport/http/router_org.go` |
| 控制台 | `aegis-console/src/components/organization/` |
| 端到端测试（需 `AEGIS_TEST_PG_DSN`） | `internal/service/organization_integration_test.go` |
