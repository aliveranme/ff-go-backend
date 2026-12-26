# Domain C 审查结果（家园/社交/师门/门派）

- 来源：`docs/audit/go-audit/domain-C.json`（204 条，已按最新 JSON 的 id/问题对应关系覆盖）
- 审查对象：`F:\Projects\ff-go-backend\internal\modules\{homeland,worldmap,social,tasksystem,contentfill,dailymisc,shop,economy,gm,mailbox,notice,miscextra,dreamworld}`（只读审查，未改代码）
- 输入说明：协调消息提及 G7-521/522，但磁盘最新 `domain-C.json` 无此两项；本表严格覆盖磁盘 JSON 的 204 个 id。
- 结论口径：`已对齐`、`存在缺陷`（标 P0/P1/P2）、`不适用`、`无法确认`

## 统计

- 总条目：**204**
- 已对齐：**101**
- 存在缺陷：**53**（P0 **11** / P1 **25** / P2 **17**）
- 不适用：**47**
- 无法确认：**3**

## 逐项审查表

| 编号 | 模块 | 结论 | Go 证据 | 说明与建议 |
| --- | --- | --- | --- | --- |
| G0-73 | 家园/家具 | 已对齐 | `internal/modules/homeland/content.go:404-460`; `homeland/store.go:507-532` | 空地/初始化只按官方 `neizhiitem` 生成，无 `_ROOM_FALLBACK` 自造房。 |
| G0-74 | 家园/老农 | 存在缺陷 P1 | `internal/modules/shop/handlers_market.go:288-309,344-386`; `shop/assets/catalog.json` 无 zhongzhi/lvfei | 老农无固定种子货架：`trader_store/laonong001` 走通用游商随机池，`del_buy_npc_time` 同样查该池且无种子/绿肥，田圃无法开张。 |
| G0-75 | 家园/客户端 | 不适用 | — | 客户端 `MapBagLayer:buyMoneyItem` 回调返回语义；服务端 `homeland/module.go:260-279` 统一返回标准 errcode/data 结构。 |
| G0-77 | 家园/管家 | 已对齐 | `homeland/store.go:632-652`; `worldmap/service.go:160,393,715` | fq.mid/usermap.mid/maproom.mid/mapList.mid 均为数字；注意 `get_house_info` mid 仍为字符串（`worldmap/service.go:555`），跨接口比较需统一。 |
| G0-78 | 家园/流程 | 已对齐 | `worldmap/service.go:729-750`; `account/login_payload.go:25-29,80-81` | `get_home_switch` 写 `_inherit_flags["家园引导"]=2` 并持久化，登录据标记下发 `jiayuantch` 与 `hometch.switchs`。 |
| G0-79 | 家园/房契 | 已对齐 | `homeland/assets/land.json`（152 deeds）; `homeland/content.go:801-804`; `homeland/store.go:244-309` | 房契模板来自官方 152 条表，非硬编码 3 种。 |
| G0-80 | 家园/购房 | 已对齐 | `homeland/store.go:363-468`; `homeland/person.go:537-562` | 二次购房在同一角色档 `_homeland` 写入 fq/mid/户型并重排雇员，雇员保留。 |
| G0-81 | 家园/搬家 | 已对齐 | `homeland/land.go:357-385` | `move_home_land` 同时认 `market.owners` 与背包 `dq_<dpId>`，并校验 `market.available`。 |
| G0-82 | 家园/搬家 | 已对齐 | `homeland/land.go:381-395` | 搬家落盘 `on_land` 与 `fq.dpId/location` 并 `SpendItem` 消耗背包地契。 |
| G0-83 | 家园/搬家 | 已对齐 | `worldmap/service.go:150-190,703-708` | `get_user_map` 的 dpId 优先取 `on_land.dpId`，再回退 fq.dpId。 |
| G0-84 | 家园/搬家 | 已对齐 | `worldmap/service.go:643-675` | `get_common_fuben` 以 `currentLandDP`（on_land 优先）重建当前宅院登记。 |
| G0-85 | 家园/大门 | 存在缺陷 P0 | `homeland/furniture.go:1296-1324` | `upload_map_extra` 直接采信客户端 `point`（允许 0），未按 `home.json` 大门 `doorcost`/对联 `cost` 服务端算价，可 0 价改造大门/对联。官方 PHP MapController::uploadMapExtra 同样采信客户端 point，本条属私服加固要求。 |
| G0-86 | 家园/大门 | 已对齐 | `worldmap/service.go:175,220-229` | `home.MapExtra` 持久化并注入 `usermap.extra`，重登不丢。 |
| G0-87 | 家园/大门 | 已对齐 | `worldmap/service.go:424-448`; `homeland/store.go:507-532`; `homeland/furniture.go:285-311` | 初始家具 seed 覆盖全部 `tsfangjian004` 房（购房/还原/升级/改造均补 `door001`），正常流程有门可点；官方 getMapFurniture 同样不在读取时补门，旧档缺门无读时自愈（缺口，P2）。 |
| G0-88 | 家园/大门 | 已对齐 | `worldmap/service.go:391-419` | 房间行已带 `mid`（与 fq.mid 同为数字）。 |
| G0-89 | 家园/地契 | 已对齐 | `homeland/land.go:204-209` | 压价分支只回 `errcode 2` + 最高价数据，不落任何 bid 记录。 |
| G0-90 | 家园/地税 | 已对齐 | `homeland/furniture.go:1114-1152` | 地税事务按 `on_land.dpId` 取 `land.Cost` 并同步已有事务 `pay_base`。 |
| G0-91 | 家园/地税 | 存在缺陷 P0 | `homeland/furniture.go:1135,1145,665-677` | 地税币种仍写死 `pay_unit="yuanbao"`，事务扣款默认元宝；单机/无充值账号元宝为 0 时缴税必败，按本条目应统一银票。注意官方 PHP Affair.php:249 也写 yuanbao，Python 改银票属单机适配扩展，需明确取舍。 |
| G0-92 | 家园/竞拍 | 存在缺陷 P1 | `homeland/service.go:26-27`; `homeland/land_market.go:324` | 领契/退票窗口 `claimWindow=7天`，非条目要求的 3 天；`surplusTime` 多出 4 天。 |
| G0-93 | 家园/配置 | 已对齐 | `homeland/furniture.go:665-678`; `homeland/land.go:443-462` | Go 按官方真实扣费（未采用展示制/TAX_RECLAIM_ENABLED），属官方口径；15 天欠税回收定时任务未实现（见 G1-74）。 |
| G0-94 | 家园/GM | 已对齐 | `homeland/life.go:84-96` | `test_homeland` type=5 返回 `[]any` 数组。 |
| G0-95 | 家园/身世 | 存在缺陷 P2 | `homeland/land.go:542-617`; `homeland/state.go:568-585` | 状态推进/幂等已写 `shenshi_status=3` 且防重复；但 `objId` 不匹配/为空直接「仆人信息不存在」，无单人兜底。 |
| G0-96 | 家园/扩展 | 不适用 | `shop/doc.go:84`; `mapshop/doc.go:51` | Go 未移植隐居地/铸剑谷扩展（`buy_huashan_goods` 明确未实现），符合官方基线；如实施扩展须单独标注。 |
| G0-97 | 家园/GM | 已对齐 | `homeland/module.go:72,230`; `homeland/person.go:1660-1689` | 已提供 `gm_set_person_trait` 三槽特质编辑扩展并校验 trait id。 |
| G0-131 | 师门 | 已对齐 | `social/teacher.go:117-126,163-230` | 建设信息/列表读真实师门档与钱包余额；注意首次触碰自动 seed 71950/全建筑满级是本地非官方便捷扩展，正式基线需关闭或标注。 |
| G0-132 | 师门/GM | 已对齐 | `social/teacher.go:62-88,145-159`; `gm/handlers_misc.go:54-83` | 首次/满级按各建筑表内最高等级置档（单角色单师门，无分门派档）；GM 快捷 lv=10 偏移见 G1-41。 |
| G0-133 | 师门 | 已对齐 | `social/service.go:296-334`; `social/social.go:331-382` | `ensureGroup` 幂等生成 5 位默认同门，`get_user_group/get_all_intimacy` 回裸数组且不缺项。 |
| G0-134 | 师门 | 无法确认 | — | 随从 FollowInfo/task follow 属客户端行为且原条目待复现；Go 未实现随从跟随接口，缺复现与官方契约。 |
| G0-138 | GM/师门 | 已对齐 | `social/teacher.go:31-35,47-60,117-126` | 师门建设货币 gbpoint/sgbpoint/reputation/renown/donate/bmaterials 全部走钱包；角色档不存余额副本。 |
| G0-156 | 家园/成本 | 已对齐 | `homeland/land.go:465-495` | `get_homeland_cost` 返回 `servants_pay`/`land_pay{daily,total}`，按雇员 pay_base 与当前地块日历日汇总（口径符合描述；未做抓包对拍）。 |
| G1-34 | 武学/师门 | 不适用 | — | 客户端 `skillSort/tSkills` 兼容；Go 无师傅技能下发接口。 |
| G1-35 | 武学/师门 | 不适用 | — | 客户端请教突破上限逻辑；Go 无对应服务端接口。 |
| G1-36 | 武学/师门 | 不适用 | — | 客户端 `tujian` 过滤/废案可学性；Go 无对应逻辑。 |
| G1-40 | 师门 | 无法确认 | `tasksystem/menpai.go:81`; `tasksystem/peers.go:52-80` | 同门候选按上行 `menpai` 等值过滤，缺省 `youxia`；缺客户端默认门派字段（中文名/id）口径证据。 |
| G1-41 | 师门/GM | 存在缺陷 P2 | `gm/handlers_misc.go:66-76` | GM 一键满级把各建筑 `lv=10`、`diligent=featscount=1e6`，超出各建筑表内最大等级与上限。 |
| G1-45 | 武学/师门 | 不适用 | — | 客户端 `isPublicTeacher/isHuashanPublicTeacher` 判定；Go 无对应服务端接口。 |
| G1-46 | 家园/引导 | 不适用 | `account/login_payload.go:25-29,80` | 客户端回写引导标记；Go `get_home_switch` 已落 `家园引导=2`，登录据标记开放。 |
| G1-58 | 家园/房间 | 已对齐 | `homeland/furniture.go:246-320` | Go 不再按 upgrade2 拒绝改造，原症状（空房无法改造成豪宅房）不存在；与官方 PHP transformRoom 一样不做白名单/admit 校验（客户端限制），如需防越权属扩展加固。 |
| G1-61 | 家园/崩溃 | 已对齐 | `homeland/service.go:324-399`; `worldmap/service.go:304-369`; `homeland/person.go:1711-1739` | 房间集合统一过滤已删房/裁剪悬空门；搬家/购房重排房间引用（删房后员工重排缺失见 G7-407）。 |
| G1-62 | 家园/换房 | 已对齐 | `homeland/land.go:395`; `homeland/store.go:475-503`; `worldmap/service.go:840-949` | 搬家/购房/升级后按新户型重排居民与家具引用。 |
| G1-63 | 家园/设计 | 已对齐 | `homeland/migrate.go:28-103`; `homeland/service.go:324-399` | 无 `fq_by_mid` 回退链，角色档唯一 fq.mid + 迁移合并；改造/扩建按当前户型+状态房维护。 |
| G1-64 | 家园/连接 | 已对齐 | `homeland/service.go:379-397`; `worldmap/service.go:345-367` | 下发前裁剪指向已删/不存在房间的连接边。 |
| G1-65 | 家园/换房 | 已对齐 | `worldmap/service.go:840-949`; `homeland/store.go:475-503` | 升级/重购房契直接重建房间并把非内置家具挪到新大门，不保留旧户型改造账。 |
| G1-66 | 家园/家具 | 存在缺陷 P2 | `worldmap/service.go:424-448` | `map_furniture` 下发前不校验家具 `fjId` 是否仍在房间集合内；旧档/异常数据可下发挂空房的家具。 |
| G1-67 | 家园/存档 | 已对齐 | `homeland/migrate.go:109-180` | `migrateLegacyHome` 在读取/更新时按 on_land/fq/location/Owned 修复 `fq.dpId/location/status`。 |
| G1-69 | 家园/协议 | 已对齐 | `worldmap/service.go:175,391-419`; `homeland/store.go:507-532` | `map_extra` 与房间行 `mid` 已下发；`door001` 由初始家具 seed 生成（见 G0-87）。 |
| G1-70 | 家园/协议 | 已对齐 | `worldmap/service.go:729-750`; `worldmap/state.go:16-20,104-141`; `account/login_payload.go:25-29` | `get_home_switch` 持久化 `_map.home_switch` 并写角色引导标记，登录下发开放状态。 |
| G1-71 | 家园/奖励 | 已对齐 | `homeland/land.go:542-617` | 神石奖励只写生效档 `extra.shenshi_status`，无第二份死代码账。 |
| G1-72 | 家园/搬家 | 已对齐 | `homeland/land.go:366-385` | 搬家识别并消耗背包 `dq_<dpId>` 地契。 |
| G1-73 | 家园/地皮 | 存在缺陷 P1 | `homeland/service.go:26-27`; `homeland/land_market.go:324` | `CLAIM_WINDOW` 实为 7 天（worldmap 土地索引窗口 3 天），领契窗口与条目要求不符。 |
| G1-74 | 家园/地税 | 已对齐 | `homeland/furniture.go:1114-1152`; `homeland/land.go:443-462` | 采用官方真扣，不做展示制扩展；`TAX_RECLAIM_ENABLED` 式开关与 15 天收地定时任务未实现（缺口需文档化）。 |
| G1-75 | 家园/雇员 | 已对齐 | `homeland/state.go:568-585,620-635` | 雇员查找按 `mid` 作用域并用 rwId/objId 匹配；未做 extra 匹配/单人兜底，客户端需传稳定 objId。 |
| G1-79 | 家园/家具 | 不适用 | `shop/content.go`（无家具/鲁班余商品） | Go 无家具商店路由，固定设施 shouqi 上架/回收问题不存在；`remove_furniture` 不校验 shouqi 与官方一致。 |
| G1-81 | 家园/家具 | 已对齐 | `homeland/state.go:514-543`; `homeland/furniture.go:90-99,153-160` | 删除家具同步清理 `furn_paid/furn_builtin`，`nextFID` 避开残留键。 |
| G1-82 | 家园/数据 | 已对齐 | `homeland/assets/home.json`（cfjiaju03/jiaren999）; `homeland/content.go:366-399`; `homeland/furniture.go:38` | 保留官方原数据（春归茶几 special 缺省、jiaren999 special=N/itype=24），未篡改；读取时 special 缺省回 "N"。 |
| G2-123 | 师门 | 不适用 | — | 客户端普通师门任务完成/提交；官方无对应服务端路由，Go 未注册。 |
| G2-124 | 师门 | 不适用 | — | 客户端 `_delayTasks` 字符串标签遍历；Go 无对应服务端逻辑。 |
| G2-125 | 师门 | 不适用 | — | 客户端 `teacherTask` 初始化结构；Go 任务状态为角色档服务端结构。 |
| G2-126 | 师门 | 不适用 | — | 客户端炼器/化缘脚本变量错误。 |
| G2-127 | 师门 | 不适用 | `shop/handlers_market.go:1083-1099` | 无服务端接取接口；贡献点发放走 `purchase` 单次角色更新，失败不落账。 |
| G2-128 | 师门 | 不适用 | — | 客户端任务数组删除重建。 |
| G2-129 | 师门 | 已对齐 | `contentfill/service_teacher.go:16-29,302-305` | 等级<100 时 `publishTimes` 返回 0（非 nil），接口超限回 errcode 4。 |
| G2-130 | 师门/界面 | 不适用 | — | 客户端界面字段名 `qualityWeightList`。 |
| G2-131 | 师门/界面 | 不适用 | — | 客户端指派按钮条件 `canAppoint`。 |
| G2-132 | 师门/界面 | 不适用 | — | 客户端指派态收集物品判定。 |
| G2-133 | 师门/界面 | 不适用 | — | 客户端 `isAppoint` 表类型保护。 |
| G2-134 | 师门 | 存在缺陷 P1 | `tasksystem/menpai.go:69-164`; `tasksystem/zhipai.go:48-54`; `contentfill/service_teacher.go:267-325` | 候选列表/刷新扣费已实现；但 `get_zhipai_task_reward` 读 `_tasksystem.zhipai.records`，记录实际写 `_contentFill.zhipai`，奖励恒「不存在」。 |
| G2-135 | 师门 | 不适用 | — | 客户端节庆额外奖励字段读取。 |
| G2-136 | 师门 | 不适用 | `shop/handlers_market.go:1012-1099` | 特殊任务脚本在客户端；服务端请安/贡献已按 05:00 日切与幂等发放。 |
| G2-137 | 师门 | 不适用 | — | 客户端任务房间/NPC 抽样。 |
| G2-142 | 师门/任务 | 不适用 | — | 客户端 type=3 切磋/恩怨分流。 |
| G2-143 | 师门/任务 | 不适用 | `shop/state.go:376-380` | 客户端日历日写回；服务端贡献点日账按 05:00 日切。 |
| G2-144 | 师门/界面 | 不适用 | — | 客户端领奖背包预检占位物品。 |
| G2-145 | 师门 | 不适用 | `contentfill/service_teacher.go:282-325` | Go 无师门接取端点；`add_zhipai_task_record` 单角色档 Update 原子持久化。 |
| G2-146 | 师门/指派 | 存在缺陷 P1 | `contentfill/service_teacher.go:267-325`; `contentfill/state.go:23-41` | 指派记录不校验/扣费用、不存 reward→`is_get`，`get_zhipai_task_record` 回空 reward/is_get nil，且与 tasksystem 分账。 |
| G2-149 | 家园/地图 | 已对齐 | `worldmap/service.go:152-204,304-369,836-949` | `get_user_map` 由当前户型+状态房生成 maproom/入口/总览，扩展房间合并连接并裁剪悬空边。 |
| G2-150 | 家园/地契 | 已对齐 | `homeland/service.go:101-129`; `homeland/migrate.go:14-201` | 房契/地皮/雇员全部在角色档 `_homeland`/`Homeland`，无包根旧账读取。 |
| G2-151 | 家园/仆役 | 已对齐 | `homeland/state.go:189`; `homeland/person.go:620-635` | 仆人名册统一 `_homeland.employees`（按角色档），发薪从同一来源计算。 |
| G2-152 | 家园/引导 | 存在缺陷 P2 | `account/login_payload.go:25-29`; `worldmap/service.go:729-767` | 开启流程可写标记并登录开放；但登录 `hometch.switchs` 恒写 1，不读 `_map.home_switch` 关闭态；无 GM 快速完成家园引导同步。 |
| G2-153 | 家园/家具 | 已对齐 | `homeland/furniture.go:130-148`; `homeland/migrate.go:206-252` | `furn_paid` 证明玩家购置，旧档按 `neizhiitem` 无 paid 标记回填内置件，可区分回收权限。 |
| G2-154 | 家园/房间 | 已对齐 | `homeland/content.go:404-460,801-804` | 房间类型表按 `roomid` 建索引，`tsfangjian027` 等不再与表键错位。 |
| G2-155 | 家园/通用 | 存在缺陷 P1 | `worldmap/service.go:138-147` | fqId/mid 不符或缺失时 `get_user_map` 直接回错「玩家副本不存在」，不返回结构完整空图；客户端易在初始化时 nil 索引。 |
| G2-156 | 家园/死代码 | 不适用 | `homeland/migrate.go:458-563` | Go 无重复 `move_home_land`/global 地皮写路径，仅单份 `_homeland`（含 `_mapshop.rooms` 一次性迁移）。 |
| G2-179 | 师门 | 不适用 | — | 客户端放弃师门任务逻辑；Go 无对应服务端接口。 |
| G3-07 | 家园/储物 | 已对齐 | `homeland/state.go:15,176-205`; `social/state.go`; `contentfill/state.go` | 家园/地皮/发薪/储物按角色档隔离，不读包根旧文件。 |
| G3-08 | 师门/GM | 已对齐 | `gm/handlers_sect.go:11-25,139-156`; `gm/service.go:93-155` | GM 类型 18/19 映射 `gongxiandian/prestige` 并走钱包扣减校验余额；注意 gongxiandian 在 shop 仍读角色档（见 G3-15/G7-257 说明）。 |
| G3-09 | 师门/声望 | 已对齐 | `social/social.go:258-271` | `get_user_prestige` 读钱包 `prestige` 余额，无固定 0 兜底。 |
| G3-10 | 师门/请安 | 不适用 | `shop/handlers_market.go:1017-1033` | 服务端请安按 `type=1` 处理，不校验师傅 id/realTeacher；按钮显示属客户端判定。 |
| G3-11 | 师门/请安 | 已对齐 | `shop/handlers_market.go:1023-1026` | 请安按名士(yueka) 2500/普通 500。 |
| G3-12 | 师门/请安 | 已对齐 | `shop/handlers_market.go:1028-1033,1057-1064` | 按角色账 `greet_day/greet_paid_day` 每日一次并幂等拒绝重复。 |
| G3-13 | 师门/日界 | 已对齐 | `shop/state.go:376-380`; `shop/handlers_market.go:1012` | 贡献点/请安日账统一 05:00 游戏日。 |
| G3-14 | 师门/账本 | 已对齐 | `shop/handlers_market.go:1065-1078` | 4000 日上限只累计 `type=5` 师门任务，请安/挑战/飞贼不占额度。 |
| G3-15 | 师门/提交 | 已对齐 | `economy/service.go:373-392,414-418` | `add_currency_number(addType=guajiTask)` 回 `buff.shimenbuff1` 且加成真实计入；注意声望入角色档非钱包（见 G7-257）。 |
| G3-16 | 师门/任务 | 不适用 | `shop/handlers_market.go:962-984` | 无服务端任务接口；`add_devote_point` 对空参数/缺 record_id 明确报错，不 assert。 |
| G3-17 | 师门/存档 | 不适用 | `economy/service.go:350-420` | 挂机任务状态在客户端；服务端奖励在角色档更新中落盘。 |
| G3-18 | 师门/数值 | 已对齐 | `economy/service.go:342-405` | 服务端按白名单/上限入账，无恒真 1.5/2 倍率。 |
| G3-19 | 师门/数值 | 不适用 | — | 额外奖励随机在客户端计算。 |
| G3-20 | 师门/客户端 | 不适用 | — | 旧普通师门任务整链在客户端不可达；Go 未注册相关路由。 |
| G3-21 | 师门/指派 | 存在缺陷 P1 | `tasksystem/zhipai.go:39-54`; `contentfill/service_teacher.go:307-318,350-366` | 记录缺 `reward/is_get/from_username`，无被指派人镜像；接单写 `_contentFill`、领奖读 `_tasksystem` 双账不互通。 |
| G3-24 | 师门/挂机 | 不适用 | — | 客户端 `trendList` 空值断言。 |
| G3-26 | 师门/客户端 | 不适用 | — | 客户端 `completeTask` 回调。 |
| G3-27 | 师门/日界 | 已对齐 | `tasksystem/module.go:330-346`; `contentfill/service.go:143-147` | 指派创建/查询日键均按 05:00 游戏日（读写分账见 G6-34）。 |
| G3-28 | 师门/GM | 存在缺陷 P2 | `gm/handlers_task.go:13-48`; `gm/request.go:214-216`; `shop/handlers_market.go:1050-1055` | GM 重置只写 `teacherTask` 本地字段（日期 00:00），不归零服务端 `_shop.devote.today` 与指派次数。 |
| G3-29 | 师门/声望 | 存在缺陷 P2 | `social/service.go:117-121`; `social/social.go:15,274-297` | 每日声望上限 `PrestigeDay` 用本地零点 `today()`，非 05:00 游戏日。 |
| G3-30 | 师门/客户端 | 已对齐 | `tasksystem/module.go:330-346` | 服务端接取/刷新类日限用 05:00 业务日；客户端 00:00 判定偏差待客户端修。 |
| G3-33 | 师门/账本 | 已对齐 | `contentfill/service_teacher.go:284-288`; `economy/service.go:350-420` | 指派记录按 05:00 日切清空；服务端无只增不删的 awards 数组（挂机奖励无持久日志）。 |
| G3-34 | 师门/客户端 | 不适用 | — | 旧普通师门任务客户端脚本。 |
| G3-35 | 师门/客户端 | 不适用 | — | 旧普通师门任务客户端脚本。 |
| G3-36 | 师门/存档 | 不适用 | — | 旧普通师门任务客户端脚本。 |
| G3-37 | 师门/状态 | 已对齐 | `social/state.go`; `tasksystem/state.go`; `contentfill/state.go` | 任务/建设状态按角色档存储，未改全局配置模板。 |
| G3-38 | 师门/数值 | 不适用 | — | 额外奖励概率在客户端计算。 |
| G3-39 | 师门/客户端 | 不适用 | — | 客户端任务列表排序。 |
| G3-47 | 师门/客户端 | 已对齐 | `contentfill/service.go:38-40`; `contentfill/service_teacher.go:403-425` | `speed_up_teacher_task` 仅接受 `hours=5`，费用 5×10=50。 |
| G3-49 | 师门/幂等 | 存在缺陷 P0 | `economy/handler.go:227-232`; `economy/service.go:350-420` | 服务端未解析 `record_id`、无任何幂等键；同秒/重放请求每次都再次发奖（与 G3-52 同根）。 |
| G3-51 | 师门/账本 | 已对齐 | `economy/service.go:383-388,411-413`; `shop/handlers_market.go:1053-1077` | 挂机 `gongxiandian` 与师门任务共用 `_shop.devote.today` 日账并按 4000 截断。 |
| G3-52 | 师门/幂等 | 存在缺陷 P0 | `economy/service.go:350-420`; `economy/handler.go:227-232` | `grantAddType` 只对 `taskN` 去重；`guajiTask` 无幂等键，重复 POST 可重复领取 prestige（每次上限 5000）/yinpiao（单次上限 100 万）。 |
| G3-126 | 师门/提交 | 不适用 | `contentfill/service_teacher.go:403-426` | 客户端完成/提交职责；Go 无 complete/submit 两接口，加速只扣元宝不改任务状态。 |
| G3-127 | 师门/数值 | 不适用 | `economy/service.go:350-420` | 服务端不计算时长/奖励，仅按客户端上报值做白名单与上限入账。 |
| G3-128 | 师门/客户端 | 已对齐 | `contentfill/service_teacher.go:411-425` | 加速应答回真实 `cost=50`。 |
| G3-129 | 师门/门客 | 已对齐 | `homeland/person.go:1253-1276,613-650` | `get_all_persons` 返回数组，含 `id/job/modal/name/defaultZhongCheng`，按 `job` 过滤。 |
| G3-130 | 家园/门客 | 已对齐 | `homeland/state.go:189`; `homeland/migrate.go` | 雇员单一来源 `_homeland.employees`，无旧 `homeland_state.employees` 双读。 |
| G4-42 | 师门/协议 | 已对齐 | `tasksystem/menpai.go:38-103`; `tasksystem/peers.go:52-80` | `get_same_menpai_user_list` 从角色存档查同门并生成真实名单，非空桩。 |
| G4-64 | 师门/名绩 | 已对齐 | `contentfill/service_sect.go:114-134,148-205` | 名绩判据按 `Completion[0]` 从钱包读取 sgbpoint/reputation/renown/donate；`noloyalsect` 按无门派判定，不再恒放行。 |
| G4-96 | 地图/门派 | 已对齐 | `shop/handlers_market.go:1135-1223` | 贡献点商人买卖按服务端商品表/官方行重算 buy/sale 价，不采信客户端 points 金额。 |
| G4-137 | 家园/门客 | 已对齐 | `homeland/person.go:1546-1626`; `homeland/module.go:228` | `get_guaike_reward` 单路由实现，处理 isMenKe、忠诚随机、银票入账。 |
| G4-138 | 家园/存储 | 已对齐 | `homeland/service.go:117-154`; `homeland/state.go:389-434` | 家园状态写角色档并由 roledata 事务落 SQLite，无裸文件半截 JSON。 |
| G4-139 | 家园/事务 | 存在缺陷 P0 | `homeland/furniture.go:246-320,1237-1324`; `homeland/store.go:363-468` | 地皮/家园写虽经 `landMu`+角色事务串行，但除 putin/remove 外均不校验 `ver`、无幂等键；重试可重复扣银票（同 G7-343）。 |
| G4-140 | 家园/契约 | 已对齐 | `worldmap/service.go:533-565,570-603` | `get_house_info` 回对象（loc_mark 数组、dpId/name/person），`get_land_info` 回数组 `{dpId,create_time,now_time}`。 |
| G4-141 | 家园/家具 | 已对齐 | `homeland/furniture.go:130-159`; `homeland/store.go:507-532` | 内置件删除记 `builtin_removed`，读取路径不再补回；`collectible=!Builtin`。 |
| G4-142 | 家园/家具 | 存在缺陷 P1 | `homeland/furniture.go:285-311` | `transform_room` 清空内置件后按新房型全部重铺，未参考 `builtin_removed`，玩家已收起的木板床/草垫会重新出现。官方 PHP 同样只删 isInit=1 并重铺；Go 已实现 builtin_removed 却在改造时忽略，属内部一致性缺陷。 |
| G4-144 | 家园/协议 | 已对齐 | `worldmap/service.go:606-638` | `get_all_rooms` 返回裸数组（空为 `[]`），无 `{list:[]}` 包装。 |
| G4-152 | 师门/称号 | 不适用 | `social/content.go:235-254`; `social/social.go:258-271` | 客户端按服务端 titleList 回收逻辑；Go 无持久头衔账，每次按当前声望现算（rank==0 见 G7-457）。 |
| G5-15 | 副本/师门 | 不适用 | — | 客户端 `skillSort` 空 skill 守卫；Go 无师傅技能接口。 |
| G5-16 | 副本/师门 | 已对齐 | `shop/handlers_market.go:995-1004` | `add_devote_point` 应答 `msg` 恒为非空字符串（含 0 贡献）。 |
| G5-17 | 副本/师门 | 不适用 | — | 客户端旧地图拜师 assert。 |
| G5-24 | 家园/门客 | 已对齐 | `homeland/module.go:70,228`; `homeland/person.go:1546` | `get_guaike_reward` 已注册并实现，忠诚/银票均入账。 |
| G5-25 | 师门 | 存在缺陷 P1 | `social/teacher.go:292-319,334-366` | `updata_teacherBuild_flag` 与 sign 全匹配已实现；但无 sign 任务仍按前 8 条硬编码解锁、仅下发前 40 条（同 G5-44/G7-387）。 |
| G5-26 | 家园 | 已对齐 | `homeland/land.go:465-495` | `get_homeland_cost/{mid}` 已实现 servants_pay/land_pay 两段。 |
| G5-39 | 门客/家园 | 存在缺陷 P2 | `homeland/person.go:1628-1633,1546-1626` | 日限/档位/忠诚随机/门客上限已实现；但 `gameDay()` 实际返回本地 00:00（注释写 05:00），日切点错误。 |
| G5-44 | 师门 | 存在缺陷 P1 | `social/teacher.go:292-319` | 任务列表仅前 40 条；运行中任务标 `state=2` 且 `cdTime=0`；sign 不匹配返回 state=0 而非剔除/缺 text；未实现 unlockcondition/camp/starttime/endtime/cd。 |
| G5-45 | 家园 | 已对齐 | `homeland/service.go:486-500`; `homeland/land.go:444-462,465-495` | 地税/费用天数用 `dateDaysBetween` 日历日差；地税欠费回收定时任务未实现但不影响计算口径。 |
| G5-56 | 家园 | 已对齐 | `homeland/migrate.go:28-103` | 同一房契多 mid 分支按证据合并到 fq.mid，旧分支记 `consumed_mids`，房间/改造不丢。 |
| G5-70 | 师门/NPC | 不适用 | `social/assets/npcs.json` | 客户端同门 NPC 外观/looks；Go 同门列表 looks 取官方 bfrw 数据，未做私服补丁。 |
| G6-34 | 师门 | 存在缺陷 P1 | `contentfill/service_teacher.go:281,335`; `tasksystem/zhipai.go:33-49`; `tasksystem/module.go:330-346` | 两端日键均为 05:00，但记录写 `_contentFill.zhipai`、领奖/查询读 `_tasksystem.zhipai`，跨 00:00–04:59 现象被「恒查不到」覆盖。 |
| G7-30 | 门派/奋发而上 | 已对齐 | `contentfill/service_sect.go:299-374,375-640`; `contentfill/store.go:33-141` | 按 115 撷英阁等级取官方 pursueEffect（3 次/日、gbpoint×10、upresources×100），校验 factionstate/classlevel/建筑满级与角色 1 次/日。 |
| G7-31 | 存档/门派 | 存在缺陷 P2 | `contentfill/store.go:33-141`; `saves/store.go:280-338` | 门派/日次数落 SQLite 共享表（不按角色拆分）；但存档归档导出/导入仅角色档，换机/导入不带走该世界级计数。 |
| G7-67 | 社交/好感 | 存在缺陷 P0 | `social/social.go:117-189,192-203` | `send_gift` 直接采信客户端 addIntimacy/addPrestige 并加钱包声望，不扣送礼人物品；可伪造数值刷声望/亲密度。 |
| G7-68 | 社交/并发 | 存在缺陷 P1 | `social/service.go:124-154`; `social/social.go:144-189` | 单角色内已由 roledata.Update 串行化且每日闸门幂等；但 `send_gift` 跨两角色更新+钱包入账非单事务：收礼/亲密度已写后声望入账失败会留半状态（且送礼日标记已置不可重试），应改为单事务或补偿/幂等重做。 |
| G7-135 | 门派/奋发而上 | 已对齐 | `contentfill/service_sect.go:299-374,375-640`; `contentfill/store.go:33-141` | 资格/次数/奖励与 G7-30 同一实现。 |
| G7-189 | 师门 | 存在缺陷 P1 | `contentfill/service_teacher.go:51-77,147-159` | `get_teacher_shop(refresh)` 递增 Refresh 后重新抽签换货；官方为固定货架+清已售，刷新不应随机换商品。 |
| G7-199 | 师门/易物堂 | 已对齐 | `miscextra/shop.go:113-267`; `miscextra/service.go:255-270` | 易物堂按建筑 116 等级取官方 barterShelfConfig 货架，05:00 日限 `purchaseCount`，classlevel 不足返回 state=0 未解锁。 |
| G7-200 | 师门/易物堂 | 存在缺陷 P2 | `miscextra/shop.go:332-390` | 已先校验解锁+日限+全部材料余额，多材料预检失败不扣；但逐币种 debit 分多次钱包调用、无单事务，后一项失败可留部分扣款（并发/钱包异常时）。 |
| G7-212 | 家园/怪客 | 存在缺陷 P2 | `homeland/person.go:1546-1626,1628-1633` | 怪客/门客次数（3/2）、奖励档位 25/40/60 与 30/50/75、忠诚随机已对齐，不再无限发 50 银票；但 `gameDay()` 实为本地 00:00 而非 05:00（同 G5-39）。 |
| G7-215 | 家园/门客 | 已对齐 | `homeland/module.go:70,228`; `homeland/person.go:1546-1626` | `get_guaike_reward` 已声明并注册，门客代打按 isMenKe 结算忠诚与银票，无兜底空路由；日切点见 G5-39/G7-212。 |
| G7-216 | 师门/家园/南柯等 | 已对齐 | `social/teacher.go:333-366`; `homeland/land.go:465-495`; `dreamworld/`; `economy/service.go:350-420`; `miscextra/extras.go:94`; `diagnostics/module.go:21` | updata_teacherBuild_flag / get_homeland_cost / 南柯续玩 / 异常挂机 / 收益日志上报 / 支付商品信息均有对应 Go 实现（未发现缺字段证据）。 |
| G7-222 | 家园/藏衣阁 | 已对齐 | `economy/warehouse.go:50-296`; `economy/handlers_extra.go:247-415` | 入库/出库均校验 ver、冲突按藏衣阁 -1+data.ver 返回；onlyid+nonce 幂等回执 `cksAcks`，出库清凭据，统一 itemId 键；列表分账问题见 G7-440。 |
| G7-225 | 师门/请教 | 已对齐 | `shop/handlers_market.go:995-1004` | 请安 `msg` 恒非空；坏 skill id/拜师 assert 属客户端。 |
| G7-235 | 家园/家具 | 已对齐 | `homeland/furniture.go:130-159`; `homeland/store.go:507-532` | 内置家具可被 `remove_furniture` 收起：记 `builtin_removed` 后删除，后续读取/还原不再补回（除还原/改造路径见 G4-142）。 |
| G7-244 | 家园/家具 | 已对齐 | `homeland/furniture.go:149-162` | 服务端不拒绝删除内置件，返回新 ver 并记录已收；客户端不显示收起的补丁属客户端侧。 |
| G7-247 | 师门/成就 | 无法确认 | `social/content.go:235-254` | 声望头衔未持久化（每次现算）；Go 无图鉴/成就系统实现，缺客户端成就判定对拍。 |
| G7-256 | 师门/声望 | 已对齐 | `social/social.go:258-271`; `shop/handlers_market.go:1023-1081`; `shop/state.go:376-380` | 声望读钱包；请安 500/2500、每日一次、05:00 日切、不占 4000 额度。 |
| G7-257 | 师门/挂机 | 存在缺陷 P1 | `economy/service.go:373-405`; `social/social.go:258-265` | 挂机声望经 `role.AddCurrency` 落角色档，而 `get_user_prestige` 读钱包，声望不可见；另缺背包不足校验，幂等缺失见 G3-52（恒真倍率已移除）。 |
| G7-258 | 师门/加速 | 存在缺陷 P0 | `contentfill/service_teacher.go:403-426` | 扣元宝顺序正确、回包含 cost；但幂等键含 `UnixNano`，客户端重试/连点会重复扣 50 元宝。 |
| G7-267 | 历史/家园 | 已对齐 | `worldmap/service.go:304-369,840-949`; `homeland/person.go:1711-1786` | 搬家/购房/升级重排居民与房间集合，与客户端地图同源（员工删除重排缺口见 G7-407）。 |
| G7-284 | 家园/门客/家仆 | 已对齐 | `homeland/person.go:1546-1626` | 怪客奖励更新门客 `defaultZhongCheng` 并回传，银票入账（角色银票）。 |
| G7-298 | 社交/邮箱 | 已对齐 | `mailbox/store.go:390-420`; `mailbox/attachments.go:136-198` | 系统邮件物品使用真实 itemId（liuyunganlu/50174 等），无 shoplist 行键；附件类目统一。 |
| G7-299 | 师门/建设/名绩 | 已对齐 | `contentfill/service_sect.go:114-134,221-275` | 名绩判据读钱包权威值并按 Completion 属性；`noloyalsect` 按无门派判定（与 G4-64 同实现）。 |
| G7-335 | 家园/房契/家具 | 已对齐 | `homeland/land.go:352-404`; `homeland/service.go:134-154` | 搬家走 `withLandTx`（`landMu`+roledata 单角色 SQLite 事务），与存档更新同事务串行，无裸文件覆盖。 |
| G7-336 | 家园/房契/家具 | 已对齐 | `homeland/service.go:117-154`; `homeland/state.go:389-434` | 房契/家具状态作为角色档由 SQLite 事务原子落盘，无 open('w') 半截 JSON。 |
| G7-337 | 家园/房契/家具 | 存在缺陷 P1 | `homeland/furniture.go:956-1013,923-954` | `selectAffairs` 除 biz_type=3 外忽略 biz_type，先按 biz_type=1 功能类截满 limit 再放求购/显示类；仆人发薪事务多时求购与拜访/闯门/拜年会被挤出，未处理事务未全量返回。 |
| G7-338 | 家园/房契/家具 | 存在缺陷 P1 | `homeland/furniture.go:389-396,348-360` | `pr_update` 仅存 `fjId` 并改 employee.fjId，丢弃 `defaultZhongCheng`；设宴加忠诚重进回退。cost 仅当 unit=yinpiao 时扣，其它币种不扣。 |
| G7-339 | 家园/房契/家具 | 已对齐 | `homeland/furniture.go:1237-1292` | 还原不清理事务/asks，求购托管与未领退款不会被吞；与官方 restoreMap 不触碰事务一致。 |
| G7-340 | 家园/房契/家具 | 已对齐 | `homeland/furniture.go:285-295` | 改造不再因玩家家具（含 shouqi=0 固定件）拒绝，只删内置件并保留玩家家具，与官方 PHP 一致；未做随房销毁/退回属边界差异。 |
| G7-341 | 家园/房契/家具 | 已对齐 | `worldmap/service.go:533-565,570-603` | 房契信息回真实 dpId/loc_mark(数组)/name/person；地契补领回数组 `{dpId,create_time,now_time}`（3 天窗口），契约形状正确。 |
| G7-342 | 家园/房契/家具 | 已对齐 | `homeland/land_market.go:60-115`; `homeland/furniture.go:573-583,923-949` | 地皮/事务写经 `landMu`+角色事务，原子落盘；读路径 `get_user_map/get_affair_list` 仍走 Update 落盘（性能优化项）。 |
| G7-343 | 家园/房契/家具 | 存在缺陷 P0 | `homeland/furniture.go:246-320,1296-1324,1237-1292`; `homeland/store.go:363-468` | 仅 putin/remove 校验 `ver`；transform/upload_map_extra/restore/update_home_attr/buy_homeland 等不校验 ver 且无幂等键，重试/连点会重复扣银票或重复托管/购房。 |
| G7-344 | 家园/门客/家仆 | 存在缺陷 P1 | `homeland/person.go:944-1120,1125-1144` | 候选 state=0 已校验、已招候选不可重复（非管家）且 objId 防重；但无请求幂等键，管家每次重发会替换并再次扣首付，hid=0 换 objID 可再雇。 |
| G7-345 | 家园/门客/家仆 | 存在缺陷 P1 | `homeland/person.go:874-878,908-911` | `save_employee_list` 上行为空仍 `genBatch(...,1)` 造 1 个候选，type=2 照扣 50 元宝；应保留空名单、按官方语义处理刷新费。 |
| G7-346 | 家园/门客/家仆 | 已对齐 | `worldmap/service.go:533-565,570-603` | 房契/地契补领契约由 worldmap 统一实现，无 boot 内联重复分支。 |
| G7-347 | 家园/门客/家仆 | 存在缺陷 P1 | `homeland/person.go:824-833,863-868,885-893` | 门客每日开放用单一 `MenkeOpenDay`；`menkeNpc` save 每次扣沧浪帖（非每日一次），`fb301zm` 路径不校验/不扣沧浪帖；无按角色日期的 menkeHired 上限。 |
| G7-380 | 社交/邮箱 | 已对齐 | `mailbox/service.go:461-523,299-414` | 先校验/发币（元宝固定幂等键）→同角色档原子发物品+写 `_mailboxClaims`→最后标已领取；失败不标记，重试不重复发放。 |
| G7-381 | 社交/邮箱 | 存在缺陷 P0 | `social/social.go:126-139,165-175`; `social/service.go:97-114` | 白名单已含静心丸/潜能丹/门派礼物（前半修好）；但 `num` 仅下限 1 无上限、不扣送礼人背包，收礼人按客户端 num 入物品，可自送/互送刷任意数量商品。 |
| G7-382 | 社交/邮箱 | 存在缺陷 P1 | `social/social.go:215-255,363-382`; `social/service.go:296-334` | 亲密度已收敛为 `st.Intimacy` 单账；但默认同门 3000 未写入该账，`get_user_intimacy` 未写入前返回 0，首次 `send_gift/update_user_intimacy` 从 0 起算并覆盖 3000。 |
| G7-383 | 社交/邮箱 | 存在缺陷 P1 | `social/service.go:280-293`; `social/social.go:133-175`; `social/social.go:33-52` | 收礼键已用发送者 uid，但无同门 NPC 礼物生产链；向 900000+ 舍友送礼按默认解析不存在的角色失败，`check_has_gift/get_gift` 对舍友恒空。 |
| G7-384 | 社交/邮箱 | 存在缺陷 P0 | `social/social.go:149-157,177-203,274-308` | `add_user_prestige/send_gift` 直接采信客户端增量并立即加钱包声望；每日上限只计算 `upper` 不截断，可无上限刷声望。 |
| G7-385 | 社交/邮箱 | 存在缺陷 P1 | `social/module.go:481-486`; `social/social.go:509-543` | 只读 `uploadStr/upload_str`，未兼容客户端 `type` 字段 → `add_qixi_record` 恒报格式错误；day 未夹取 1..7，ratio 缺省伪造 1。 |
| G7-386 | 师门/建设/名绩 | 已对齐 | `contentfill/service_sect.go:74-112`; `contentfill/content.go` materialLimits | 建材数量读钱包快照（>0 才回），上限按储宝库等级 360/420/510/600/720 + 窑坊 +150。 |
| G7-387 | 师门/建设/名绩 | 存在缺陷 P1 | `social/teacher.go:292-319` | 仅下发前 40 条；无 sign 任务前 8 条硬编码解锁；state=0 行无 text；运行中 state=2/cdTime=0；未实现 unlockcondition/cd。 |
| G7-407 | 家园/门客/家仆 | 存在缺陷 P1 | `worldmap/service.go:452-460,463-507` | `map_persons` 仅按 mid 过滤，不校验 employee.fjId 是否在有效房间集合；房被删除/换户型未重排时（如 update_home_attr isdeleted 未调 assignRooms）下发悬空 fjId，客户端可能 nil 崩溃。 |
| G7-432 | 师门/建设/名绩 | 已对齐 | `contentfill/service_teacher.go:83-118` | 师门货架每行带 `price/buyPrice/salePrice/priceUnit=gongxiandian`，购买确认价与服务端结算一致。 |
| G7-433 | 师门/建设/名绩 | 存在缺陷 P2 | `social/teacher.go:263-268` | `donateNum/donateMax` 都填当前可捐档位数量，无每日捐献计数与上限；面板恒显示 N/N。 |
| G7-434 | 师门/建设/名绩 | 存在缺陷 P1 | `social/teacher.go:23,42-46,701-729` | 勤建之志仅建档 10 点，无日恢复/日常产出（tasks 奖励无 diligent），加速用完即永久失效。 |
| G7-435 | 师门/建设/名绩 | 存在缺陷 P2 | `contentfill/service_festival.go:15-70`; `contentfill/state.go:46`; `contentfill/extensions/activities.json` | 活动名单读内嵌 `extensions/activities.json`（源自 fz_boot_server 上架清单，非官方 assets 快照），type=2 标记已看；但 `Activity.Signed` 无任何写入点，`isSign` 恒 N，未接签到模块真实状态。 |
| G7-436 | 师门/建设/名绩 | 不适用 | `contentfill/service_teacher.go:134-263`; `contentfill/module.go:108-109` | 师门商店在现行客户端无入口，属客户端产品可达性；Go 按官方路由保留实现。 |
| G7-437 | 师门/建设/名绩 | 不适用 | `contentfill/service_festival.go:106-200` | 首充/累充面板在现行客户端不可达；Go 实现官方路由，充值额缺省 0，仅测试后门造模拟额。 |
| G7-438 | 家园/房契/家具 | 已对齐 | `worldmap/service.go:606-638` | `get_all_rooms` 返回裸数组，空结果 `[]`，客户端 `MapIsEmpty` 判定正确。 |
| G7-439 | 家园/房契/家具 | 已对齐 | `homeland/land.go:542-617` | type1 半薪写 pay_base（工资/成本读实时值）、type2 延后 pay_time 并清薪资事务、type3 写 mobanSkill，效果有生效路径。 |
| G7-440 | 家园/房契/家具 | 存在缺陷 P0 | `shop/handlers_vault.go:270-337`; `homeland/furniture.go:1328-1421`; `economy/warehouse.go:50-296` | 仓库三套存储分裂：`get_ckitems_list` 读角色档 `ckitems`，`upload/get_client_data/get_ckitems_list_by_uid` 读写 `_homeland.storage`，`beput/outgoing/del_ckitems` 写 `_economy.warehouse`；列表与存取互不可见，uid 参数也被忽略，存在物品丢失/重复风险。 |
| G7-441 | 家园/房契/家具 | 已对齐 | `homeland/module.go:57,725-734`; `homeland/doc.go:135-142` | `get_land_info_by_dp` 作为扩展路由显式标注；无 boot 第二 get_house_store_list 分支切换问题。 |
| G7-442 | 家园/门客/家仆 | 存在缺陷 P2 | `homeland/life.go:97-120` | GM 家园测试位 type=7/8 只读 `dpId` 不认 `mid`，`datime` 按绝对时间戳写入；地皮缴费/回收测试不走真实地税流程。 |
| G7-457 | 社交/邮箱 | 存在缺陷 P2 | `social/content.go:96-112,235-254`; `social/social.go:258-271,275-307` | 头衔仍只下发 `rank==0` 列表；客户端 `__updateOnlyTitle` 只吃 rank!=0，rank 档头衔被过滤，语义仍反。 |
| G7-458 | 社交/邮箱 | 存在缺陷 P2 | `social/social.go:426-469,311-328`; `social/module.go:458-471` | 对外 userid/名字已用真实 userID/role.name；但祈福资料 `lv/menpai/sex/looks` 仍取客户端上行参数而非角色档，`get_group_rank` 仅回自己一条。 |
| G7-459 | 社交/邮箱 | 存在缺陷 P2 | `notice/module.go:69-76` | `get_help_document` 回 `{"url":""}`（非 nil），客户端 `url ~= nil` 仍打开空白页；应省略 url/回 nil 或配置真实地址。 |
| G7-460 | 社交/邮箱 | 存在缺陷 P2 | `mailbox/service.go:19-20,154-161`; `mailbox/store.go:146-214` | `EmailMaxNum=50` 只在列表上报，插入/投递不校验也不按优先级淘汰；邮箱可无限增长，与客户端文案不符。 |

## 缺陷按优先级修复建议

### P0（经济/扣款/发奖/越权/丢档）

- **G0-85**：`upload_map_extra` 按 `home.json` 大门/对联表价服务端结算并校验 id/余额，拒绝 0 价与未知项（官方 PHP 亦采信客户端 point，本条为私服加固）。
- **G0-91**：地税币种需定案：单机无元宝来源则统一改银票（`pay_unit=yinpiao`）并迁移旧事务；若保留官方 yuanbao 须补元宝来源或明确标注扩展，否则玩家缴税必败、土地被收回。
- **G3-49 / G3-52**：`add_currency_number(addType=guajiTask)` 接入 `record_id`/请求幂等键并持久化；拒绝空键/重复键，防重复领取 prestige（每次 5000）/yinpiao（每次 100 万）。
- **G4-139 / G7-343**：家园扣费写接口（transform_room/upload_map_extra/restore_user_map/update_home_attr/buy_homeland/upload_furniture_extra）补 `ver` 乐观锁与请求幂等键；目前仅 putin/remove 校验 ver。
- **G7-67 / G7-384**：服务端按 fgTemplate/事件自行计算并截断亲密度、声望（`min(add, CAP-got)`），停止采信客户端 addIntimacy/addPrestige，每日上限达到后拒绝入账。
- **G7-258**：`speed_up_teacher_task` 使用客户端交易号/请求键做幂等（当前键含 UnixNano），防止重试/连点重复扣 50 元宝。
- **G7-381**：`send_gift` 增加 `num` 上限校验并扣减送礼人背包（或校验持有数），禁止自送/互送凭空生成物品。
- **G7-440**：藏衣阁/悬兵洞收敛为唯一存储（建议以 `_economy.warehouse` 为真源），`get_ckitems_list`、`upload_client_data/get_client_data/get_ckitems_list_by_uid` 全部走同一账本并按 uid 解析目标角色。

### P1（玩法规则偏差）

- **G0-74**：补老农固定种子/绿肥货架（laonong001..003 按忠诚分级），并让 `get_npc_store_list/buy_npc_goods/del_buy_npc_time` 识别家园物品表。
- **G0-92 / G1-73**：领契/退票 `claimWindow` 由 7 天改为 3 天，与地契寿命和 worldmap 3 天窗口一致。
- **G2-134 / G2-146 / G3-21 / G6-34**：合并 `_contentFill.zhipai` 与 `_tasksystem.zhipai` 单一指派账；记录保存 reward_id/reward/is_get/费用/时间与镜像，接单扣费、领奖按记录幂等，查询/创建统一 05:00 日键。
- **G2-155**：`get_user_map` 在存档/房契异常时返回结构完整空图（含 afford/ver 等全部字段）而非 errcode，避免客户端初始化 nil 崩溃。
- **G4-142**：`transform_room` 重铺内置件时扣除/尊重 `builtin_removed`，已收起内置件不再出现。
- **G5-25 / G5-44 / G7-387**：师门任务列表按 type 全量下发、`sign` 不匹配直接剔除、按 unlockcondition/camp 计算 state 并补 text/cdTime；移除前 40 条和前 8 条硬编码。
- **G7-68**：`send_gift` 收礼、双向亲密度、声望/日标记改为单事务或补偿+幂等重做，避免收礼已写而声望失败留下半状态且不可重试。
- **G7-189**：师门商店改回官方“固定货架+清已售”语义，刷新不得随机更换商品。
- **G7-257**：挂机声望奖励统一入钱包 `prestige`（与 get_user_prestige 同源）；补齐背包不足提示；恒真倍率已移除，幂等键问题见 P0 对应项。
- **G7-337**：`get_affair_list` 按 biz_type 取 1/2，未处理/待办事务全量返回，仅裁剪已读/已处理旧消息，避免求购/拜访/闯门/拜年事务被发薪事务挤出（官方 PHP 同逻辑，本条为私服修复）。
- **G7-338**：`update_home_attr.pr_update` 同时接收并落库 `defaultZhongCheng`（写雇员属性），`cost` 按请求币种真扣或移除花费文案。
- **G7-344 / G7-345 / G7-347**：add/save employee 增加请求幂等键与按角色+游戏日的门客招募上限；空名单不造候选、不扣刷新费；fb301 预生成统一校验/扣沧浪帖且每日仅一次。
- **G7-382 / G7-383**：默认同门 3000 亲密度写入唯一账；补同门 NPC 每日礼物生产链并让 send/check/get 使用同一成员 uid 键。
- **G7-385**：`add_qixi_record` 兼容客户端 `type` 字段（保留 uploadStr 别名），day 夹取 1..7，ratio 缺省不伪造 1。
- **G7-407**：`map_persons` 过滤 `fjId` 不在有效房间集合的雇员；删房/迁移合并后立即 `assignRooms`，避免下发悬空房间导致进家崩溃。
- **G7-434**：勤建之志增加 05:00 日恢复或日常产出，`diligentLimit` 与恢复规则一致。

### P2（边界/契约/一致性）

- **G0-95**：`get_shenshi_reward` 在 objId 不匹配/为空时按同 mid 单人兜底。
- **G1-41**：GM `sectbuild_max` 按各建筑表内最大等级/上限设置，不固定 `lv=10`、`diligent=featscount=1e6`。
- **G1-66**：`map_furniture` 过滤挂到不存在/已删房间的孤儿家具。
- **G2-152**：登录 `hometch.switchs` 读取 `_map.home_switch`（反映关闭态）；补 GM 快速完成家园引导同步。
- **G3-28 / G3-29**：GM 重置同步清零服务端 `_shop.devote.today` 与指派次数（日期用 05:00）；社交每日声望上限改用 05:00 游戏日（`now-5h`）。
- **G5-39 / G7-212**：`homeland/person.go gameDay()` 改为本地时间减 5 小时后取日，对齐 05:00 日切。
- **G7-31**：门派振兴日次数纳入世界级导出/导入（v2 归档），或明确文档化不随角色档迁移。
- **G7-200**：易物堂多材料扣款收敛到单事务/单次更新；至少失败时补偿已扣项，避免部分扣款。
- **G7-433**：`donateInfo` 增加 05:00 日捐献计数 `donateNumDay` 与真实 `donateMax`，不再以档位数量充当次数。
- **G7-435**：签到状态由签到模块回写 `Activity.Signed`，活动红点按真实签到/领取状态计算（名单来源注明为 extensions 上架清单）。
- **G7-442**：`test_homeland` type=7/8 支持 mid 解析并走真实地税/回收流程，明确 datime 语义。
- **G7-457**：`get_user_prestige/add_user_prestige` 的 title 只回玩家持有的 rank!=0 头衔或明确空数组，rank==0 交客户端。
- **G7-458**：祈福资料 lv/menpai/sex/looks 改读角色档；`get_group_rank` 纳入同门成员并按服务端口径排序。
- **G7-459**：`get_help_document` 无配置时省略 `url` 键/回 nil（或配置真实帮助地址），避免客户端打开空白页。
- **G7-460**：邮箱投递/列表按 50 上限执行优先级淘汰并记日志，与客户端“满 50 自动删除”文案一致。
