# 域 C（家园/社交/师门/门派）修复记录

## 统计

- 评估缺陷条目：**56**（`domain-C.md` 中 53 条「存在缺陷」+ 3 条「无法确认」；已对齐 101 条、不适用 47 条按报告口径保留，未逐条展开）
- 已修复：**35**
- 记录-待决策：**2**
- 记录-不确定：**5**
- 待他域处理：**14**
- 暂缓：**0**
- 测试结果：
  - `go test ./internal/modules/homeland ./internal/modules/social ./internal/modules/tasksystem ./internal/modules/contentfill ./internal/modules/shop ./internal/modules/mapshop -count=1` → **201 passed, 0 failed**
  - `go build ./...` 通过
- 内容快照：本次未修改 `assets/*.json`、`extensions/*.json` 与 `contentmeta/manifest.json`。
  - `go run ./tools/contentpack -check` → OK（102 files）
  - `go run ./tools/contentgen -check` → 既有遗留失败（8 个快照缺 recipe/gap，首个 `shop/assets/devote_items.json`），与本次改动无关。
- 备注：工作树已有其他工作流/前序修复波的未提交改动，本次均在其基础上叠加，未回退；未执行 git commit。
- 架构要点：
  - `social.SendGift` / `UpdateIntimacy` / `AddPrestige` 改为 `roledata.InTransaction`（发送人+收礼人角色档 + `wallet.CreditInTx` 同事务），送礼物/声望/亲密度均由服务端重算并截断；不再采信客户端上行增量。
  - `tasksystem` 收敛师门指派为唯一 `_tasksystem.zhipai` 账（新增 `add_zhipai_task_record` / `get_zhipai_task_record`，与 `get_zhipai_task_reward` 共用；指派记录镜像到被指派人角色档，元宝费用先扣失败可退款）。
  - `homeland` 写接口补可选 `ver` 乐观锁 + 30 秒请求重放缓存（`_homeland.replays`），元宝扣款与角色档同 SQLite 事务；`get_client_data`/`get_ckitems_list_by_uid` 收敛到 `economy.WarehouseView` 单账。
  - `contentfill` 移出指派端点避免双账，`speed_up_teacher_task` 去 UnixNano 幂等键（客户端键优先，否则按秒分桶）。

## 变动文件（仅本域）

- `internal/modules/social/{social.go,service.go,state.go,content.go,module.go,teacher.go,doc.go,social_test.go,domain_c_fixes_test.go}`
- `internal/modules/tasksystem/{state.go,peers.go,menpai.go,module.go,zhipai_record.go,zhipai_record_test.go,testutil_test.go,doc.go}`
- `internal/modules/contentfill/{module.go,handlers.go,state.go,request.go,service_teacher.go,handlers_test.go,doc.go}`
- `internal/modules/homeland/{state.go,service.go,furniture.go,store.go,extension.go,land.go,person.go,life.go,module.go,doc.go,handler_test.go,review_fixes_test.go,domain_c_fixes_test.go}`

## 逐项处理表

| 编号 | 处理 | 改动文件 | 说明 |
|:--|:--|:--|:--|
| G0-85 | 已修复 | internal/modules/homeland/furniture.go; handler_test.go; domain_c_fixes_test.go | `upload_map_extra` 按 `home.json` 大门 `doorcost`/对联 `cost` 服务端算价并校验 id，拒绝未知/零价与未知属性，不再采信客户端 `point`；`collectScore` 免费保留；补 ver/replay。 |
| G0-91 | 已修复 | internal/modules/homeland/furniture.go; doc.go; domain_c_fixes_test.go | 地税统一改银票（单机无元宝来源，官方 PHP 为 yuanbao，已在 doc.go 标注单机扩展）：缴费/默认事务/文本均按 yinpiao，补扣款币种断言测试。 |
| G3-49 | 待他域处理 | — | 根因在非本域模块: economy/handler.go:227-232; economy/service.go:350-420（`add_currency_number(guajiTask)` 未解析 record_id、无幂等键）。 |
| G3-52 | 待他域处理 | — | 根因在非本域模块: economy/service.go:350-420; economy/handler.go:227-232（guajiTask 无幂等键，重复领取 prestige/yinpiao）。 |
| G4-139 | 已修复 | internal/modules/homeland/{furniture.go,store.go,extension.go,land.go,service.go,state.go}; handler_test.go; domain_c_fixes_test.go | 家园扣费写接口（transform/upload_map_extra/restore/update_home_attr/buy_homeland/upload_furniture_extra）补可选 `ver` 乐观锁（errcode -1 + data.ver）与 30 秒请求重放缓存；回执随角色档同事务落盘。 |
| G7-343 | 已修复 | internal/modules/homeland/{furniture.go,store.go,extension.go,land.go,service.go,state.go}; domain_c_fixes_test.go | 同 G4-139，并覆盖 extension_room/rename_home/move_home_land/house_store_list refresh 的 ver 与确定性元宝幂等键；补 transform/buy_homeland 重试只扣一次测试。 |
| G7-67 | 已修复 | internal/modules/social/{social.go,service.go,state.go,content.go}; social_test.go; domain_c_fixes_test.go | `send_gift` 服务端按 fgTemplate 门派礼物表+种子重算亲密度/声望并截断（每日 120 / 总 20000 / 每日声望 500），不采信上行 addIntimacy/addPrestige；扣送礼人背包；05:00 日切；角色档与钱包同事务。 |
| G7-384 | 已修复 | internal/modules/social/social.go; domain_c_fixes_test.go | `add_user_prestige` 拒绝负值、按每日上限 500 截断入账并回 upper；`send_gift` 声望走同一每日额度；状态与钱包同事务。 |
| G7-258 | 已修复 | internal/modules/contentfill/{service_teacher.go,request.go,handlers.go} | `speed_up_teacher_task` 移除 UnixNano 幂等键：优先客户端 `request_id/order_id/record_id/nonce/trans_id`，缺省按秒分桶去重连点/同秒重试（跨秒真幂等仍依赖客户端键）。 |
| G7-381 | 已修复 | internal/modules/social/social.go; domain_c_fixes_test.go | `send_gift` 校验持有并扣减送礼人背包、校验 num 上限（99）与下限，禁止自送；补背包不足/超量/自送测试。 |
| G7-440 | 待他域处理 | internal/modules/homeland/furniture.go; handler_test.go | 已修读取侧：`get_client_data(xuanbingdong/cangyige)` 与 `get_ckitems_list_by_uid` 改读 `economy.WarehouseView` 单账并按 uid 解析/越权回空列表；`upload_client_data` 仍写 legacy `_homeland.storage`，需 economy 提供不校验背包的仓库导入 API 才能完全收敛（economy/warehouse.go:56-159）。 |
| G0-74 | 记录-待决策 | — | 老农固定种子/绿肥货架缺官方 merchant/货架数据（`shop/assets/catalog.json` 无 zhongzhi/lvfei，template/game-data 未检出官方可证明配置），不能自造；见域 B G0-76 同类结论。 |
| G0-92 | 已修复 | internal/modules/homeland/service.go | `claimWindow` 由 7 天改为 3 天，与地契寿命及 worldmap 3 天窗口一致（land_test 使用常量自动覆盖）。 |
| G1-73 | 已修复 | internal/modules/homeland/service.go | 同 G0-92。 |
| G2-134 | 已修复 | internal/modules/tasksystem/{zhipai_record.go,module.go,doc.go}; zhipai_record_test.go; internal/modules/contentfill/{module.go,handlers.go,state.go,service_teacher.go,doc.go} | 师门指派记录/领奖合并到唯一 `_tasksystem.zhipai.records`；contentfill 移除重复路由，不再写 `_contentFill.zhipai`。 |
| G2-146 | 已修复 | internal/modules/tasksystem/zhipai_record.go; zhipai_record_test.go | 记录保存 reward/is_get/from_user/from_username，配候选校验、按候选 reward 扣碎银/元宝、镜像被指派人；`get_zhipai_task_record` 回真实 reward/is_get；领奖按记录幂等。 |
| G3-21 | 已修复 | internal/modules/tasksystem/zhipai_record.go; zhipai_record_test.go | 同 G2-134/G2-146：补 reward/is_get/from_username 与被指派人镜像，接单校验候选并扣费。 |
| G6-34 | 已修复 | internal/modules/tasksystem/zhipai_record.go; zhipai_record_test.go | add/get/reward 统一按 05:00 业务日 `businessDay/businessStart` 读写同一 `_tasksystem.zhipai` 账。 |
| G2-155 | 待他域处理 | — | 根因在非本域模块: worldmap/service.go:138-147（fqId/mid 异常直接回错，未返回结构完整空图）。 |
| G4-142 | 已修复 | internal/modules/homeland/{state.go,furniture.go,store.go}; domain_c_fixes_test.go | 新增 `builtin_removed_items`（room|jjId），`transform_room` 重铺内置件时跳过玩家已收起的项；restore/rebuy 清空该账。补回归测试。 |
| G5-25 | 已修复 | internal/modules/social/teacher.go; domain_c_fixes_test.go | `get_teacherBuild_tasks` 按 type 全量下发（移除前 40 条截断）、sign 不匹配直接剔除、按 unlockcondition 与钱包余额设置 state；cd/camp/starttime/endtime 未随快照导出（保留 gap）。 |
| G5-44 | 已修复 | internal/modules/social/teacher.go; domain_c_fixes_test.go | 同 G5-25：任务全量下发、sign 剔除、运行中任务不再误标 state=2/cdTime=0；未随快照导出的 cd/camp/时间条件保留 gap。 |
| G7-387 | 已修复 | internal/modules/social/teacher.go; domain_c_fixes_test.go | 同 G5-25/G5-44，移除前 40 条与前 8 条硬编码解锁，补 unlock 判定。 |
| G7-68 | 已修复 | internal/modules/social/social.go; social_test.go | `send_gift` 角色档+收礼人+钱包声望同一 `roledata.InTransaction`，失败整体回滚；`update_user_intimacy` 双向写入同事务。 |
| G7-189 | 记录-待决策 | internal/modules/contentfill/doc.go | 与官方基线冲突：`template/src/fzjh.android1/src/modules/Teacher/TeacherShop.php` 的 `refreshTeacherShop` 明确调用 `createGoodsList` 随机换货；Go 现行为对齐官方，故不按报告改为固定货架，已在 contentfill/doc.go 注明。 |
| G7-257 | 待他域处理 | — | 根因在非本域模块: economy/service.go:373-405（挂机声望经 role.AddCurrency 落角色档，而 social get_user_prestige 读钱包）；需 economy 统一到钱包 prestige。 |
| G7-337 | 已修复 | internal/modules/homeland/furniture.go | `selectAffairs` 优先全量返回未读/待办功能类事务，仅对已读旧事务与显示/求购类应用 limit，避免发薪事务挤出求购/拜访/闯门/拜年。 |
| G7-338 | 已修复 | internal/modules/homeland/furniture.go; domain_c_fixes_test.go | `update_home_attr.pr_update` 接收并落库 `defaultZhongCheng`（按忠诚上限夹取）；`cost` 按请求币种真扣（元宝 wallet 同事务，其余角色币种 SpendCurrency）。 |
| G7-344 | 已修复 | internal/modules/homeland/person.go; domain_c_fixes_test.go | `add_employee` 补 ver + 30 秒幂等回放、元宝首付与角色档同事务；同参重发不重复扣首付。门客每日招募上限缺官方配置未自造（详见 G7-347/G0-74 记录）。 |
| G7-345 | 已修复 | internal/modules/homeland/person.go; review_fixes_test.go | `save_employee_list` 空名单保留为空名单，不再 `genBatch(...,1)` 造候选；type=2 仍按官方扣 50 元宝。 |
| G7-347 | 已修复 | internal/modules/homeland/person.go; review_fixes_test.go | `isMenkeNPC` 同时识别 mkzmnpc 与 fb301zm*，两条路径统一校验/扣沧浪帖且每日仅扣一次；空名单测试已更新。门客每日招募上限缺官方配置未自造。 |
| G7-382 | 已修复 | internal/modules/social/{service.go,social.go}; domain_c_fixes_test.go | `ensureGroup` 把默认同门 3000 亲密度写入唯一 `st.Intimacy` 账（已有记录不覆盖），`get_user_intimacy/get_all_intimacy/写入路径`共用该基线，首写不再从 0 起算覆盖。 |
| G7-383 | 记录-不确定 | internal/modules/social/social.go; domain_c_fixes_test.go | 已支持向 900000+ 同门 NPC 送礼（校验其在本角色同门名单，不要求独立角色档，不再回“对方不在本服”）；同门 NPC 主动生产礼物的周期/规则缺官方配置与时序证据，`check_has_gift/get_gift` 对舍友仍恒空。 |
| G7-385 | 已修复 | internal/modules/social/{social.go,module.go}; domain_c_fixes_test.go | `add_qixi_record` 兼容客户端 `type` 字段（保留 uploadStr 别名），day 夹取 1..7，ratio 不再缺省伪造 1（缺省 0）。 |
| G7-407 | 待他域处理 | — | 根因在非本域模块: worldmap/service.go:452-507（map_persons 仅按 mid 过滤，未校验 fjId 仍在有效房间集合）。 |
| G7-434 | 记录-不确定 | internal/modules/social/doc.go | 官方 Diligent 货币仅定义上限 9999，未见每日恢复/日常产出规则（可通过商店/活动获取）；无官方配置前不自造日恢复，已在 social/doc.go 记录。 |
| G0-95 | 已修复 | internal/modules/homeland/land.go; domain_c_fixes_test.go | `get_shenshi_reward` 在 objId 为空/不匹配时若该宅仅一名仆人则按单人兜底，否则仍回“仆人信息不存在”；补测试。 |
| G1-41 | 待他域处理 | — | 根因在非本域模块: gm/handlers_misc.go:66-76（GM 满级固定 lv=10、diligent/featscount=1e6）。 |
| G1-66 | 待他域处理 | — | 根因在非本域模块: worldmap/service.go:424-448（map_furniture 未过滤挂到已删/不存在房间的孤儿家具）。 |
| G2-152 | 待他域处理 | — | 根因在非本域模块: account/login_payload.go:25-29; worldmap/service.go:729-767（登录 hometch.switchs 恒写 1 不读 home_switch；缺 GM 快速引导）。 |
| G3-28 | 待他域处理 | — | 根因在非本域模块: gm/handlers_task.go:13-48; gm/request.go:214-216（GM 重置未清零 _shop.devote.today 与指派次数）。 |
| G3-29 | 已修复 | internal/modules/social/service.go | 社交 `today()/day()` 改为游戏日 05:00 日切（声望/亲密/师门日常计数一致），新增 `gameClock`。 |
| G5-39 | 已修复 | internal/modules/homeland/person.go; domain_c_fixes_test.go | `gameDay()` 改为本地 05:00 边界（原实现返回 00:00），补 04:59/05:00 边界测试。 |
| G7-212 | 已修复 | internal/modules/homeland/person.go; domain_c_fixes_test.go | 怪客/门客日切跟随 G5-39 的 `gameDay()` 修正。 |
| G7-31 | 待他域处理 | — | 根因在非本域模块: saves/store.go:280-338（世界级门派/日次数落 SQLite 共享表，存档归档导出/导入仅角色档）；contentfill store 侧未改，需 saves v2 归档纳入。 |
| G7-200 | 待他域处理 | — | 根因在非本域模块: miscextra/shop.go:332-390（易物堂多材料逐币种多次钱包调用，无单事务/补偿）。 |
| G7-433 | 已修复 | internal/modules/social/{state.go,teacher.go}; domain_c_fixes_test.go | `donateInfo` 返回真实 05:00 日捐献计数 `donateNum/donateNumDay` 与上限 3（快照无 daydonate 效果）；已解锁档位 state=1；捐献响应同步计数。 |
| G7-435 | 已修复 | internal/modules/contentfill/service_festival.go（前序域 A 改动，当前验证） | `isSign` 已改读 dailymisc `_dailyMiscState.sign.signed` 真实签到账，不再依赖从未写入的 `_contentFill.activity.signed`；本次测试验证通过，未额外修改。 |
| G7-442 | 已修复 | internal/modules/homeland/life.go; handler_test.go; domain_c_fixes_test.go | `test_homeland` type 7/8 支持 mid 解析 dpId（fq/on_land 兜底，保留 dpId 直传），datime 语义改为相对 5 天/15 天边界的秒偏移（默认 180），type7 检查已有地税事务、type8 要求已有事务并推进回收边界；补测试。 |
| G7-457 | 已修复 | internal/modules/social/social.go; social_test.go | `get_user_prestige/add_user_prestige` 的 title 明确回空数组：客户端 `__updateNoramlTitle` 自算 rank==0 头衔，`__updateOnlyTitle` 只吃 rank!=0，服务端当前无 rank!=0 持有账。 |
| G7-458 | 已修复 | internal/modules/social/social.go; social_test.go; domain_c_fixes_test.go | 祈福资料 lv/menpai/sex/looks 改读角色档（`role.Int/String`、`familyName`）；`get_group_rank` 纳入同门成员并按声望降序/uid 排序输出。 |
| G7-459 | 待他域处理 | — | 根因在非本域模块: notice/module.go:69-76（`get_help_document` 回 `{"url":""}`）。 |
| G7-460 | 待他域处理 | — | 根因在非本域模块: mailbox/service.go:19-20,154-161; mailbox/store.go:146-214（EmailMaxNum=50 未在投递/列表淘汰执行）。 |
| G0-134 | 记录-不确定 | — | 随从 FollowInfo/task follow 属客户端行为且原条目待复现；Go 未实现随从跟随接口，缺复现与官方契约。 |
| G1-40 | 记录-不确定 | — | 同门候选按上行 `menpai` 过滤（缺省 youxia）保留；缺客户端默认门派字段（中文名/id）口径证据，需客户端抓包确认后再定是否改默认值。 |
| G7-247 | 记录-不确定 | internal/modules/contentfill/service_festival.go | 声望头衔仍未持久化（每次现算，服务端现回空数组交客户端）；Go 无图鉴/成就系统实现，缺客户端成就判定对拍。 |

## 未消除的局部缺口（已写入模块 doc.go）

- `homeland`：`upload_client_data` 仍写 legacy `_homeland.storage`（需 economy 非背包仓库导入 API）；`get_location_map` 公开地址池、房屋打折活动、全局重名库、15 天地税回收定时任务仍未实现。
- `social`：师门日常快照缺 `cd/camp/starttime/endtime/displaytype`；同门 NPC 礼物生产链无官方配置；勤建之志日恢复无官方规则。
- `homeland` 门客/雇员：`menkeHired` 每日上限无官方配置，未自造。
- `tasksystem`：`get_zhipai_task_reward` 仍沿用既有 `GrantCurrencies` 失败补偿结构（不能与任务记录共用事务的原因同 economy 账本边界）。
