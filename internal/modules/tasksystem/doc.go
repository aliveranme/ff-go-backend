// Package tasksystem 承接官方的任务系统与师门指派子集。
//
// # 领域边界
//
//   - 角色状态写在角色档的 _tasksystem 字段 (JSON), 按角色隔离;
//     等价于官方 Redis 里的 fzjh:{activity}:user:{uid} / task:{uid} /
//     tbl_weekly_task_record / tbl_task_record。
//   - 奖励经 economy 落账: 商品键先经内嵌商品目录解析成真物品/货币 id;
//     货币 (yinpiao/ningshendan/yuanbao/money 等) 走 economy 的货币账
//     (元宝的真源是 wallet.Ledger), 物品走角色档物品容器。未知商品一律
//     回官方 errcode, 绝不伪造成功。
//   - 历练配置来自 limitedTimeActivity / limitedTimeExperience /
//     limitedTimeGfit / limitedTimeGfitPZ 的官方子集, 内嵌为
//     assets/config.json + assets/goods.json, 运行时不访问外部仓库。
//   - dataVer 由注入的 *dataver.Counter 递增, 与客户端 ServerActionSystem
//     的会话内版本号语义一致。
//
// # 端点对照
//
//	端点                                        | 官方 Controller/method                 | 实现的规则                                                                 | 测试                                | 已知缺口
//	POST /api/v5/get_task_list                  | TaskSystemController:getTasksList      | 官方声明 GET, 客户端走 POST; 返回 task22 (DigongYiji) 周记录, 首次建 state=3, 已提交记录跨周重置 | TestTaskListEncrypted               | 只注册 POST; accept/finish/submit 不在本切片
//	POST /api/v5/get_training_task_list         | TaskSystemController:getTrainingTaskList | 与加分/领奖共用 _tasksystem 账; 返回 task_list/point/reward_list/reward_pool_list | TestTrainingPanelSharesLedgerWithPoint | 任务期过期时回退最近一期官方任务行
//	POST /api/v5/add_training_task_point        | TaskSystemController:addTrainingTaskPoint | tid 必须命中当天已选任务; 按 cnumber 计次, 达标加 needpoints/完成数; 完成上限 taskTimes | TestTrainingPointAndReward          | 特殊任务 meirijifen 不自动完成 (无每日任务积分来源)
//	POST /api/v5/get_training_task_reward       | TaskSystemController:getTrainingTaskReward | 校验活动开启/档位积分/giftId 归属; 标记领取后落账, 重放报已领取; isEmail=1 时物品走邮件 | TestTrainingPointAndReward          | giftId/isEmail/currencyVersion 可缺省 (官方必填); 发奖后状态写失败不补偿
//	POST /api/v5/refresh_training_task_list     | TaskSystemController:refreshTrainingTaskList | 全档位已领/今日完成数达上限拒绝; 扣 refreshMoney 元宝; 按权重重抽未完成任务 | TestTrainingRefreshEncrypted        | 同上的特殊任务差异; 扣费后退款用非幂等键
//	POST /api/v5/get_same_menpai_user_list      | TaskController:getSameMenpaiUserList   | type 0 列表/1 刷新; 同门不足 5 人拒绝刷新; 第 N 次刷新 = min((N-3)*10,100) 元宝; 品级 1-4 的碎银/元宝与耗时公式 | TestSameMenpaiListEncrypted         | 目录来自 role_saves (官方是门派排行榜 Redis), 最多 3 人
//	POST /api/v5/add_zhipai_task_record         | TaskController:addTaskRecord           | 校验当日候选/等级次数, 按候选 reward 扣碎银/元宝, 写入唯一 _tasksystem.zhipai.records 并镜像被指派人 | TestZhipaiSingleLedgerAssignAndClaim | 门客每日招募上限缺官方配置
//	GET  /api/v5/get_zhipai_task_record         | TaskController:getTaskRecord           | 今日 (05:00 起) 收/发记录 <=15 条倒序; 发出记录 reward=[]/is_get=nil | TestZhipaiSingleLedgerAssignAndClaim | 与 add/reward 共用单一账本
//	POST /api/v5/get_zhipai_task_reward         | TaskController:getTaskReward           | 每日 2 次上限; 按 reward_id 找本人当日记录; 未领取才落账并置 is_get | TestZhipaiRewardOnce                | 与 add/get 共用 _tasksystem.zhipai.records
//
// # 与官方/Python 的已知差异
//
//   - 官方记录落在 MySQL (tbl_weekly_task_record/tbl_task_record) + Redis 哈希;
//     这里统一落在角色档, 不建独立表, 与 activity/festival 的取舍一致。
//   - 官方 get_task_list 是 GET, 客户端实际用 POST; 为兼容客户端只注册 POST,
//     OfficialPatterns 同步声明 POST, GET 仍由官方 fallback 应答。
//   - 官方 read 请求的 activityId 与客户端发送的 activity_id 命名不一致;
//     两种键都接受。
//   - 官方 refresh/奖励要求 dataVer/currencyVersion/giftId/isEmail 全部存在
//     且合法, 客户端只发 activity_id+rid+dataVer; 这里只强制 activity+rid,
//     其余缺省 (giftId 取档位第一个礼包, isEmail=0, currencyVersion 取角色档),
//     严格化会直接拒掉真实客户端。
//   - 指派的碎银奖励官方由客户端本地加钱 (is_get 置位后只回 reward); 本仓库
//     以服务端为真源, 货币统一在服务端入账后再回 reward 字段。
//   - 官方背包满时把物品转邮件; 本服物品堆没有容量上限, isEmail=1 即视为
//     "物品全部走邮件", 与 anniversary 的取舍一致。
//   - 刷新任务扣费后若状态写入失败, 用新的幂等键退款; 与官方事务不同,
//     但不会吞掉玩家元宝。
package tasksystem
