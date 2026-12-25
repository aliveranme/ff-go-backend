# 官方行为覆盖

官方路由面：**769 条 method+path / 764 个端点名**全部入库并挂载。
未实现端点显式返回 `errcode=1, implemented=false`；不伪造成功。

## 已实现行为（807 个 Go 端点名，官方 764 个名称全覆盖）

| 域 | 端点 | 说明 |
| --- | --- | --- |
| 握手/更新 | `get_game_config`、`exchange_publickey`、`get_version_info`、`get_uuid`、`update_uuid`、`get_time`、`get_token`、`get_partition_list2` | JHHU02/FZJH03、签名、会话密钥持久化 |
| 本地扩展 | `get_hangUp_task_info`、`save_export_archive`、`save_import_archive`、`/local/recharge` | Python 单机扩展；默认受 `FF_SINGLE_PLAYER`/鉴权/生产门禁约束 |
| 账号 | 账号/角色/用户信息/实名/改名/钱包/日志 15 条 | 建号/建角色/-3 带档恢复/登录数据/渠道开关；实名只存掩码；可选 `FF_AUTH_MODE=token` 租户鉴权 |
| 支付 | `check_pay_sign` 本地短路（单机） | 命中本地商品目录当场发货并写钱包/月卡/累计充值，订单幂等；未知商品和 `off` 保持失败 |
| 存档 | `upload_user_file_3/4/5`、`download_user_file_2` | `primeryKey` 轮换、双层加密、隔离通道、5 槽、v1/v2 备份包 |
| 经济 | `getItemCount`、`getItemMap`、`addItemCount`、`refreshItemMapCache`、`view_currency_by_type`、`update_currency_by_type`、`add_currency_number`、`add_currency_by_type` | roledata 原子更新；yuanbao 账本双写；addType 幂等 |
| 邮件 | `get_email_info`、`read_email`、`get_email_reward`、`get_email_rewards_list`、`delete_email`、`delete_processed_emails`、`get_all_email_rewards` | 专用邮件表；领取幂等/失败回滚 |
| 上报 | `upload_acquisition_log`、`upload_client_error_message`、`upload_error_msg`、`upload_fzjh_stat`、`upload_weapon_repair_log`、`collect_spring_data` | fire-and-forget，固定 errcode 0 |
| GM/测试 | 七夕计数时间回拨 1 条 | 官方 CountController 测试路由；生产门禁；无管理库按官方空结果成功 |
| 签到 | 签到列表/领奖/历史补领 3 条 | 官方 SignController；_dailyMiscState；补签元宝、trans_id 幂等 |
| 好运来 | 买宝箱/清理保底/幸运点 3 条 | 官方 LuckyDrawController；角色档 _lucky；生产门禁 |
| 春节/端午 | 春节列表/状态/现世礼包/端午测试入口 5 条 | 官方 SpringFestival/Duanwu；_festivalState；测试门禁 |
| 兑换码 | get_voucher_prize/清理记录 3 条 | 官方 VoucherController；共享 _festivalState.voucher；生产门禁 |
| 活动 | 夺宝/名武录/藏经阁/宝库/历练/丹青阁/日常/醉仙楼/香囊/易金圩/通武积市/奇盒/消耗计划 共 40 条 | 状态在 `_activity`；抽奖/商店/领取原子化；dataVer |
| 节日 | 登录/元旦/春节/抽奖/DIY/兑换券/消费返利/元宝计划/招财/醒梦/练功/武门/锻造/好运/周年/七夕/龙舟/年兽/彩蛋/日历/限时礼包/新日常/分享/月卡/用户 共 72 条 | 状态在 `_festivalState`；官方快照内置；dataVer |
| 师门贡献测试 | 传承贡献/清残本/清请安 3 条 | 官方 DevoteController 测试路由；生产 uuid 门禁 |
| 诊断/测试 | testAes/coupon/商品/支付结果/server_check/test_api/health/test_response/书集积分/错误上报/节日初始化 11 条 | 官方散落闭包；无数据源明确失败，健康检查可用 |
| 定时任务 | clear_board/gen_menpai_reward/recycle_lands/refresh_activity/update_voucher/inherit_rollback/count_zhengji/gen_exam_reward/set_sole_title 9 条 | 官方 CrontabController；本服无全局榜/跨服地皮，安全任务 no-op，回滚不伪造 |
| 渠道/客户端数据 | DL/4399/YYH 通知、xs_check_login、get_md5_list、get_client_data_by_id 6 条 | 官方渠道控制器；无商户密钥/热更/客户端数据时明确失败，不伪造到账 |
| 更新检查 | check_cdn/check_connect/check_update/generate_update_files 4 条 | 官方 Update/CheckUpdate；无热更包返回 newest/未配置；测试路由门禁 |
| 分区迁移 | migrate_to_new_package/2 2 条 | 官方 PartitionController；本服无 email 主键，参数校验后按官方“邮箱不存在”失败 |
| 公钥握手 | get_publickey_2/verify_publickey/verify_publickey_2 3 条 | 官方 KeyController/Key2；本地握手简化，不下发密钥材料；仅本机单机 |
| 账号状态 | get_account_state/view_account_info 2 条 | 官方路由指向的 LoginController 方法缺失; 本服返回账号/角色元数据 |
| 安卓支付 | 微信/支付宝订单信息与异步回调 4 条 | 官方 Weixin/ZhifubaoPayController；无商户密钥不生成订单、不伪造成功；回调落事件表并拒绝 |
| 消息投递 | check_not_finished/message 等 | SQLite 保存待投递记录，按账号、角色和事件键去重，重启后重试 |
| 苹果支付 | apple_pay/get_order_id/订单状态/回执/日志/测试回执 6 条 | 官方 ApplePayController2；无外部验单不发钱；FF_PAY_TEST_KEY 仅记录测试回执 |
| 答题测试 | test_delete_answer_data 1 条 | 官方 AnswerSystemController 测试路由；生产门禁；清答题进度 |
| 香囊秘阁兑换 | exchange_award_to_sachet_new 1 条 | 官方 SachetAtticNew；顺序解锁/香囊钥匙/幂等发货 |
| 面具旧客户端 | buy_mask_piece 1 条 | 官方 MaskController 旧别名；复用美誉购买 |
| 自创武学测试 | test_add_zhaoTrait 1 条 | 官方 SelfcreatedController 测试路由；生产门禁；词缀追加 |
| 团体测试 | test_add_member/test_del_member 2 条 | 官方 GroupController 测试路由；生产 uuid 门禁；_social.groups |
| 新每日成长 | 成长信息/测试奖励 2 条 | 官方 DailyNewActivity；homeland/lunjian 只读角色档；测试路由门禁 |
| 广告统计 | 聚流宝转化/广告错误上报 2 条 | 官方 AdvertisementController；SQLite 有界事件表；普通 JSON |
| 散落域 | 榜单/排名2-3/称号/微榜/邮箱白名单/雅士/门派支援/切磋校验/收益日志/累充/挑战任务/商人事件 20 条 | 官方 Board/Yueka/SectBuild/Selfcreated/User/Common/ChallengeDungeon；角色档 _miscextra；11 个 race 测试 |
| 物品/背包/仓库 | useItem/使用商品(含 _2 别名)/校验/资源计数/兑换/消耗/背包升级/仓库存取删除/银票兑换 12 条 | 官方 Item/Store/Ckitems/User 控制器；角色档 _economy；10 个 race 测试 |
| 梦境/南柯 | 梦呓商品/购买/楼层/结算/角色上传/事件/续局/过期结算/南柯奖励/日志/奖励/测试宝箱 16 条 | 官方 DreamController；角色档；dataVer；按 run 回放；8 个 race 测试 |
| 存档导出/导入 | 命名备份及回环 ZIP 下载、上传 | Go 自有 v3 格式，迁移角色槽位、钱包和邮箱。单机和桌面复用同一还原服务，支持读取已有 v2 命名备份 |
| 论剑/比武 | 榜单/战报/次数/元宝/奖励/报名/战斗/上报/观战/卡片/记录/离场 17 条 | 选择有效本机角色，战报、结果和观战记录保存到 SQLite |
| 群英会 | 房间/战斗/段位/积分/特殊效果/奖励/晋级 | SQLite 房间和结算，本机快照对战，过期房间按轮次自动补结算 |
| 挑战副本 | 奇遇/进入/确认消耗/完成/领奖/查验/取消/重进/未完成查询 9 条 | 官方 ChallengeDungeon 状态机；角色档；dataVer |
| 自创武学 | 书库/创招/完成/学习/删除/颜色/描述系列/技能名后缀/成功率/属性设置 13 条 | 官方 SelfcreatedController；角色档 + 钱包；幂等回放 |
| 神兵 | 禁词/随机描述/神兵列表/淬炼/锻造/武学突破/元宝扣除/数据状态/升级/招式升级 11 条 | 账号级表 + 角色档；官方 Weapon/ChallengeDungeon 规则 |
| 珍品阁 | 奖池/抽奖/兑换 3 条 | 80/400 江湖令、15 抽保底 400018、兑换库存、receipt 幂等 |
| 内容补充 | 师门商店/指派任务/活动红点/节日地图/新春多档/师门振兴/祖师特性 19 条 | 官方 Task/Activity/SpringFestival 规则；共享表限次 |
| 传承/皮肤 | 传承链/下一代任务/师承技能/UI 主题/洗髓/自创武学道具/任务22 23 条 | 账号级表 + 角色档；官方等级/间隔/价格；并发单扣 |
| 面具/绑定/观影 | 面具制作/赠礼/升级、绑定/验证码、观影堂/特权、官职/政绩/周年/武学突破/冥币/优惠券 32 条 | 官方 PHP 校准；`miscsystems` 表 + 角色档；28 个 race 测试 |
| 地图商店剩余 | 土地礼物/龙舟/江湖历练/科举点/梦境奖励/七夕奖励/配置点/经验上限/威望/扩建房间/副本刷新 14 条 | 官方 PHP 语义；钱包幂等；dataVer |
| GM/测试 | 货币、续卷、招式、天赋页、充值、任务重置、自创武学、门派/武学调试 51 条 | 复刻官方 `!prod || uuid~fzjhtest` 守卫；36 官方 + 9 客户端扩展；7 条由 fist 跳过 |
| 日常/引导 | 日常点数/榜单/奖励/通知/回滚、引导任务、考试、登录元宝、门派红包、端午龙舟、香囊 41 条 | 按官方 Daily/Guidance/Sign 校准；状态 `_dailyMiscState`；周/日重置 |
| 家园 | 家具/房间/事务/地皮/赵页陪练/房契商店/测试入口 53 条 | 状态 `_homeland`；已按官方 PHP 校正扣费/hid/版本/事务/地皮规则；dataVer |
| 社交/师门 | 礼物/亲密度/声望/分组排行/心愿/七夕/结缘计数/实名入口 + 师门建造/捐赠/升级/任务 30 条 | 状态 `_social`/`_teacherBuild`；钱包唯一账本；幂等键；dataVer |
| 公告 | `get_history_notice`、`get_help_document` | 单机公告接到 Go 的本机说明页 |
| 拳脚/练功 | `create_fist_info`、`getFistFootInFo`、拳脚任务、天赋页、心身、技巧心得、练功体力 等 29 条 | 状态在角色档 `_fist`；技巧/心身/任务原子结算；带 dataVer |
| 经脉/顿悟 | 隐脉/通脉/破境/引导/修炼/练功/顿悟 28 条 | 状态在角色档 `_meridian`/`_insight`；内嵌经脉/顿悟快照；带 dataVer |
| 回收 | `get_recycle_activity_info`、`recycle_items` | 画影楼回收面具换纵横 |
| 商店 | 元宝商城/限时礼包/黑市/游商/NPC/声望/贡献点/门派功绩兑换/储物箱/历史 共 55 条 | 内嵌官方 store/limit/privilege/catalog 快照；购买单事务 + 收据幂等 |
| 切档 | `get_archive_list`、`switch_archive/{switchTo}`、`login`、`login_device`、`logout_device`、`get_partition_list`、`switch_partition`、`partition_clear`、清理类 共 21 条 | 单事务切槽；archive_* 表；不复制角色档 |
| 登录奖励 | `get_new_login_reward_Info`、`claim_all_new_login_reward`、`claim_single_new_login_reward` | 官方三张奖励表；循环/累计池；邮件/直发 |
| 钱包 | 内部账本（无客户端独立端点） | 整数余额、持久流水、幂等键、账号/角色分桶 |

## 业务差距

实时对战传输、公共地皮互访和部分排行榜指标见 [服务接管审计](takeover-audit.md)。

## 架构约束

- 新域只依赖 `roledata`（角色档原子更新）、`wallet`（账本）、`saves`、`officialapi.Responder`，不复制官方 Controller 继承。
- 所有修改经 `roledata.Update` 串行化；跨文件/账本操作先做幂等键与预检，失败不静默吞掉。
- 每个域自带 SQL 迁移、`OfficialPatterns()`、表驱动测试与 HTTP 加密往返测试。
- 内容表（Lua/JSON）未接入前，物品/商品类接口按 Python 保守行为处理并在 `doc.go` 标注缺口。
