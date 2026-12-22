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
//   - 拒绝时: HTTP 403 + 加密业务体 errcode=1 (见 guard.go)。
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
// 模块本身没有迁移; 注册时会按上述门禁包装每个 handler。app.go 目前尚未装配
// 本模块 (本任务只新增 internal/modules/gm), 装配后 OfficialPatterns 会自动
// 让 officialapi.InstallAll 跳过这些路径。
//
// # 官方校准的端点 (36 条官方路径; 含 51 条清单外的 test_currency_clear)
//
// TestController:
//
//	POST /api/v5/test_currency                        add/remove/set → wallet.Ledger
//	POST /api/v5/test_currency_clear                  官方清测试日志; 本仓库无日志表, no-op 成功
//	POST /api/v5/test_set_meridian_talent_page        m_meridianImprintings.mPageList
//	GET  /api/v5/test_delete_all_ui_themes            uiThemes=[] / usedUiId=default
//
// ChallengeDungeonController:
//
//	POST /api/v5/test_add_martial_currency            武学四币各 +1000 (wallet)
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
//	POST /api/v5/test_update_task                     tasks[task_id] 合并写入
//	GET  /api/v5/test_reset_task/{type}               0..7 → teacherTask 计数
//
// HangUpTaskController:
//
//	POST /api/v5/test_get_hang_task                   _hangup 调试账
//	POST /api/v5/test_update_hang_task                version/data 校验, reset 清账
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
//	POST /api/v5/test_exchange_goods                   itemId, num → 角色 items
//	POST /api/v5/test_other_skill                      梦境人物技能池
//	GET  /api/v5/delete_fond_dream_role                清南柯梦境进度
//
// AnniversaryController / DuanwuController:
//
//	GET  /api/v5/test_receive_anniversary_reward/{date}  记调试充值日期 (去重)
//	GET  /api/v5/test_reset_my_reward                  重置 _festivalState.boat
//
// CommonController:
//
//	GET  /api/v5/test_spend_plan/{action}/{type}[/{val}] 累充 spent / newpay / reset
//	GET  /api/v5/resetDailyRecord/{type}               type=1 每日孝敬
//
// WishController / ExamController / CrontabController:
//
//	GET  /api/v5/test_wish/{type}                      1..5 记清理标记; 6/7 重置累充
//	GET  /api/v5/delete_all_data / delete_user_point / delete_ciguan_redis
//	GET  /api/v5/crontab_count_zhengji / crontab_gen_exam_reward/{type}
//
// # 扩展路径 (客户端已上线, 不在官方 PHP 路由表, 9 条)
//
//	POST /api/v5/test_unlock_all_selfskill_style       颜料/后缀/描述系列全解锁
//	POST /api/v5/test_max_selfskill_zhaos              全部招式品质 4 + 满 6 词缀
//	POST /api/v5/test_fill_selfskill_zhaos             每本书补到 6 招
//	POST /api/v5/test_set_selfskill_quality            top/random/toggle
//	POST /api/v5/test_get_fist_task / test_update_fist_task   拳脚修行 (fist 账)
//	POST /api/v5/gm_fist_all                           拳脚一键全满
//	GET  /api/v5/test_yueka                            月卡 +30 天 (_shop privilege)
//	GET  /api/v5/delete_user_point_rank                清科举排名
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
//   - 科举/官职/雅士/梦境/挂机/任务: 本仓库尚无对应运行时, GM 写
//     _gmExam / _gmOfficial / _gmDaily / _gmAnniversary / _gmWish /
//     _dreamWorld / _hangup / tasks 等调试账, 重启/上传存档不丢, 但不会有
//     其他系统消费, 列在下面的 gaps。
//
// # Gaps (相对官方/Python 的已知差异)
//
//  1. 挂机域 (HangUpTaskController) 未移植: test_get/update_hang_task 只写
//     _hangup, 不会影响实际挂机收益。
//  2. 任务系统未移植: test_update_task 写角色档 tasks[task_id] (调试账),
//     未接入真实任务表; test_reset_task 的 6/7 只写 teacherTask 计数。
//  3. 科举/官职未移植: delete_all_data/delete_user_point/delete_ciguan_redis
//     清角色档 official* 与 _gmExam, 没有真实试卷/官职账。
//  4. 周年充值日期、官方祈福、端午奖励: 写 _gmAnniversary/_gmWish 与
//     _festivalState.boat, 不改变未移植的官方账本。
//  5. social 的默认同门没有 optedOut 语义: test_remove_menpai_team 清空
//     _social.group 后, 下一次 get_user_group 会按门派重新播种 5 位同门。
//  6. 南柯梦境/梦境人物未移植: test_other_skill/delete_fond_dream_role 只影响
//     _dreamWorld 调试账。
//  7. 自创武学的权威模块尚未移植: 招式按客户端表生成字段 (模板/颜色/词缀
//     均为真实键), 但书籍列表只在 _selfskill; 客户端上传存档会整体替换。
//  8. test_sect_build_action 的 type=14 (每日捐献) 无账可清, 与官方一致只回成功。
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
//  10. 幂等性: 官方 testCurrency add/remove、GM 加币/加物品都是累加语义,
//     本实现不把重复点击合并; 只有明确 set 语义的操作 (test_set_*、
//     test_receive_anniversary_reward 的日期集合) 是幂等的。
package gm
