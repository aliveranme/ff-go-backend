# 账号与角色模型（本地/云端同一套）

目标：本地 SQLite 部署和未来云端部署共用同一套身份、角色、存档和登录契约，
本地不是“单机特例”，也不再用 Python 本地服的 `account/role` 空壳绕过客户端。

## 三层身份

| 层 | 字段 | 作用 |
| --- | --- | --- |
| 账号 UUID | `accounts.account_id` | 客户端 `uuid` 头；设备/渠道身份，允许换绑 |
| 数值账号 ID | `accounts.cid` | 官方 `account.cid`，对外可见；不暴露 UUID |
| 角色 ID | `account_roles.userid` | 客户端 `userid` 头 & 存档主键 |

`account_roles.role_id` 是角色 UUID，用于跨服/迁移时稳定标识；`userid` 是本地
自增主键，只保证单库唯一。

```mermaid
erDiagram
  accounts ||--o{ account_roles : owns
  accounts ||--o{ role_saves : stores
  accounts {
    text account_id PK
    integer cid UK
    text channel
    text platform
    integer created_at_ms
    integer last_login_ms
    integer slots_bought
    integer active_userid
  }
  account_roles {
    integer userid PK
    text account_id FK
    text role_id UK
    text name
    integer created_at_ms
  }
  role_saves {
    text account_id
    integer userid
    integer slot_index
    blob document
  }
```

## 创建流程

1. `create_account`：`EnsureAccountRecord` 在事务内插入账号、把 `cid` 设为
   `rowid`；并发首登由唯一索引和事务串行化。
2. `create_role` / `create_account(userid=-3, roleData)`：分配 `userid`，
   写 `account_roles`，设置 `active_userid`，再把角色正文写入 `role_saves`。
3. 角色正文仍是客户端存档；账号/角色元数据不塞进存档 JSON，避免跨角色查询
   必须扫描大文档。

## 登录契约

`get_game_user_info_2` 按官方 `UserController::getGameUserInfo2` 生成：

```json
{
  "account": {
    "guanqialimit": {},
    "duocundang": 0,
    "cid": 1,
    "createTime": 1797990000
  },
  "role": {
    "yueka": 0,
    "yueka_reward": 0,
    "yashi": 0,
    "yashiWelfarePoint": 0,
    "baoyuefengshenfu": 0,
    "inheritCount": 0,
    "originalCreateTime": 1797990000,
    "privilege_expired_time": 0,
    "privilege_remaining_watches": 0
  },
  "isChangeName": false,
  "jiayuantch": false,
  "hometch": {},
  "idauth": {},
  "logVersion": "<md5>",
  "is_cheat": 0,
  "notice": false,
  "task": [],
  "selfCreateSkill": [],
  "redDot": {"email": 0},
  "meridianTalentPage": 1,
  "challengeMapCompleted": []
}
```

约束：

- `account.guanqialimit` 必须是对象；官方默认空对象，客户端直接 `pairs()`。
- `cid`、`createTime`、`role.originalCreateTime` 必须是数字。
- `challengeMapCompleted`、`task`、`selfCreateSkill` 必须是数组。
- `idauth` 必须是对象。本地/单机部署返回空对象以关闭实名门槛；云端启用
  实名时再返回 `isbind/isadult`，状态仍来自同一 `_account` 记录。
- 不再下发完整角色档；客户端用本地存档，服务端只下发官方账号/角色元数据。

## 多用户与隔离

- `get_game_user_info_2` 先查 `account_roles.account_id`，再读存档；伪造
  `userid` 返回 552，不会通过“查不到存档”泄露账号是否存在。
- `EnsureAccountRecord` 只允许同一 `account_id` 更新 channel/platform；
  `cid` 唯一。
- 存档主键 `(account_id, userid)`，跨账号读档被拒绝；同账号多角色各自独立。
- 测试：`TestLoginPayloadIsStableAcrossAccounts`（双账号 cid/隔离）、
  `TestSameAccountMultiRoleSaves`、`TestConcurrentCrossAccountWrites`。

## 本地/云端一致性

本地 SQLite 与云端 PostgreSQL 只换存储驱动，不换契约：

| 关注点 | 本地 | 云端 |
| --- | --- | --- |
| 账号唯一键 | `account_id` UUID | 同左，可加平台绑定表 |
| 对外账号 ID | `cid` | 同左，建议序列/雪花 |
| 角色 | `account_roles.userid` | 同左，分布式序列 |
| 存档 | `role_saves` BLOB | 对象存储 + 元数据表 |
| 登录载荷 | `officialLoginData` | 同一函数/服务 |
| 实名 | 关闭（`idauth={}`），接口保留 | 接国家防沉迷/渠道 API 后开启 |

云端迁移时只需替换 Store 实现，`officialLoginData` 和客户端契约不变。不要把
官方 PHP 的 `tbl_user`、`tbl_month_product`、`tbl_store_buy_record` 全部照搬；
用 `account_entitlements`/订单表按领域拆分，登录时聚合。

## 已知缺口

- `guanqialimit` 目前为空对象；购买关卡包后应写账号权益表并聚合。
- 月卡/雅士/包月分身符/观影特权尚未接入订单域，登录默认 0。
- `inheritCount` 仍为 0，传承关系表待建。
- `hometch`/`jiayuantch` 目前从角色档 `_inherit_flags["家园引导"]` 推导；
  云端应改为账号/角色家园状态表，本地保持同一推导。
- 本地关闭实名门槛，首次建角不再被实名弹窗阻塞；云端启用时需补实名接口联调。
