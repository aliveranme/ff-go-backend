# main-reverse 游戏问题总表（part-1：docs/24–44）

> 整理范围：`F:\Projects\main-reverse\docs\` 下编号 24–44 的 21 篇 `.md` 文档（只读，未修改该仓库）。
> 条目总数：**117 条**（`G1-01` ~ `G1-117`）。

## 覆盖文档

1. `24-source-in-git-2026-10-25.md`
2. `25-gm-skill-nolimit-2026-10-25.md`
3. `26-skill-dead-duplicate-2026-10-25.md`
4. `27-huashan-expand-2026-10-25.md`
5. `28-skill-detail-load-crash-2026-10-25.md`
6. `29-huashan-rebuild-16-2026-10-25.md`
7. `30-three-fixes-and-review-2026-10-25.md`
8. `31-homeland-enter-crash-2026-10-25.md`
9. `32-huashan-symmetric-and-mansion-rooms-2026-10-25.md`
10. `33-server-three-fixes-2026-10-26.md`
11. `34-client-incense-legacy-skill-2026-10-26.md`
12. `35-bookbox-onekey-2026-10-26.md`
13. `36-shenbing-entity-limit-2026-10-26.md`
14. `37-shenbing-data-2026-10-26.md`
15. `38-forge-atlas-edit-2026-10-26.md`
16. `39-homeland-furniture-2026-10-26.md`
17. `40-storage-box-sync-2026-10-26.md`
18. `41-furniture-functional-highgrade-2026-10-26.md`
19. `42-save-export-import-2026-10-26.md`
20. `43-xinshen-sect-teacher-2026-10-26.md`
21. `44-save-hardening-xinshen-2026-10-26.md`

## 口径说明

- **去重**：同一问题在多篇文档重复出现时只保留一条，`来源` 列列出全部出处。
- **状态**：`已修复` / `未修复` / `待决策` / `客户端侧`（问题根因或修复只存在于客户端 Lua，Go 服务端按行为对齐或无需实现）。
- **排除**：纯文档/git/构建流程问题不单独成条；仅当其直接导致游戏功能错误时收录并标注（如 `G1-18`、`G1-19`、`G1-25`）。
- **数据参考文档**：`docs/37`（神兵数据）、`docs/39`（家园家具）、`docs/41`（家具清单）以官方数据表为主，仅提取其中的数据异常/规则限制条目（`G1-82`、`G1-106`）。
- 来源格式：`docs/xx-文件名.md:起始行-结束行`（行号为该文档内可定位行）。

---

## 一、通用 / 存档 / 协议 / 构建链路（G1-01 ~ G1-23）

| 编号 | 模块 | 问题（现象 + 根因） | 官方规则 / 修复要求 | 来源 | main-reverse 状态 | Go 审查点 |
|:--|:--|:--|:--|:--|:--|:--|
| G1-01 | 协议/登录 | 服务端崩溃重启后客户端启动报「网络错误」并被弹「请公平公正的参与游戏」：FZJH03 会话密钥只在「首次生成」路径落盘，`enc_session()` 惰性分支与 `exchange_publickey()` 复用分支都不落盘，重启生成新随机 key 与客户端内存旧 key 失配（此时 `status=200`、`errcode=nil`） | 任何路径生成的 key 都必须落盘；启动即定钥，重启复用同一 key | docs/30-three-fixes-and-review-2026-10-25.md:284-336 | 已修复 | 检查会话密钥持久化、启动加载与复用路径，确保重启后密钥不漂移 |
| G1-02 | 协议/登录 | 服务端监听 `0.0.0.0`，对外暴露 | 客户端只连本地闸门，应只绑 `127.0.0.1` | docs/30-three-fixes-and-review-2026-10-25.md:334 | 已修复 | 默认监听地址仅回环，配置项显式化 |
| G1-03 | 存档/角色 | 重置角色（`create_role`）只清 6 个家园文件，新角色继承 `inherit_skin_state.inheritCount`（属性点）、`items_state.ck`、隐脉/拳脚/任务/活动/家园进度；全局状态目录不按 userid 分导致跨号污染 | 角色级状态全清（含备份），账号级（元宝、皮肤、充值、权限等）明确保留 | docs/33-server-three-fixes-2026-10-26.md:63-99 | 已修复 | 建号/重置是否清空全部角色级状态并保留账号级字段，是否有备份与幂等重试 |
| G1-04 | 存档/角色 | 多存档位 1/2/5 共用同一 canonical 规范档：切档时源/目标同名直接返回，看到还是当前角色；切到旧独立位会把旧档覆盖规范档；重置清空所有存档位的服务端进度；`*_state.json` 为全局单例且 userid 只是戳记，线上出现多角色混写同一账本 | `canonicalKey` 降级为当前位指针，per-role state 按 userid 分区 | docs/33-server-three-fixes-2026-10-26.md:136-139；docs/44-save-hardening-xinshen-2026-10-26.md:76-94 | 未修复 | 检查存档位隔离、角色状态分区与切档/重置的破坏范围 |
| G1-05 | 存档/角色 | 重置角色未检查邮箱未领取附件（官方客户端有 `errcode=7` 阻止重置分支），全清会丢未领取邮件 | 存在未领取附件时拒绝重置 | docs/33-server-three-fixes-2026-10-26.md:140-141 | 未修复 | 重置前校验邮箱附件并按官方 errcode 语义拒绝 |
| G1-06 | 存档/角色 | 重置时钱包非元宝币种（银票/碎银/梦境币等）全部归零 | 按老板「官方文案全清」口径执行；保留清单可配置 | docs/33-server-three-fixes-2026-10-26.md:142-143 | 待决策 | 钱包重置保留清单与官方文案一致性 |
| G1-07 | 存档/导出导入 | 无存档导出/导入能力，发成品包后玩家进度无法跨安装包继承 | 完整导出玩家进度账本，导入前校验、备份、原子替换并强制客户端下拉 | docs/42-save-export-import-2026-10-26.md:1-6；docs/42-save-export-import-2026-10-26.md:27-77 | 已修复 | 若 Go 独立实现需提供等价导出/导入，覆盖角色档+全部服务端状态+钱包 |
| G1-08 | 存档/导出导入 | 导入后客户端本地仍是旧档，重启走「上传本地档」分支把导入结果打回 | 服务端 `import_pending.json` 拦截上传；客户端清本地档并强制 `download_user_file_2` 后解除标记 | docs/42-save-export-import-2026-10-26.md:62-77；docs/44-save-hardening-xinshen-2026-10-26.md:19-22 | 已修复 | 检查导入后上传拦截、强制下载与标记清除链路 |
| G1-09 | 存档/导出导入 | 导入 ZIP 校验缺口：`state/root/<n>` 可写 `fz_boot_server.py` 覆盖服务端源码；`MAX_TOTAL` 是死变量；manifest 无大小/条数上限；重复条目放大；`import_pending` 无超时导致上传永久静默丢弃 | 路径白名单、文件数/解压总大小/manifest 大小上限、重复条去重、`import_pending` 超时/损坏自愈 | docs/44-save-hardening-xinshen-2026-10-26.md:11-22 | 已修复 | 导入逻辑做同类路径/大小/条数/哈希/超时校验 |
| G1-10 | 存档/协议 | 客户端把异常诊断写入角色 flag（含单引号），Lua JSON 序列化成 `\'`（JSON 非法）→ `save_upload` 判非法 JSON 并隔离、服务端状态永远停旧值；精力实际 `100-100=0`，面板显示 474 却提示精力不足且无报错 | 存档只写安全字符、诊断进日志；服务端解析上传 JSON 兼容 Lua 风格转义并校验存档合法性 | docs/44-save-hardening-xinshen-2026-10-26.md:106-125 | 已修复 | 上传 JSON 解析容忍 `\'`，落盘前校验合法性，失败需显式报错而非静默隔离 |
| G1-11 | 协议/GM | GM 直连端点（`gm_meridian_all`、`gm_shenbing_all`、`gm_xinshen_max`、`gm_set_person_trait`）回调未包 `createGetResponseFunction`，拿到原始响应 `errcode=nil` 走失败分支并触发自动重试；服务端已 `errcode=0` 却提示“失败” | 客户端业务方法先包 `createGetResponseFunction` 再 `retryPostWithHeader` | docs/35-bookbox-onekey-2026-10-26.md:130-154；docs/43-xinshen-sect-teacher-2026-10-26.md:25-28；docs/43-xinshen-sect-teacher-2026-10-26.md:89-94 | 客户端侧 | 保证 GM 端点响应结构与客户端解析约定一致（errcode/data 字段） |
| G1-12 | 心神/协议 | 未满级角色点心神必弹「网络错误」：`XinShenPresenter:setXinShenMaxUi` 的 `level < maxLevel` 分支抛异常 → `xpcall` 判失败、`setButton1/2/3` 未执行按钮无回调；另 `getXinShenLevel` 返回 0 时取不到 stage 数据 | `getXinShenLevel` 至少返回 1；面板各段 `pcall` 兜底不中断整链 | docs/44-save-hardening-xinshen-2026-10-26.md:24-37；docs/44-save-hardening-xinshen-2026-10-26.md:61-66；docs/43-xinshen-sect-teacher-2026-10-26.md:16-28 | 客户端侧 | 检查 `getXinShenLevel` 恒 >=1、stage 字段完整、异常不导致 500 |
| G1-13 | 心神/数值 | 心神升级消耗显示 1000 精力且点「提升上限」不发请求：`math.min(deplete, getJingMax())` 中 `getJingMax()` 返回多值被展开为 table 比较报错；客户端 `getJingMax`（含月卡/奇遇/行针）与服务端基础 `jingMax` 口径不一致 | 两端统一 `min(deplete, 基础 jingMax)`；stage1→2 应为 100 精力 | docs/44-save-hardening-xinshen-2026-10-26.md:38-59 | 已修复 | 检查心神升级消耗与服务端 `min(deplete, 基础 jingMax)` 一致 |
| G1-14 | 支付/经济 | 支付相关 4 条服务端自测长期 404 失败（既有基线） | 需按官方支付路由/回调契约核对 | docs/24-source-in-git-2026-10-25.md:199；docs/30-three-fixes-and-review-2026-10-25.md:424；docs/33-server-three-fixes-2026-10-26.md:123 | 未修复 | 核对支付路由、回调端点与下单状态机 |
| G1-15 | 传承/数值 | 传承阅历门槛服务端自测失败（既有基线） | 对齐官方传承阅历门槛判定 | docs/24-source-in-git-2026-10-25.md:199；docs/30-three-fixes-and-review-2026-10-25.md:424；docs/31-homeland-enter-crash-2026-10-25.md:128 | 未修复 | 检查传承条件与阅历字段计算 |
| G1-16 | 订单/协议 | `update_order_state` 服务端自测失败（既有基线） | 对齐官方订单状态更新与持久化 | docs/24-source-in-git-2026-10-25.md:199；docs/30-three-fixes-and-review-2026-10-25.md:424；docs/33-server-three-fixes-2026-10-26.md:123 | 未修复 | 检查订单状态端点与账本写回 |
| G1-17 | GM/存档 | GM 开关/属性写到顶层 `setAttr` 不落盘（未知 key 不进存档），需写 `role._flags` 才能持久化 | 新开关状态存 `_flags`，重启后保持 | docs/25-gm-skill-nolimit-2026-10-25.md:78-85 | 已修复 | 检查角色 flag 的持久化白名单与下发/上传保留 |
| G1-18 | 构建链路 | 服务端读表取自 `jhserver.zip` 的 stage 副本，stage 比仓库滞后 64 文件（`client_fz` 48、`client_ink` 15，缺 `GmSkillLimit.lua`）→ 新商人 `_huashan_shelf` 找不到 `saleList` 返回 None，商人空货架且不报错 | 构建前同步 stage，`--check` 0 漂移 | docs/30-three-fixes-and-review-2026-10-25.md:359-381；docs/34-client-incense-legacy-skill-2026-10-26.md:137-139 | 已修复 | 独立实现需校验内容快照版本/哈希，防止服务端读到旧表 |
| G1-19 | 构建链路 | `build_official_embedded_apk.py` 只校验 zip 不拷服务端源码，改 `fz_boot_server.py` 不会自动进包（密钥修复曾未进包）；审计断言串旧版也命中造成假绿 | 服务端源码同步进包并校验字节/哈希，断言只在修复后存在 | docs/30-three-fixes-and-review-2026-10-25.md:384-407 | 已修复 | 构建产物可由源码复现（hash 校验） |
| G1-20 | GM/协议 | GM 编辑端点用 `'desc' in ctx.params` 判断字段，真实 `Ctx` 只有 `body_obj` 与 `param()`，报 `'Ctx' object has no attribute 'params'` | 统一用 `ctx.param(name, None)` 判断是否传键 | docs/38-forge-atlas-edit-2026-10-26.md:167-182 | 已修复 | 参数读取统一 API，避免依赖测试桩属性 |
| G1-21 | 存档/导出导入 | 导入遗留：`state/users/<n>` 未限制为 `.json`；写盘中途失败不自动回滚（仅靠 preimport 备份人工恢复） | 限制可写文件类型；失败自动回滚或明确提示 | docs/44-save-hardening-xinshen-2026-10-26.md:141-142 | 未修复 | 检查导入目标类型白名单与失败回滚原子性 |
| G1-22 | 角色/通用 | `roster()` 按玩家名字去重，会把同名玩家误合并；应按 userid 去重 | 玩家唯一键为 userid，同名合法 | docs/24-source-in-git-2026-10-25.md:141 | 已修复 | 名册/排行/好友等按 userid 做唯一键 |
| G1-23 | 存档/安全 | 存档备份 zip 未加密且放在应用外部私有目录，卸载 App 会一起清掉，换机需手动复制 | 备份提示用户复制；是否加密待定 | docs/42-save-export-import-2026-10-26.md:104-112 | 待决策 | 备份路径/加密策略与客户端提示（若 Go 提供导出） |

---

## 二、武学 / 师门 / 技能（G1-24 ~ G1-47）

| 编号 | 模块 | 问题（现象 + 根因） | 官方规则 / 修复要求 | 来源 | main-reverse 状态 | Go 审查点 |
|:--|:--|:--|:--|:--|:--|:--|
| G1-24 | 武学 | 废案武学（如迷之剑法）不可学习/装备/使用/战斗：五层限制叠加（①`ActiveZhao:learnCondition` 学习条件含只能书页习得1947条 ②`BasicFightActiveSkill:isMeetUseCondition` 使用条件 ③`releaseAreMet` 释放条件 ④`RolePrepareSkill:skillCanEquipByFamily` 外门/门派限制 ⑤`repairPrepareSkill` 登录强制卸下所有外门武学）；迷之剑法 `familyList=重光教`（游戏内不存在）、`wxclassify=0` 无师父教 | 官方本有限制；GM 开关按层短路（保留内力/体力消耗与 `checkIsCheat`），官方原行为可逆恢复 | docs/25-gm-skill-nolimit-2026-10-25.md:15-31；docs/25-gm-skill-nolimit-2026-10-25.md:129-135；docs/26-skill-dead-duplicate-2026-10-25.md:17-31；docs/27-huashan-expand-2026-10-25.md:26-28 | 待决策 | 检查技能学习/准备/使用/登录卸武校验是否与官方一致；是否允许废案武学 |
| G1-25 | 武学/构建 | `client_ink` 的 `ActiveZhao.lua` 是旧版（1313 行 vs 官方 APK 1363 行，缺 2026-09 官方新增的备用武器条件 4 处），用它做补丁源会静默回退官方功能 | 补丁源必须取与官方逐字节一致的树（该文件须用 `client_fz`），diff 删除行为 0 | docs/25-gm-skill-nolimit-2026-10-25.md:55-62 | 客户端侧 | 内容快照以官方基线为准，禁止旧版本文件覆盖新基线 |
| G1-26 | 武学 | 废案武学详情不列主动技：`skillRes.lua` 699 条中 320 条无 `activeZhaos`（122 条带「新战斗未实装，武学信息异常」），其中 103 条在旧战斗表有主动技；客户端 `BasicSkill:getActiveZhaos()` 读新表返回空表 | 详情回退旧战斗表（`activeZhao.lua` 的 `skillRelation`）；战斗列表保持官方原样避免带入无战斗数据招式 | docs/26-skill-dead-duplicate-2026-10-25.md:24-37；docs/26-skill-dead-duplicate-2026-10-25.md:59-71；docs/27-huashan-expand-2026-10-25.md:26-28 | 客户端侧 | 检查技能配置下发的主动技完整性（若 Go 维护配置） |
| G1-27 | 武学/崩溃 | 点到未投放主动技时 `ActiveSkillConf:getActiveCombGroupList` 直接 `assert(false)` 崩溃；官方已留 `findActiveSkillRes()` 判断却未在取数路径使用 | 查表缺失时友好返回/最小占位，绝不 assert | docs/26-skill-dead-duplicate-2026-10-25.md:39-57 | 客户端侧 | 服务端战斗配置查表缺失时不得崩溃，需有缺省/过滤 |
| G1-28 | 武学/数据 | 16 组同名武学官方并存（正典 `wxclassify` 非空 + 废案残骸 `wxclassify=0`）；残骸丢前置武学/心法要求，`activeZhaos`/`autoZhaoComb` 为空 | 官方基线如此；处理决策为保留数据、显示层区分「（旧版）」，不删不合并 | docs/26-skill-dead-duplicate-2026-10-25.md:75-112；docs/26-skill-dead-duplicate-2026-10-25.md:196；docs/34-client-incense-legacy-skill-2026-10-26.md:43-53 | 待决策 | 内容库按官方保留 16 组；按名查询/教学需优先正典 |
| G1-29 | 武学 | `initSkillMap()`/`initSkillZhaoRelation()` 用 `pairs` 遍历并无条件以 `skill.name` 覆盖索引，同名条目每次启动可能指向随机残骸 | 名字索引恒定优先正典条目，与遍历顺序无关 | docs/26-skill-dead-duplicate-2026-10-25.md:114-125 | 客户端侧 | 若 Go 有按名索引/匹配，需确定性且正典优先 |
| G1-30 | 武学/客户端载入 | 废案武学详情/主动技详情点开无反应：`ActiveSkillConf.lua` 把方法定义写在 `local ActiveSkillConf = {}` 之前 → 载入期 `attempt to index a nil value`，整个游戏载入异常，并触发「提交反馈→反馈已提交请关闭游戏」死循环 | `function Foo:bar()` 必须在 `local Foo={}` 之后；新增静态顺序检查守卫 | docs/28-skill-detail-load-crash-2026-10-25.md:13-44；docs/28-skill-detail-load-crash-2026-10-25.md:52-56 | 客户端侧 | 纯客户端载入顺序；内容/脚本打包需保留顺序检查 |
| G1-31 | 武学/崩溃 | 旧战斗表缺动画/音效字段，`getLegacyZhaoInfoRes()` 直接合成会触发 `BasicZhaoInfo:__init` 的 assert 崩溃 | 合成安全字段值；未投放时走安全回退 | docs/28-skill-detail-load-crash-2026-10-25.md:52；docs/28-skill-detail-load-crash-2026-10-25.md:58-67 | 客户端侧 | 战斗配置字段完整性校验 |
| G1-32 | 武学/战斗 | 废案招式进入新战斗会崩：`BasicFightSkill` 未过滤未投放招式（已补过滤），但普攻自动招式仍可能在 `BasicFightSkill`/`AutoAttackContext` assert；需在 `prepare` 阶段拦截或映射正典 | 战斗侧过滤未投放技能，界面仍可查看 | docs/28-skill-detail-load-crash-2026-10-25.md:53-54；docs/26-skill-dead-duplicate-2026-10-25.md:193-194；docs/34-client-incense-legacy-skill-2026-10-26.md:70-75；docs/34-client-incense-legacy-skill-2026-10-26.md:129-130 | 未修复 | 战斗模拟/技能准备必须过滤未投放技能，防客户端/服务端 assert |
| G1-33 | 武学/展示 | 废案武学详情演示图案与被动招式空白：旧详情 UI 在 `titalIndex==nil`（`wxclassify` 空）时隐藏演示区/被动区；新战斗链因 `autoZhaoComb` 0 行 assert；显示映射正典后恢复显示 4/2 特殊招式与演示 | 显示层映射正典 id，角色实际 id 不变 | docs/34-client-incense-legacy-skill-2026-10-26.md:39-68 | 客户端侧 | 技能展示字段（若 Go 下发）按正典映射 |
| G1-34 | 武学/师门 | 华山/隐居地公共师傅技能列表为空：`Npc.lua` 只建 `tSkills`（全表1000级），`TeacherSkillInfoViewModel→Role:skillSort()` 读 `self.skills` 为空 | `skillSort` 在 `skills` 为空时回退 `tSkills` | docs/43-xinshen-sect-teacher-2026-10-26.md:63-68 | 客户端侧 | 师傅教学列表读取真实技能字段（skills/tSkills 兼容） |
| G1-35 | 武学/师门 | 云龙心法等废案武学在华山点师傅无反应：①公共师傅技能列表空；②`Skill:getConsultInfo` 用 `role:getSkillLvLimit` 取突破上限，废案无 `skillBreakThrough` 条目返回 nil 提示「突破上限暂时无法确认」；另沈怀素（`npc05_37`）已在扩建退休、`fb05r51_1` 改为铁算盘（属主动退休非 bug） | 公共师傅对废案武学 `ownMaxLv=nil` 时按 `max(师父等级,角色等级)` 兜底，不直接拒绝 | docs/43-xinshen-sect-teacher-2026-10-26.md:1-8；docs/43-xinshen-sect-teacher-2026-10-26.md:65-88；docs/43-xinshen-sect-teacher-2026-10-26.md:109-110 | 已修复 | 废案武学请教上限兜底、师傅 NPC 映射 |
| G1-36 | 武学/师门 | 隐居地公共师傅 `tujian` 过滤判据把归一化后的 table 与 nil/"" 比较恒真 → 松风/灭绝师太同时教正典与同名废案；`Npc.lua` 已按名字去重优先正典，但 `wxclassify` 判据未改，守阁人 `dead` 仍教 0 门，172 条废案未真正可学 | 显示映射为老板选定方案；若要废案可学需单独修过滤并接受 6 个师门武馆变空 | docs/34-client-incense-legacy-skill-2026-10-26.md:51-53；docs/34-client-incense-legacy-skill-2026-10-26.md:63；docs/34-client-incense-legacy-skill-2026-10-26.md:70-73；docs/34-client-incense-legacy-skill-2026-10-26.md:131-133；docs/43-xinshen-sect-teacher-2026-10-26.md:108 | 未修复 | 师傅教学范围过滤与废案可学性需定案 |
| G1-37 | 武学/GM | GM「一键学会所有武学」写入 1524 条：`skillMap` 是 id+中文名双索引（770 真 id + 754 中文名 + 2 别名），GM 按钮拿表键当 skillId 写入；`setSkill` 守卫查同一双索引表放行；写入对象缺 `id` 字段导致 `getSkillArray` 排序 `Skill:getSkill(nil)` 断言失败 | 用值里的 `skill.id` 去重写入并带 `id` 字段（官方写法幂等只加 770） | docs/30-three-fixes-and-review-2026-10-25.md:24-106 | 已修复 | GM/存档写入必须校验技能 id 合法性、按真 id 去重 |
| G1-38 | 武学/存档 | 旧存档已有中文名重复武学脏条目（770+754=1524），且 `jibenqianjiao1/2` 别名键也被写入；需按 `skillMap[K].id ~= K` 判定清洗 | 提供旧存档清洗按钮；自创武学（`userid_xxx`）不受影响 | docs/30-three-fixes-and-review-2026-10-25.md:108-118；docs/30-three-fixes-and-review-2026-10-25.md:518 | 已修复 | 存档加载/GM 写入校验非法技能键并清洗 |
| G1-39 | 武学/GM | 批量写入武学存在存档风险，「一键学会所有武学」及专用静音实现已删除（2026-11-05） | 删除该 GM 入口；旧存档走清洗按钮 | docs/25-gm-skill-nolimit-2026-10-25.md:3；docs/30-three-fixes-and-review-2026-10-25.md:518 | 待决策 | 若 Go 提供类似一键功能需评估批量写档风险 |
| G1-40 | 师门 | 师门任务默认不同门，不先招门客就无法做任务 | 师门任务默认同门 | docs/24-source-in-git-2026-10-25.md:149 | 已修复 | 师门任务目标生成按同门过滤 |
| G1-41 | 师门/GM | GM 一键师门满级 + 最高名位，档位错配 | 档位字段与服务端状态对齐 | docs/24-source-in-git-2026-10-25.md:150 | 已修复 | 师门建设档位/名位字段与服务端一致 |
| G1-42 | 师门/商店 | 师门交易「立即刷新」无效：`_devote_rows` 用 `'devote-<sk>-<day>'` 固定按天种子，同一天重抽同一批；改为秒级 seed 换一批（价格仍 0 元宝，不重置已买次数） | 刷新需换一批商品；购买状态按 `bought` 记录 | docs/43-xinshen-sect-teacher-2026-10-26.md:34-57；docs/43-xinshen-sect-teacher-2026-10-26.md:111 | 已修复 | 师门交易刷新随机源必须变化；已购状态与刷新分离 |
| G1-43 | 武学/数值 | 武学等级仍受角色等级封顶（`getSkillLvWithRoleLvLimit`），GM 去限制开关未解除 | 官方规则存在；是否放开待决策 | docs/25-gm-skill-nolimit-2026-10-25.md:131 | 待决策 | 检查技能等级上限与角色等级关系 |
| G1-44 | 武学/数值 | 武学书页等级受 `skillBreakThrough.lua` 与角色等级 460 双重封顶；GM 仅放开书匣等级输入 | 书页封顶规则待决策是否新增 GM 开关（需改 4 处） | docs/35-bookbox-onekey-2026-10-26.md:29-32；docs/35-bookbox-onekey-2026-10-26.md:182 | 未修复 | 书页升级上限校验与官方一致 |
| G1-45 | 武学/师门 | 门派师傅无法请教：`Skill.lua` 的 `isPublicTeacher` 判定路径单一；`Role.lua` 的 `isHuashanPublicTeacher` 未同时识别直接字段与 `getAttr` | 多路径兜底判定公共师傅身份 | docs/24-source-in-git-2026-10-25.md:156-157 | 客户端侧 | 请教权限判定需兼容师傅标识字段/属性两种来源 |
| G1-46 | 家园/引导 | `jiayuantch==true` 时未回写「家园引导」标记，引导状态未完成 | 客户端据 `jiayuantch` 回写标记 | docs/24-source-in-git-2026-10-25.md:158 | 客户端侧 | 家园引导进度是否由服务端下发/保存 |
| G1-47 | 物品/书箱 | 梦境/棋局中 `self.Player` 是副本克隆，删除书箱操作若作用于克隆不会回写存档 | 删除走 `User:getRole():addItemCount(itemId,-n)`；检测 `self.Player ~= User:getRole()` 拒绝；赠送陪练隐藏按钮 | docs/35-bookbox-onekey-2026-10-26.md:11-20 | 客户端侧 | 物品删除服务端校验容器/角色归属并扣减规范档 |

---

## 三、地图 / 场景 / 活动内容（G1-48 ~ G1-60）

| 编号 | 模块 | 问题（现象 + 根因） | 官方规则 / 修复要求 | 来源 | main-reverse 状态 | Go 审查点 |
|:--|:--|:--|:--|:--|:--|:--|
| G1-48 | 地图/场景 | 首版改图后一进华山村卡住不能动、地图无法点击：新房间缺 `item1/item2` 地板/出口素材；NPC 定义字段仅 8 个（官方 20~35）导致初始化 nil；`mapAppearance`/`mapAppearanceIndex` 未同步 | 新房间补素材、NPC 用官方完整字段集、总览图同步 | docs/27-huashan-expand-2026-10-25.md:15-41；docs/27-huashan-expand-2026-10-25.md:170-174 | 已修复 | 地图/NPC 内容完整性校验（若 Go 生成或校验内容） |
| G1-49 | 地图/基线 | 第 14 轮把官方 `fb05_01~50` 全部改名，违反官方基线及「官方原来地图范围名字不得变动」要求；第 16 轮逐字还原官方 50 个房名 | 官方原有房间名逐字保持不变；仅扩展区可自定义并标注 | docs/29-huashan-rebuild-16-2026-10-25.md:13-24；docs/27-huashan-expand-2026-10-25.md:122-141；docs/30-three-fixes-and-review-2026-10-25.md:352 | 已修复 | 内容快照不得改动官方原文，差异需明确标为扩展 |
| G1-50 | 地图/场景 | 隐居地 NPC 全挤在 `fb05_51` 一房（37 师傅+7 商人）；改为每房 1~4 位、模板/门派零重复 | 实例 id 命名 `fb05r{房号}_1`，模板/实例/role 三级对齐 | docs/29-huashan-rebuild-16-2026-10-25.md:26-33；docs/27-huashan-expand-2026-10-25.md:28-33 | 已修复 | NPC 摆放/模板/房间引用一致性校验 |
| G1-51 | 地图/崩溃 | 华山村总览图名字段 103 ≠ `mapAppearanceIndex` 槽 102，客户端 `TotalMapUI.lua:353` 硬断言失败 → 卡在关卡加载动画、地图点不动；`d4643a7` 移动 `fb05_02` 后未删官方原位同名，且两个计数口径不同（index 按槽：`{a,b,c,d}` 占 1；appearance 按名字段） | 名字段数必须等于槽数；由同一房间列表生成两者并在生成端断言 | docs/30-three-fixes-and-review-2026-10-25.md:121-170；docs/30-three-fixes-and-review-2026-10-25.md:264-280；docs/29-huashan-rebuild-16-2026-10-25.md:33 | 已修复 | 总览图字段一致性校验（若 Go 生成/校验） |
| G1-52 | 构建/校验 | `fz_huashan_overview.py` 用扁平 id 计数不识别 `{...}` 分组，把官方 47名字/50id 的差 3 当基准，HEAD 差 2 时误判“比官方还整齐”而漏报 | 校验口径必须复刻客户端两段 Lua 逻辑（名字段 vs 槽） | docs/30-three-fixes-and-review-2026-10-25.md:160-170；docs/30-three-fixes-and-review-2026-10-25.md:413 | 已修复 | 工具校验口径与客户端解析保持一致 |
| G1-53 | 地图/场景 | 隐居地新增区连接边写成斜链单向（`54.up=53`/`55.down=54`），从隐居地西院（53）无指向 54 的边，新增区 13 间走不进去（只能总览图传送）；客户端 `Map:initRoomLink` 原样拷贝不做反向推导，边必须成对 | 双向水平链，从入口 `fb05_01` 可达全部新增间 | docs/30-three-fixes-and-review-2026-10-25.md:241-262 | 已修复 | 地图连通性检查：双向边、无孤岛/不可达 |
| G1-54 | 地图/NPC | 隐居地商人搬迁后保留旧教学字段（首版商人带着 16 个门派教学范围）、模板 `npc05_37/40/46/47` 撞名、7 位商人两份（隐居地+商坊） | 商人只保留业务字段 `baseId/canSale/saleList/canTalk/words/dsc`；模板/门派唯一 | docs/27-huashan-expand-2026-10-25.md:150；docs/30-three-fixes-and-review-2026-10-25.md:192-203 | 已修复 | 商人/师傅数据字段与唯一性校验 |
| G1-55 | 地图/布局 | 隐居地原为纯一条链（53←54←…←67，最长 14 跳）；第 19 轮改为中厅四向枢纽 + 东西镜像 + 中轴，最长 5 跳 | 允许空房改造 + 对称布局 | docs/32-huashan-symmetric-and-mansion-rooms-2026-10-25.md:9-71 | 已修复 | 内容布局参考（非缺陷） |
| G1-56 | 地图/引用 | 官方基线 `fb05_45/46/47` 有 4 个孤儿引用（`wabaorenwu1/6/12/19` 指向不存在的交互/NPC），属官方自身缺陷 | 保留官方基线，不擅改；校验时单独记录 | docs/29-huashan-rebuild-16-2026-10-25.md:104；docs/30-three-fixes-and-review-2026-10-25.md:422 | 未修复 | 引用完整性检查需区分官方既有缺陷并记录 |
| G1-57 | 地图/展示 | 隐居地总览图新增区按 7 个一行追加，官方全角空格手工对齐的美术效果在新增区偏移（不影响功能与可达性） | 低优先级美术整理 | docs/27-huashan-expand-2026-10-25.md:181-182 | 未修复 | 无 |
| G1-58 | 家园/房间 | 空房不能改造成豪宅专属特殊房间：客户端 `RoomRenovationLayer` 只收 `upgrade2==1`（另排除 005/011），服务端 `transform_room` 按 `upgrade2!=1` 拒绝；7 种豪宅房（筑心舫/聚义厅/玉露泉/水云间/太清台/翠微湖/昭阳轩）`upgradecost=0` 无入口 | 两端同名单放行 7 种（`upgrade2==0`）；仍禁屋外002/门前003/大门004/仓库005/卧室011；`admit=1` 每种最多1间 | docs/32-huashan-symmetric-and-mansion-rooms-2026-10-25.md:74-108 | 已修复 | `transform_room` 白名单与客户端一致，校验 `upgradecost`/`admit`/容量 |
| G1-59 | 地图/NPC | 隐居地师傅名按姓名池顺序分配，与门派未对应（只影响称呼） | 改 `NAME_POOL` 映射可后续调整 | docs/27-huashan-expand-2026-10-25.md:97-98；docs/27-huashan-expand-2026-10-25.md:180 | 未修复 | NPC 名称与门派映射一致性 |
| G1-60 | 地图/NPC | 4 位「一名教多门派」师傅（沈怀素 scope=basic、柳惊鸿 8 门派、莫听雨、司空拾遗）在扩建中退休 | 一门派一 NPC；师傅名与教学范围解耦 | docs/27-huashan-expand-2026-10-25.md:153-154；docs/29-huashan-rebuild-16-2026-10-25.md:28-33 | 已修复 | 教学范围与 NPC 映射（注意沈怀素已退休，见 G1-35） |

---

## 四、家园 / 家具 / 储物（G1-61 ~ G1-83）

| 编号 | 模块 | 问题（现象 + 根因） | 官方规则 / 修复要求 | 来源 | main-reverse 状态 | Go 审查点 |
|:--|:--|:--|:--|:--|:--|:--|
| G1-61 | 家园/崩溃 | 招仆人/门客后拆房或搬家进不去（卡加载界面）：`HomelandRoleUtil:checkRoleIsInRightRoom` 对 `currRoom=nil` 直接索引；服务端 `_rooms()` 只调 `build_user_map` 未套 `patch_maproom`，含已拆房 `fb311_10`，下发越界 `fjId`；客户端 `HomelandRoleTemplate` 无保护 | 选房依据与客户端同源（补 `patch_maproom`）；下发前过滤越界 `fjId`；搬家/换房后立即重排；客户端房间不存在跳过判定不崩 | docs/31-homeland-enter-crash-2026-10-25.md:8-96；docs/31-homeland-enter-crash-2026-10-25.md:107-117 | 已修复 | 家园房间集合生成与下发前 `fjId` 越界校验 |
| G1-62 | 家园/换房 | 换户型（`huxing001` = `fb319_*` 5间 vs `huxing005` = `fb311_*` 62间）房间 id 命名空间不重叠，旧 `fjId` 全部失效；`_rooms()` 取空时 `not ids` 分支保留旧 `fjId` 同样越界崩 | `revalidate_rooms` 在 `move_home_land`/`migrate_home` 后立刻按新家房间集合重排 | docs/31-homeland-enter-crash-2026-10-25.md:93-96；docs/31-homeland-enter-crash-2026-10-25.md:113 | 已修复 | 换房/升级户型时重排居民与家具的房间引用，校验无越界 |
| G1-63 | 家园/设计 | 家园设置与初始地契硬绑定：`fq_by_mid` 兜底 `default`（首次登记永久当默认）再硬编码 `yangzhou001`；房间改造账本按房间 id 主键，换房契整套补丁失效；地皮 `_pick_dp` 由房契推 | 玩家真实房契状态优先于兜底；账本/地皮解析不因映射缺失回退初始契 | docs/31-homeland-enter-crash-2026-10-25.md:161-198 | 未修复 | 房契映射兜底策略、账本主键、地皮解析优先级 |
| G1-64 | 家园/连接 | 拆房后父房 `left/right/up/down` 仍指向已拆房间 → 客户端 `map.room[目标]` nil 索引；`patch_maproom` 末尾需只保留目标在下发集合内的方向键 | 房间删除后清理所有悬空连接并打日志 | docs/31-homeland-enter-crash-2026-10-25.md:203-214 | 已修复 | 房间删除后连接边裁剪，下发前无悬空引用 |
| G1-65 | 家园/换房 | `migrate_home` 原样 `deepcopy` 旧户型 `rooms` 改造账本进新家，房间 id 打不中且扩建房父房不存在；新增 `_prune_rooms_for_new_layout` 按新房型过滤 | base 房间 rid 必须在新房型；`ext=1` 连接目标须落在保留房，否则按孤儿丢弃 | docs/31-homeland-enter-crash-2026-10-25.md:215-225 | 已修复 | 家园迁移按新房型剪枝改造账本/扩建房 |
| G1-66 | 家园/家具 | 家具路径 `_map_rooms` 只追加扩建房不剔除已拆房 → 家具挂已拆房，`initFurniture→addRoomRole(fjId)` nil 索引（且先于 roomperson 执行）；改走 `patch_maproom(persist=False)` | 家具/仆人共用同一房间集合规则；只读查询不写盘 | docs/31-homeland-enter-crash-2026-10-25.md:227-236 | 已修复 | 家具下发前房间集合校验，只读查询不产生副作用 |
| G1-67 | 家园/存档 | 历史存档 `fq.status=1`（已搬入）但 `dpId=null`，源于早期搬家只写地皮账不写存档 `fq`；当前 `move_home_land` 会补写 `dpId`，再搬可自愈 | 搬家同时写地皮账与存档 `fq`；历史数据迁移 | docs/31-homeland-enter-crash-2026-10-25.md:136-147 | 未修复 | 搬家同时写地皮账与存档 fq；历史脏数据检测/迁移 |
| G1-68 | 家园/经济 | 家园大门/对联扣费逻辑错误：原逻辑扣光余额仍返回“成功”；改为按表价扣费 | 按表价扣费，余额不足明确拒绝 | docs/24-source-in-git-2026-10-25.md:140 | 已修复 | 家具购买/改造必须原子扣费，余额不足拒绝 |
| G1-69 | 家园/协议 | 家园 `map_extra` 下发通道缺失、房间行缺 `mid`、门房缺常驻 `door001` | 补齐下发字段与固定门房 | docs/24-source-in-git-2026-10-25.md:140 | 已修复 | 家园下发字段完整性（map_extra/mid/door001） |
| G1-70 | 家园/协议 | 家园开放开关 `get_home_switch` 未写 `jy_open_state.json`，登录据此开放家园失败 | 开关状态持久化并在登录时下发开放状态 | docs/24-source-in-git-2026-10-25.md:132 | 已修复 | 家园开启状态持久化与登录下发 |
| G1-71 | 家园/奖励 | `get_shenshi_reward` 写 `homeland_person` 死代码里那份 `shenshi_status`，真正生效的 `homeland_land` 那份未写（应 `shenshi_status=3`） | 奖励状态写生效账本 | docs/24-source-in-git-2026-10-25.md:135 | 已修复 | 神石（shenshi）奖励状态账本一致性 |
| G1-72 | 家园/搬家 | `move_home_land` 不识别背包里的地契物品 `dq_<dpId>` | 搬家需校验并消耗背包地契 | docs/24-source-in-git-2026-10-25.md:136 | 已修复 | 地契物品识别、消耗与搬家校验 |
| G1-73 | 家园/地皮 | 地皮开奖后领契/退票窗口缺失；压价分支白送 `bid_state` | `CLAIM_WINDOW=3 天`；压价分支不再白送 `bid_state` | docs/24-source-in-git-2026-10-25.md:137 | 已修复 | 地皮竞价状态机、领契/退票 3 天窗口 |
| G1-74 | 家园/地税 | 地税行为：改为只展示不扣费、欠税收地默认关闭 | 待老板拍板是否扣费/收地 | docs/24-source-in-git-2026-10-25.md:138 | 待决策 | 地税计算、欠税回收开关与展示口径 |
| G1-75 | 家园/雇员 | `_find_emp` 匹配雇员不全（缺 `extra` 字段匹配/单人兜底）；扩展匹配 `extra` + 单人兜底 + 诊断日志 | 雇员匹配需覆盖扩展字段并兜底单人场景 | docs/24-source-in-git-2026-10-25.md:139 | 已修复 | 雇员查找匹配逻辑与兜底 |
| G1-76 | 储物/经济 | 储物箱原实现假持有（`get_storage_box` 固定返回前 6 档）、`buy_storage_box` 不记持有列表、客户端只本地加 `ckLimit` → 重登盒子列表还原/对不上、再买按错误现有箱子算差量重复加容量 | 持有列表按用户落盘（最多 6 个）、合法 id 归一化、初始为空 | docs/40-storage-box-sync-2026-10-26.md:8-52 | 已修复 | 储物箱持有持久化、容量计算与数量上限 |
| G1-77 | 储物/经济 | 买储物箱接口问题：新 id 用 `HAS_MAX_STORAGE_BOX+1` 撞号；可替换成更小容量；缺 6 个上限校验 | id = 现有最大 id+1；只允许同容量或更大；先扣银票再写列表再同步 `ckLimit` | docs/40-storage-box-sync-2026-10-26.md:46-52 | 已修复 | 储物箱购买校验、替换方向与扣费顺序 |
| G1-78 | 储物/协议 | `ckLimit` 重登被客户端旧档打回（服务端抬到 502、客户端本地 500 上传覆盖）；`save_upload`/`save_download` 需 `_storage_box_bonus`/`_apply_storage_ck` 只抬不降 | 收档/下发合并储物箱容量，只增不减，不覆盖 GM 扩容/仓库等级 | docs/40-storage-box-sync-2026-10-26.md:54-71 | 已修复 | 收档/下发合并储物箱容量（max 语义） |
| G1-79 | 家园/家具 | 香炉/固定设施可购买但放下后无法回收：`shouqi=0` 固定设施（20件）被鲁班余全量上架、服务端不校验 `shouqi`；客户端 `FunitureTemplate` 只对 `shouqi==1` 挂收起，`remove_furniture` 拒 `shouqi=0` | `itype=23/25/26` 已付款（`furn_paid`）放行；调息室内置未付款仍拒；本地未登记香炉 `paid=false` 仍不可收（防造物） | docs/34-client-incense-legacy-skill-2026-10-26.md:8-36；docs/39-homeland-furniture-2026-10-26.md:136-138 | 已修复 | 家具回收白名单、`furn_paid` 付款标记与防复制边界 |
| G1-80 | 家园/商店 | 20 件固定设施仍出现在家具商货架（鲁班余 462→442、城市家具商货架同步过滤） | `shouqi=0` 固定件不应售卖（官方无售卖入口） | docs/34-client-incense-legacy-skill-2026-10-26.md:29-30；docs/39-homeland-furniture-2026-10-26.md:136 | 已修复 | 货架生成时过滤固定设施（可从 `familylist` 现算） |
| G1-81 | 家园/家具 | 香炉等 `fid` 复用导致“收一次凭空多一件”：删除家具时须同步 pop `furn_paid`，`_new_fid` 把 `furn_paid` 残留键算占用 | 家具删除/改造/查询同步清理 `furn_paid` | docs/34-client-incense-legacy-skill-2026-10-26.md:28 | 已修复 | 家具唯一 id 分配与残留键清理 |
| G1-82 | 家园/数据 | 家具数据异常：`春归茶几` 缺 `special` 字段；`损坏的假人`（`jiaren999`）`special=N` 但 `itype=24`（功能件标记不完整） | 官方数据如此，保留基线并标注；不猜测补写 | docs/39-homeland-furniture-2026-10-26.md:14；docs/41-furniture-functional-highgrade-2026-10-26.md:5 | 未修复 | 内容库按官方基线保留并标注异常，不篡改 |
| G1-83 | 储物/经济 | 储物箱遗留：价格按容量线性推算非官方价；无卖出/取下接口；`cwItems` 仍是遗留空字段（界面实际读 `ckitems`/`ckLimit`） | 是否按官方价、是否加卖出接口待决策 | docs/40-storage-box-sync-2026-10-26.md:118-124 | 待决策 | 储物箱定价表与取出/替换接口补齐决策 |

---

## 五、商店 / 经济 / 货币 / 物品 / 活动（G1-84 ~ G1-101）

| 编号 | 模块 | 问题（现象 + 根因） | 官方规则 / 修复要求 | 来源 | main-reverse 状态 | Go 审查点 |
|:--|:--|:--|:--|:--|:--|:--|
| G1-84 | 背包/经济 | 背包升级真实档位按 state 猜导致被降级；改为以存档格数为准 | 升级档位由存档实际容量推导，不猜 | docs/24-source-in-git-2026-10-25.md:127 | 已修复 | 背包/仓库升级档位从存档实际容量推导 |
| G1-85 | 背包/经济 | `upgrade_user_bag` 的 type=1/2/3/5 各有独立表/币种/state 键（神兵携带=把数、神兵拥有=档位语义不同），缺元数据导致错配；补 `_UPGRADE_KINDS` | 四种升级类型字段/币种/语义对齐 | docs/24-source-in-git-2026-10-25.md:128 | 已修复 | 四种背包升级类型的表、币种、state 键与语义 |
| G1-86 | 隐脉/经济 | 隐脉养真丹 GM 改后功能不变：`meridian._ygpill_count/_ygpill_spend` 把模块 `_ic` 当函数调用 TypeError 被吞，读余额回退镜像 `ygpill`（旧999），GM 却写 `items_state` 真账本；加速应先扣真账本成功再减 `finishTime`；`YGPILL_INIT` 999→0 | 真账本为准、扣费与减时间原子、镜像只写不读 | docs/24-source-in-git-2026-10-25.md:129；docs/33-server-three-fixes-2026-10-26.md:10-29 | 已修复 | 养真丹读/扣真账本，加速扣费原子性，禁用旧镜像值 |
| G1-87 | GM/经济 | GM `test_currency` 不支持 `action=set`，加钱后未即时推钱包 | GM 货币改动即时同步钱包 | docs/24-source-in-git-2026-10-25.md:130；docs/24-source-in-git-2026-10-25.md:161 | 已修复 | GM 货币写入即时同步钱包账本 |
| G1-88 | 经济/协议 | 钱包对账未挂到上传/主下发/回退下发；`reconcile_wallet_from_role` 只增不减 | 上传、主下发、回退下发三处挂对账，只增不减 | docs/24-source-in-git-2026-10-25.md:134；docs/24-source-in-git-2026-10-25.md:142 | 已修复 | 钱包与角色存档对账（只增不减，三处路径） |
| G1-89 | 商店/客户端 | 客户端 `Bag.lua`/`WareHouse.lua` 的 `checkCanUpgrade()` 本地读 `role.money=0`（与钱包不同步）误报「货币不足」；移除本地拦截，由服务端判定 | 客户端不本地拦截升级，服务端明确余额拒绝 | docs/24-source-in-git-2026-10-25.md:160 | 客户端侧 | 服务端升级接口需返回明确余额不足错误 |
| G1-90 | 拳脚/经济 | 拳脚 GM 写只读镜像：真实账本分裂 `fist_main_state`（accpoint/reflectExp/branchExp/guaji/tasks/flags）与 `fist_liangong_state`（feelPoint/characterPoint/techLv/charInUse/charUnused/currPageIndex/pageReset/talentPage）；GM 直接写 `fist_main` 同名键没人读；`_apply_awards`/`activities._fist_add_resource` 的 `characterPoint` 也写错 | GM helper 全部改写真账本 FL；`items_currency._ep_add_item_count` 对 accpoint/characterPoint 特判转发；镜像同步 | docs/33-server-three-fixes-2026-10-26.md:31-61 | 已修复 | 拳脚两本账字段归属与读写一致性（GM、奖励、活动） |
| G1-91 | 拳脚/协议 | `talentPage` 全仓无游戏读者，`get_talent_page_count` 服务端未实现；补端点，`get_talent_info`/`switch_talent_page` 用 `max(配置10页, talentPage)` 上限 12 | 协议端点补齐、页数上限一致 | docs/33-server-three-fixes-2026-10-26.md:42；docs/33-server-three-fixes-2026-10-26.md:55-56 | 已修复 | 天赋页协议端点与页数上限 |
| G1-92 | 拳脚/崩溃 | 拳脚 `branchInfo` 未只放本分支特性且缺 `techLv` 的技巧导致客户端 `tech:getLevel()` nil 崩；按 Lv1 行判类型补齐 | 返回数据结构完整，未写等级时补齐 | docs/33-server-three-fixes-2026-10-26.md:57-58 | 已修复 | 拳脚信息接口数据结构完整（防 nil） |
| G1-93 | 拳脚/状态 | `reset_fist_technique` 未把 `pageReset`/退回感悟点/清空技巧同步 FL；GM 写回技巧等级后未清 `cleared` 记录导致 `get_fist_info` 仍隐藏该技巧 | 重置/回档同步 FL；GM 写回等级清 `cleared` | docs/33-server-three-fixes-2026-10-26.md:59-61 | 已修复 | 拳脚重置/回档/cleared 状态一致性 |
| G1-94 | 商店/商品 | 服务型商品（加工/改名/快速结束/江湖狂欢）离线不可见/不可买：`LOCAL_SERVICE_GOODS` + 两个 goods 入口短路；`shop_store` 补 `SERVICE_GOODS` | 服务型商品离线显示并走服务端结算 | docs/24-source-in-git-2026-10-25.md:143；docs/24-source-in-git-2026-10-25.md:159 | 已修复 | 服务型商品服务端结算与服务清单 |
| G1-95 | 商店/商品 | 拜访商人消费型商品（bf*）缺失/元宝付法未实现；`shop_store` 补消费型商品与元宝支付 | 补齐拜访商人商品与币种 | docs/24-source-in-git-2026-10-25.md:144 | 已修复 | 拜访商人商品类型、币种与扣费 |
| G1-96 | 商店/经济 | `content_fill` 的 `saleList` 分支币种原硬写碎银；改用 `displaycurrency`；`_NPC_KIND_HINTS` 身份收敛 | 货架币种取 `displaycurrency` 字段 | docs/24-source-in-git-2026-10-25.md:145 | 已修复 | 货架生成币种来自 `displaycurrency`，NPC 身份归类收敛 |
| G1-97 | 商店/内容 | `content_fill._npc_name_of` 路径拼成 `RES/script/map` 而实际为 `RES/map/mapRole`，NPC 名称解析从未生效 | 修正内容表读取路径 | docs/24-source-in-git-2026-10-25.md:146 | 已修复 | 内容读取路径正确性（`mapRole` 表） |
| G1-98 | 商店/内容 | 城市家具商货架（24 件家具@银票）、门派商本派四档残页未生成（`_identity_shelf` 缺失） | 按 NPC 身份生成对应货架 | docs/24-source-in-git-2026-10-25.md:146 | 已修复 | 各身份商人货架生成规则 |
| G1-99 | 商店/经济 | `buy_npc_goods` 只校验不扣费；改为服务端 `add_currency` 真扣费，余额不足明确拒绝 | 购买必须服务端真扣费，原子结算 | docs/24-source-in-git-2026-10-25.md:147 | 已修复 | 商店购买服务端原子扣费与余额校验 |
| G1-100 | 商店/经济 | 铸剑谷干将（锻材+燃料 26 件）/莫邪（淬材 22 件）缺批量购买；服务端补批量购买，客户端 `MapBagLayer` 走服务端结算 | 批量购买服务端结算与扣费 | docs/24-source-in-git-2026-10-25.md:148；docs/24-source-in-git-2026-10-25.md:163 | 已修复 | 批量购买接口、清单与扣费原子性 |
| G1-101 | 登录/协议 | 登录未下发 `arsenal_level`（把数）/`weaponhold_level`（档位），与背包升级 type 语义对应 | 登录响应下发神兵携带/拥有档位 | docs/24-source-in-git-2026-10-25.md:133 | 已修复 | 登录响应下发神兵携带/拥有档位并与存档一致 |

---

## 六、神兵 / 锻造（G1-102 ~ G1-113）

| 编号 | 模块 | 问题（现象 + 根因） | 官方规则 / 修复要求 | 来源 | main-reverse 状态 | Go 审查点 |
|:--|:--|:--|:--|:--|:--|:--|
| G1-102 | 神兵/GM | GM 一键神兵只写数量 record、无实体（缺材料/属性/特性）；必须按 bType 从客户端表生成完整实体：寒铜金精 `duanzaocailiao17`（400级最高）、damage 460、`godweaponAttrRepair` 硬度/韧度/重量/特性上限、`effctNum=300`、`weaponSpecials` 0/100/200 三档特性、`wanhaodu=120`、`cuilianCount=300`、`status=3`/`canEquip=1`；缺模板 5 类（长刀/长棍/战戟/长鞭/链枷）用 `duanzaocailiao17` 行；id 用 `weapon_gm_01..26`（避免被 `forgeCount` 解析）；同步写 `items` 占位并保持 `_ItemOnlyId` 不撞号 | 28 类可锻造 bType 去古琴/笛子 = 26 类；实体字段照 `ShenBingDuanZao.transOldShenBingToNewShenBing` 结构 | docs/35-bookbox-onekey-2026-10-26.md:66-84；docs/36-shenbing-entity-limit-2026-10-26.md:4-8；docs/36-shenbing-entity-limit-2026-10-26.md:30-55；docs/37-shenbing-data-2026-10-26.md:196 | 已修复 | 神兵实体生成/字段校验、26 类覆盖与模板来源、id 分配防撞 |
| G1-103 | 神兵/存档 | 神兵“看不到”有两层根因：①两本账（`shenBingItems` 本体 + `items` 里 `type=神兵` 占位）；`fz_api/shenbing.py._save_path` 按请求头 `uuid/userid` 算出不存在的存档回 0 把，触发客户端 `ShenBingRepair` 删条目；②客户端 `Role:repairUserData()`/`ShenBingRepair` 反查不到本体时 `remove` 背包占位并写回存档，`ShenBingWareHouse`/`NewShenBingLayer` 只看占位 → 仓库空、锻造面板隐藏。修复：`_save_path` 用 `role_data.canonical_path()`；客户端修复链先认本体；仓库改从本体取 | 服务端下发与客户端修复链都以 `shenBingItems` 本体为准，占位缺失不删本体 | docs/35-bookbox-onekey-2026-10-26.md:158-175；docs/36-shenbing-entity-limit-2026-10-26.md:10-26；docs/36-shenbing-entity-limit-2026-10-26.md:75-84 | 已修复 | `get_user_shenbings` 读规范存档，本体与背包占位一致；修复链不得误删 |
| G1-104 | 神兵/数值 | 神兵持有上限 99→500：新增 `gm_shenbing_limit` 写 `bagShenBingNumLimit`/`shenBingNumLimit`（1..500）；客户端 `godweaponCarry.lua` 只有 1..6 档，`ShenBingWareHouse:getLevelByLimit` 遇 500 `error("当前神兵携带上限异常")`，改为表外当满级、`getCostByLimit` 回 0 | 上限夹在 1..500；客户端不因超表报错 | docs/36-shenbing-entity-limit-2026-10-26.md:58-72 | 已修复 | 神兵上限字段、上下限夹取与升级表边界处理 |
| G1-105 | 神兵/登录 | 登录保底逻辑把神兵上限强制为 99，会把设到 500 的号打回；改为 `max(99, min(存档值, 500))` | 老档至少 99，合法高上限不被覆盖 | docs/36-shenbing-entity-limit-2026-10-26.md:64-65 | 已修复 | 登录保底不覆盖玩家合法上限 |
| G1-106 | 神兵/数值 | 神兵伤害固定 460：客户端 repair 会把 462..`hurtCanMax`（各兵器 515~547）打回 460，想更高需同时改 repair 逻辑；官方属性上限见 `godweaponAttrRepair` | 伤害上限表为官方基线；是否取消 repair 打回待决策 | docs/36-shenbing-entity-limit-2026-10-26.md:149；docs/37-shenbing-data-2026-10-26.md:163-196 | 待决策 | 神兵属性上限与 repair 规则对齐；服务端校验伤害合法区间 |
| G1-107 | 锻造/功能 | 锻造知识不是独立技能而是登录按 `literaryBox` 每本图谱研读等级与 `forgeKnowledges.level` 阈值算；原版 GM `fillLiterary` 只收 `type=书籍/毒术书籍`，44 本 `type=锻造图谱` 一本没进书匣，图谱永远解锁不了 | 44 本图谱写书匣并研读等级到 1000（exp=15,000,001）+ 锻造技术/读书识字 1000；知识缓存重建 | docs/38-forge-atlas-edit-2026-10-26.md:11-39 | 已修复 | 锻造知识计算、书匣类型兼容与技能等级 |
| G1-108 | 神兵/展示 | 神兵描述改 `desc` 无效（`ShenBingDesc` 按 `typeDesc`+重量/硬度/韧度现算）；特效随便填文本会 `getEffctOne/Two/Three` assert；新增 `gmDesc`/`gmEffct1..3` 展示字段，合法 `specialXXX` 才写战斗字段 | 展示字段与战斗字段分离，登录 repair 不碰 `gmEffct*` | docs/38-forge-atlas-edit-2026-10-26.md:53-81 | 已修复 | 神兵描述/特效展示字段与战斗字段分离，防 assert |
| G1-109 | 神兵/存档 | 客户端旧存档上传会覆盖服务端 `gmDesc`/`gmEffct*`（`save_upload` 照单全收）；新增 `role_data.merge_gm_shenbing_fields` 收档合并保留旧 GM 字段（客户端已有新值优先） | 收档合并按神兵 id 保留 GM 字段；旧档无的键不复活 | docs/38-forge-atlas-edit-2026-10-26.md:184-197 | 已修复 | 收档合并策略（GM 字段保留、客户端新值优先） |
| G1-110 | 神兵/客户端 | 神兵描述/特效保存后列表/仓库不自动重绘，需退出重进或重开详情才可见 | 低优先级 UX | docs/38-forge-atlas-edit-2026-10-26.md:209 | 未修复 | 无 |
| G1-111 | 神兵/背包 | 一键神兵直接写背包未检查背包容量，满包号可能溢出 | 发物品前校验背包/神兵容量 | docs/35-bookbox-onekey-2026-10-26.md:184 | 未修复 | 发放物品前校验背包容量与神兵上限 |
| G1-112 | 神兵/GM | 一键神兵重复点击按模板重置，会覆盖改名/额外淬炼（玩家自己锻造的神兵不受影响） | GM 模板刷新覆盖策略需说明/确认 | docs/36-shenbing-entity-limit-2026-10-26.md:145 | 待决策 | GM 覆盖策略与玩家自锻保护 |
| G1-113 | 神兵/客户端 | 神兵主面板右上「更换默认/更换武器」按钮在 MuMu 上 adb 点击无响应；可用路径为 神兵→淬炼→右上「更换默认」→收纳袋（同一 `ShenBingWareHouseLayer`） | 待真机确认玩家手动点击是否正常 | docs/36-shenbing-entity-limit-2026-10-26.md:126-129 | 待决策 | 无（客户端 UI/输入坐标） |

---

## 七、其他 / 隐脉 / 书箱（G1-114 ~ G1-117）

| 编号 | 模块 | 问题（现象 + 根因） | 官方规则 / 修复要求 | 来源 | main-reverse 状态 | Go 审查点 |
|:--|:--|:--|:--|:--|:--|:--|
| G1-114 | 隐脉/客户端 | 一键开启隐脉后登录/传承时 `deleteHMBuffByNodal` 会删 84/152 条带 `deleteCondition` 的玄络并清空全部窍关 `buffId`，导致“全开”白做；客户端在 `GM_隐脉全开` 标记存在时短路 `isUnlocked()`/`deleteHMBuffByNodal()` | 全开状态下跳过官方删除条件清理；保留 `buffId` 调脉 | docs/35-bookbox-onekey-2026-10-26.md:49-54；docs/35-bookbox-onekey-2026-10-26.md:183 | 客户端侧 | 隐脉状态字段、删除条件校验（若 Go 维护隐脉数据） |
| G1-115 | 隐脉/存档 | 一键隐脉依赖角色 `_flags["GM_隐脉全开"]`；若清掉标记，下次登录按官方规则删 84/152 条玄络并清空调脉，需重新点一键；隐脉成功回调还需立即 `setFlag` 否则面板不当场初始化 | 全开状态持久化；回调写标记 | docs/35-bookbox-onekey-2026-10-26.md:146-149；docs/35-bookbox-onekey-2026-10-26.md:183 | 未修复 | 隐脉全开状态持久化与登录不被打回 |
| G1-116 | 书箱/数值 | 书匣等级原写死 1000（`BookLiterary:getExp` 无硬上限）；改为可输入目标（3000/5000），藏书评分/排行随之上涨；书页等级仍受角色 460 封顶（见 G1-44） | 书匣可设置目标等级；书页封顶另议 | docs/35-bookbox-onekey-2026-10-26.md:22-32 | 已修复 | 书匣/书页等级上限规则与评分计算 |
| G1-117 | 书箱/物品 | 书箱缺少逐项删除功能；后加删除按钮（走 `User:getRole():addItemCount(-n)`，梦境克隆拒绝，赠送陪练隐藏，二次确认）；删除不可恢复、无回收/补偿，关键任务页（`shuye93`、长生诀）未做白名单保护 | 逐项删除需二次确认；是否加任务页保护/回收待决策 | docs/35-bookbox-onekey-2026-10-26.md:11-20；docs/35-bookbox-onekey-2026-10-26.md:181 | 已修复 | 书箱物品删除服务端校验并扣减规范档；关键物品保护策略 |

---

## 统计

| 模块 | 条数 | 编号范围 |
|:--|--:|:--|
| 通用 / 存档 / 协议 / 构建链路 | 23 | G1-01 ~ G1-23 |
| 武学 / 师门 / 技能 | 24 | G1-24 ~ G1-47 |
| 地图 / 场景 / 活动内容 | 13 | G1-48 ~ G1-60 |
| 家园 / 家具 / 储物 | 23 | G1-61 ~ G1-83 |
| 商店 / 经济 / 货币 / 物品 / 活动 | 18 | G1-84 ~ G1-101 |
| 神兵 / 锻造 | 12 | G1-102 ~ G1-113 |
| 其他 / 隐脉 / 书箱 | 4 | G1-114 ~ G1-117 |
| **合计** | **117** | **G1-01 ~ G1-117** |

> 后续步骤：按本表逐项对 Go 服务端（`F:\Projects\ff-go-backend`）审查，优先关注 `未修复` / `待决策` 与 `Go 审查点` 标注为服务端逻辑的条目。
