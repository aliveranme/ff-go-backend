// Package gm 承接官方 GM/测试接口 (routes.php 的测试块与 fz_api/gm_test.py 的
// 51 条端点)。官方语义优先: currency/task/selfskill/zhao/talent/chongzhi 等
// 能落到既有账本的都真做; 其余模块尚未移植的域各用一个下划线调试字段, 并在
// 本文件明确标注 gap, 不再像私服旧实现那样"宽容兜底成功"。
//
// # 门禁 (官方 routes.php 原样复刻)
//
//	// PHP: if (!is_production() || strpos($req->getHeaderLine('uuid'), "fzjhtest") !== false)
//
// 官方只在非生产环境注册测试路由; 本实现始终注册, 但:
//
//   - 非生产环境: 放行。
//   - 生产环境: 只有 uuid 请求头包含 "fzjhtest" 的测试账号才放行。
//   - 拒绝时: 与官方未注册路由一致，返回 HTTP 404，不增加私有错误体。
//
// 组合根用 gm.WithProduction(cfg.IsProduction()) 把环境标志注入; 缺省按非生产
// 处理, 与官方 is_production() 缺省 dev 的环境一致。生产环境若完全不想暴露
// 路由, 则不要调用 Register —— 与官方"不注册"等价。
//
// # 组合根
//
//	gmMod := gm.New(
//		roleData, economyMod.Service(), walletMod.Ledger(), dataVer, proto, log,
//		gm.WithProduction(cfg.IsProduction()),
//	)
//	modules = append(modules, gmMod)
//
// 模块本身没有迁移; 注册时会按上述门禁包装每个 handler。app.go 已按上面的组合根
// 示例装配，OfficialPatterns 会自动让 officialapi.InstallAll 跳过这些路径。
//
// # 官方校准的端点 (36 条官方路径; 含 51 条清单外的 test_currency_clear)
//
// TestController:
//
//	POST /api/v5/test_currency                        add/remove/set → economy（元宝 wallet + 角色投影，其它角色档）
//	POST /api/v5/test_currency_clear                  官方清测试日志; 本仓库无日志表, no-op 成功
//	POST /api/v5/test_set_meridian_talent_page        m_meridianImprintings.mPageList
//	GET  /api/v5/test_delete_all_ui_themes            uiThemes=[] / usedUiId=default
//
// ChallengeDungeonController:
//
//	POST /api/v5/test_add_martial_currency            武学四币各 +1000 (economy/角色档, 与 shenbing/dailymisc 同源)
//	GET  /api/v5/test_add_zhao_currency               24 种续卷各 +1000 (角色 items)
//	GET  /api/v5/test_revert_anecdote                 轶闻值 = 90 (上限)
//
// SelfcreatedController:
//
//	POST /api/v5/test_add_zhaoNum                     书内招式 +n, 上限 49, 同步已学 Skill
//	POST /api/v5/test_clear_book                      清自创书学习状态 (skillId)
//	POST /api/v5/test_delete_book                     action=2/3/其他 (官方 required)
//	GET  /api/v5/delete_book_dayLimit                 清每日创作上限键
//
// TaskSystemController / TaskController:
//
//	POST /api/v5/test_update_task                     _tasksystem.weekly.task22
//	GET  /api/v5/test_reset_task/{type}               0..7 → 各模块真实计数 (日账日期写 05:00 游戏日)
//
// HangUpTaskController:
//
//	POST /api/v5/test_get_hang_task                   _hangup 真实 state (按 version 找任务)
//	POST /api/v5/test_update_hang_task                _hangup 真实 state, 72h 钳制/返回生效 start_time, reset 清账归零
//	POST /api/v5/test_update_yashi                    _shop.privilege.yashi_expired_time
//
// SectBuildController / UserController:
//
//	POST /api/v5/test_update_user_family              family.name/level
//	GET  /api/v5/test_remove_menpai_team              清 _social.group
//	POST /api/v5/test_sect_build_action               type 1..19 (钱包/师门档/养真丹)
//	GET  /api/v5/test_reset_sect_guidance             _meridian.guidanceCount=2
//	POST /api/v5/test_update_building_degree          _teacherBuild.builds[bid].exp
//	GET  /api/v5/test_delete_initial_meirongwan       清 _flags/_dayFlags 使用记录
//
// MessageController / ShopController / DreamController:
//
//	GET  /api/v5/test_chongzhi/{type}[/{key}]          1..4 元宝 / 5 月卡 / 礼包记录
//	POST /api/v5/test_exchange_goods                   itemId, num → 角色 items; forge_all/refine_all/sectbuild_max 一键扩展
//	POST /api/v5/test_other_skill                       _dreamworld.owned_skills + _mapshop.dream.skills
//	GET  /api/v5/delete_fond_dream_role                删除昨天以来 status=4 的南柯对局
//
// AnniversaryController / DuanwuController:
//
//	GET  /api/v5/test_receive_anniversary_reward/{date}  本服无充值日期账本, 明确回 errcode 1
//	GET  /api/v5/test_reset_my_reward                  重置 _festivalState.boat
//
// CommonController:
//
//	GET  /api/v5/test_spend_plan/{action}/{type}[/{val}] 累充 spent / newpay / reset
//	GET  /api/v5/resetDailyRecord/{type}               type=1 → _dailyMiscState.respect
//
// WishController / ExamController / CrontabController:
//
//	GET  /api/v5/test_wish/{type}                      1..5 清 _social/_dailyMiscState/_mapshop; 6/7/档位走 _festivalState
//	GET  /api/v5/delete_all_data / delete_user_point / delete_ciguan_redis
//	GET  /api/v5/crontab_count_zhengji / crontab_gen_exam_reward/{type}
//
// # 扩展路径 (客户端已上线, 不在官方 PHP 路由表, 13 条)
//
//	POST /api/v5/test_unlock_all_selfskill_style       颜料/后缀/描述系列全解锁
//	POST /api/v5/test_max_selfskill_zhaos              全部招式品质 4 + 满 6 词缀
//	POST /api/v5/test_fill_selfskill_zhaos             每本书补到 6 招
//	POST /api/v5/test_set_selfskill_quality            top/random/toggle
//	POST /api/v5/test_get_fist_task / test_update_fist_task   拳脚修行 (fist 账)
//	POST /api/v5/gm_fist_all                           拳脚一键全满
//	GET  /api/v5/test_yueka                            月卡 +30 天 (_shop privilege)
//	GET  /api/v5/delete_user_point_rank                清科举排名
//	POST /api/v5/gm_xinshen_max                        心神上限逐级升到顶 (fist progression)
//	POST /api/v5/gm_meridian_all                       隐脉全开 (meridian 域 ActivateAllHidden)
//	POST /api/v5/gm_shenbing_limit                     神兵携带/拥有上限 1..500 (角色档上限键)
//	POST /api/v5/gm_shenbing_weight                    批量/单把神兵重量 0..100000
//
// # 已由其它模块实现而跳过的路径 (7 条, 不重复注册)
//
//	fist 模块已实现 test_add_fist_feel_point、test_add_talent_page、
//	test_set_fist_branch_level、test_set_fist_reflect_level、
//	test_set_fist_technique_level、test_update_technique_feature、
//	test_add_liangong_tili。本包不注册这些 method+pattern, 也不加入
//	OfficialPatterns; 调用会落到 fist 的既有实现。
//
// # 状态归属
//
//   - 货币/物品: wallet.Ledger 与角色档 items (唯一账本)。
//   - 自创武学: _selfskill (JSON 字符串) + 角色档 selfCreatedSkillData。
//   - 师门建设: _teacherBuild (对象, 与 social 模块同键同形)。
//   - 经脉: _meridian (JSON 字符串, 与 meridian 模块同键同形)。
//   - 拳脚: _fist (JSON 字符串, 与 fist 模块同键同形)。
//   - 活动/累充: _festivalState (JSON 字符串, 与 festival 模块同键同形)。
//   - 特权: _shop.privilege.*_expired_time (与 shop 模块同键)。
//   - 挂机: _hangup (hanguptask 的 JSON 字符串 state, 同键同形) — get/update
//     按 version 定位真实任务并做 72h 钳制; reset 清 tasks/click/last 并归零
//     next_version。
//   - 任务系统: _tasksystem (JSON 字符串, 同键同形) — test_update_task 写
//     weekly.task22; test_reset_task 按类型清 zhipai/claimCount/menpai 等真实账。
//   - 科举/官职: _mapshop.exam.records + _misc.official +
//     officialType/officialAchievement 为真账; 清理不再写 _gmExam/_gmOfficial。
//   - 周年: 本服十载共此约按登录天数发放, 没有充值日期账本,
//     test_receive_anniversary_reward 明确回 errcode=1。
//   - 祈福/应缘/元宝计划: _social.wishes / _dailyMiscState.roommate /
//     _mapshop.seventh.open_mark / _festivalState.plan+ybconsume 为真账。
//   - 梦境: _dreamworld (JSON 字符串) 的 owned_skills 与 _mapshop.dream.skills。
//
// # Gaps (相对官方/Python 的已知差异)
//
//  1. test_receive_anniversary_reward 的官方"充值特惠"日期账本在本服没有
//     对应运行态, 端点明确返回未支持, 不写影子键/不伪造成功。
//  2. test_reset_task 的 type 1/2 对应官方 Redis 每日祈福/祝福次数上限,
//     本服 social 没有该上限, 等价于无需清理 (成功返回 no_daily_limit)。
//  3. test_update_task 只实现官方 TaskFactory 里本服存在的 task22
//     (DigongYiji); room/person/furniture 未移植, 明确回 errcode 1。
//  4. test_sect_build_action type=6: 本服没有 Redis pointsort 缓存, 昌盛度
//     直接读钱包 gbpoint; 返回当前真实余额并记日志, 不碰师门日常进度。
//  5. 七夕祈福 1/2 的每日次数限制未建模; test_wish 1/2 等价于无限制成功。
//  6. social 的默认同门没有 optedOut 语义: test_remove_menpai_team 清空
//     _social.group 后, 下一次 get_user_group 会按门派重新播种 5 位同门。
//  7. 自创武学的权威模块尚未移植: 招式按客户端表生成字段 (模板/颜色/词缀
//     均为真实键), 但书籍列表只在 _selfskill; 客户端上传存档会整体替换。
//  8. test_sect_build_action 的 type=14 (每日捐献) 无账可清, 与官方一致只回成功。
//  9. GM 清理的 officialType/officialAchievement/_flags/_dayFlags/_timeLimitFlags
//     属于客户端可上传字段; 若客户端不回调清本地, 旧存档上传仍可能覆盖。
//     serverOwnedFields 合并策略待 saves 域评估 (见修复记录)。
//  9. routes.php 测试块里其余端点 (test_add_zhaoTrait、add_prop、
//     test_dream_treasurebox、test_shuji_points、test_response、
//     reset_xianshilibao_points、init/clean_test_festival_data、
//     test_delete_my_point、test_gen_all_point、clean_voucher_record*、
//     chuancheng_devote、clear_devote_point、clear_canben_list、
//     partition_clear、generate_update_files、clear_api_data、
//     all_qixi_delete、modify_qixi_ctime、set_auction_time、make_servant_change、
//     test_remove_jiaju、clear_my_shop_record、reset_anniversary_reward_list、
//     add/del_money_ceiling、del_ckitems、delete_login_yuanbao_cache、
//     test_newdaily_award、test_inter_coupon、test_add/del_member、
//     test_warning_receipt、delete_day/bought_intelligence)
//     不在这 51 条客户端 GM 按钮清单内, 未移植; 由 officialapi fallback 明确回
//     "接口尚未实现" (errcode=1), 不会伪装成功。
//  10. 幂等性/审计: 官方 testCurrency add/remove、GM 加币/加物品都是累加语义,
//     本实现不把重复点击合并; 明确 set 语义的操作 (test_set_*、set、
//     test_receive_anniversary_reward 的日期集合、sectbuild_max) 幂等。
//     每次成功/失败应答都会写一条结构化 "gm audit" 日志 (账号/角色/路径/errcode);
//     权限门禁仍由 guard.go 统一执行，不因审计放宽。
//  11. test_currency/test_add_martial_currency 走 economy.Service 的货币账本，
//     与 shop/economy/homeland/dailymisc/shenbing 读取同一份余额 (元宝在
//     wallet.Ledger 并投影角色档; 其它币种在角色档)，不再由 GM 另写一份
//     wallet 角色桶。test_sect_build_action 的师门属性币种由 social 从
//     wallet.Ledger 读取，保持原路径。
//  12. sectbuild_max 按 social 内嵌官方 sect_buildings.json 的每个建筑最高档
//     设置 lv/exp、清施工状态并补齐 sgbpoint/renown/gbpoint/reputation 门槛；
//     不再固定 lv=10 / 1e6；diligent/featscount 没有权威上限快照，保持原值。
package gm
