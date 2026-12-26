// Package social 承接 fz_api/social_family.py 与 fz_api/teacher_build.py 的官方接口
// (共 29 条路由): 舍友送礼/收礼、好感度、师门声望、进境排行、默认同门、七夕祈福与牵线、
// 实名认证安全桩, 以及师门建设面板的 7 个按钮动作 + 5 个读数接口。
//
// # 领域边界
//
//   - 角色状态写在角色档的两个字段里 (JSON, 按角色隔离):
//     _social 对应 social_family_state.json 的分账户切片 (intimacy / sentGiftDay /
//     giftsIn / prestigeDay / wishes / qixi / realname / group),
//     _teacherBuild 对应 teacherbuild_state.json 的分师门档 (diligent / builds /
//     task / flags / taskNumDay)。建筑进度、挂机任务、许愿、实名登记都在这里。
//   - 余额一律走钱包 (wallet.Ledger): 师门声望 prestige, 师门建设用 gbpoint /
//     sgbpoint / reputation / renown / donate / bmaterials1..6 (以及捐献条件里出现的
//     amartial / dmartial / bmartial)。角色档里**不保留余额副本**, 与 Python 的
//     SECT_MONEY 口径一致, 不会出现第二份账。
//     diligent / featscount 不是币种 (钱包未登记), 留在 _teacherBuild。
//   - 物品奖励 (收礼) 经 economy.Service 落账; 它在角色锁内不可重入, 所以收礼先
//     在 roledata.Update 里清空待收槽, 再在锁外调用 economy.AddItem, 失败时把那一份
//     放回待收槽 (客户端重试即可)。
//   - dataVer 由注入的 *dataver.Counter 递增, 加在对象应答的 data.dataVer 上
//     (官方 __saveAction 语义)。客户端用 ipairs 读的裸数组应答 (get_group_rank /
//     get_user_group / get_all_intimacy / get_wish_list / get_qixi_record /
//     get_teacherBuild_list) 不能加字段, 因此不带 dataVer, 与 Python 一致。
//   - 运行数据来自模块内嵌的 assets/*.json：
//     family/family.lua (门派中文名 → id)、roleTitle/shengwangtouxian.lua
//     (rank==0 的师门声望头衔)、others/fgTemplate.lua (可赠送礼物白名单)、
//     others/bfrw.lua (默认同门候选 NPC)、family/sectLevel.lua (师门等级门槛)、
//     family/sectBuildInfo.lua (17 种建筑 × 各等级: 修筑度门槛/升名位资历/昌盛度门槛/
//     捐献档位/效果)、family/sectBuildDonate.lua (68 个捐献档位)、
//     family/sectBuildEffect.lua (taskul 日常次数上限)、family/tasks.lua (233 条师门日常)。
//   - 内容缺失时不猜: 未知 buildTypeId / donateId / taskId / wish_id / gift 一律回
//     官方 errcode + 中文 errmsg (客户端 PopText 分支), 不伪造成功。
//
// # 已实现 (29)
//
// 舍友送礼/收礼: check_has_gift, get_gift, send_gift。
// 好感度: get_user_intimacy, update_user_intimacy。
// 师门声望/排行/同门: add_user_prestige, get_user_prestige, get_group_rank,
// get_user_group, get_all_intimacy。
// 七夕: get_wish_list/{type}, upload_wish_data, record_wished_data,
// add_qixi_record, get_qixi_record。
// 实名: realname_auth, realname_send (安全桩, 见下)。
// 师门建设: build_teacherBuild, donate_teacherBuild, upgrade_teacherBuild,
// start_teacherBuild_task, finish_teacherBuild_task, stop_teacherBuild_task,
// speedUp_teacherBuild_task, get_teacherBuild_info, get_teacherBuild_list,
// get_teacherBuild_tasks, get_teacherBuild_donateInfo, updata_teacherBuild_flag。
//
// # 未实现 (路由不注册, 归属别处)
//
//   - get_help_document (GET /api/v5/get_help_document) 与 get_history_notice
//     (GET /api/v5/get_history_notice): 已由 internal/modules/notice 实现, 本包跳过。
//   - get_devote_list / get_devote_list_by_yuanbao: Python 里同属 social_family,
//     但已由 internal/modules/shop 实现 (贡献点货架必须和 shop 的种子/币种同源),
//     本包不再重复注册。
//   - get_teacherBuild_items: teacher_build.py 的 ENDPOINTS 里没有它, 本包不接管;
//     建材上限/货架归属未在 Go 侧接线。
//   - 七夕的 finish_qixi_task / get_qixi_task_info / get_qixi_reward 等属于
//     festival (action_festival.py), 不在本包。
//
// # 与 Python 原版的已知差异 / 缺口
//
//   - 跨角色写入 (送礼、双向好感度、祝福别人的愿) 需要 userID → 账号 的全局索引;
//     saves 只按 (账号, 角色) 存取。默认口径是"收礼人 = 同一账号下的另一个角色"
//     (单机/多角色账号可直接送礼); 多账号部署要用 Service.SetRecipientResolver
//     注入全局索引, 否则 send_gift 回 "对方不在本服"、update_user_intimacy 只记本侧、
//     get_wish_list/2 (别人的愿) 恒空、record_wished_data 找不到 owner。
//   - 礼物白名单用 fgTemplate.lua 的 item1..item20 (客户端真正允许赠送的那批),
//     Python 是"存在 Items.lua 里就算合法"。Items.lua 太大没有内嵌, 因此这里更严:
//     白名单外的 id 回 "没有这件礼物"。Python 允许的 canye* 前缀残页不再放行。
//     送礼不扣送礼人的库存 (官方契约里上行只有 to_uid/gift/num, 客户端本地扣),
//     收礼服务端落物品 (以服务端为真源, 比 Python 多一层; 若客户端也本地入包会重复)。
//   - 实名认证是**安全桩**: 只校验姓名非空 / 身份证 18 位 / 手机 11 位 / 验证码 4~6 位,
//     并按身份证生日算 isadult; 不接公安实名接口, 也不真的发短信 (realname_send 只回
//     GetTime()+60 的有效期)。验证码不落库比对。
//   - 默认同门: 按玩家门派名做种, 从 bfrw.lua 的 npc生成表 里稳定挑 5 位 (id 用
//     md5 前 6 位十六进制折算, 亲密度 3000), 与 Python 的 _ensure_group 同算法;
//     GM 的"退出师门小团队" (optedOut) 没有对应接口, 不做。
//   - 师门建设的启动资源 (gbpoint 5790 / sgbpoint 60 / 6 种建材各 360 / diligent 10)
//     在**首次触碰**师门接口时发一次 (角色档 _teacherBuild.seeded 门控, 钱包幂等键
//     保证重试不重复入账)。Python 靠 scripts/fz_currency_unify.py 迁移, 本包没有迁移脚本。
//   - 钱包记账与角色档写入不是同一个事务: 顺序是"校验 → 钱包扣/加 → 写角色档"。
//     钱包操作的幂等键由"事件 + 变更前状态"派生: finish 用 taskId+startTime+奖励键,
//     donate 用 donateId+修筑度+条件键, upgrade 用 buildTypeId+名位等级, 送礼声望用
//     "gift+对象+日期", 每日声望用日期+当日已得, 启动资源用 seed+币种; 因此客户端
//     重发同一请求不会重复发放。stop / speedUp 只写角色档 (diligent 不是币种), 不涉及
//     钱包。若钱包已记账而角色档写入失败, 钱包侧变更不回滚 (与 Python 的结构相同),
//     重试会因幂等键命中而只补写角色档。
//   - 捐献档位的 unlockcondition (师门等级/unionleave 等) 与 tasks.lua 的
//     unlockcondition 未逐条复刻 (Python 也未复刻); 只按 donatecondition 的建材门槛
//     和 sign/unlock_sign 的日常标记过滤。
//   - 师门日常 awards 里未登记成钱包币种的键 (拳脚属性等) 只回显在 reward 里、不落账;
//     Python 同样只处理 SECT_MONEY。
//   - familyId 只是上行参数: 角色档按角色存一份师门档, 不像 Python 会按 familyId
//     分档 (单角色单师门)。updata_teacherBuild_flag 仍拒绝 youxia / seclusion。
//   - 七夕牵线上报接受客户端 type 字段 (uploadStr 别名), 只校验
//     "天数;左;右;等级;文本键" 5 段; day 夹取 1..7, ratio 缺省 0 (不伪造 1)。
//   - 送礼/亲密度/声望全部服务端结算: 礼物收益按 fgTemplate 门派表+种子重算,
//     不采信客户端 addIntimacy/addPrestige; 每日亲密度 120 / 总 20000 / 每日
//     声望 500 服务端截断; 每日 05:00 日切; 扣减送礼人背包并拒绝自送/超量;
//     送礼人/收礼人角色档与钱包声望同一 SQLite 事务。
//   - 默认同门 3000 亲密度写入唯一 st.Intimacy 账; add_user_prestige 的 title
//     回空数组 (rank==0 交客户端自算, 服务端无 rank!=0 持有账); get_group_rank
//     纳入同门成员。
//   - 师门日常全量下发 (不再截前 40), sign 不匹配直接剔除, unlockcondition 按
//     钱包余额判 state; cd/camp/starttime/endtime 未随快照导出 (gap)。
//   - 师门捐献设每日计数/上限 (基础 3, 快照无 daydonate 效果); 勤建之志日恢复
//     规则缺官方配置, 仍只靠启动值+商店/活动产出。
package social
