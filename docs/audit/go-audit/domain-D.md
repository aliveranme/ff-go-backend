# 域 D（武学/拳脚/自创/神兵/经脉/心神/传承/战斗/副本/轶闻/挂机）Go 服务端逐项审查

审查对象：`F:\Projects\ff-go-backend`（只读审查，未修改 Go 代码）。输入：`docs/audit/go-audit/domain-D.json`（最新版，共 362 条）。

## 一、统计

| 结论 | 数量 |
|---|---:|
| 已对齐 | 133 |
| 存在缺陷 | 54 |
| 不适用 | 174 |
| 无法确认 | 1 |
| **合计** | **362** |

- 缺陷分级：**P0 15 条**（去重后 11 个独立问题：G4-110=G7-350 情报定价；G3-109=G7-188 待下载继承人迁移；G4-122=G7-279 挑战副本邮件奖励；G4-120=G7-278 匆匆了事发奖）、**P1 12 条**、**P2 27 条**。
- 本表逐项覆盖 `domain-D.json` 当前全部 362 个 id，无省略；结论列只取 已对齐/存在缺陷/不适用/无法确认 四值，P0/P1/P2 标注在「说明与建议」首部。
- `G7-521/G7-522` 在最新生成物中归属 `domain-E.json`（通用/存档），不在 `domain-D.json`，故本表不列。
- `不适用` 主要为客户端 Lua/客户端数据表/构建期数据或 Python 私服 GM 扩展；Go 服务端未实现对应入口或 Go 架构天然规避。
- 分级口径：P0=经济/扣款/发奖/越权/丢档；P1=玩法规则偏差；P2=边界/校验/兼容/展示。

## 二、逐项审查表

| 编号 | 模块 | 结论 | Go 证据 | 说明与建议 |
|---|---|---|---|---|
| G0-17 | 战斗/PVP | 存在缺陷 | internal/modules/account/login_payload.go:67-90；internal/modules/saves/handler.go:190-227 | P2：登录/下载路径均未向角色档下发 `_flags.PVP战斗状态=离线模式`；客户端 BaseMap:__connectWeb 仍可能尝试连 PVP/读本地 MapPvp。建议：三条下发路径补写该 flag，确保单机离线 PVP 拦截。 |
| G0-51 | 传承/回归 | 已对齐 | internal/modules/inheritskin/inherit.go:422-446；internal/modules/inheritskin/doc.go:119-120 | 官方 PHP DreamController::getDreamSkills 无服务端 35 章闸，客户端 CommonResults 自拦；Go 与官方基线一致。Python 自测要求的服务端 errcode 2 是私服扩展门槛，不构成 Go 缺陷；如产品要服务端强拦再按 _mapStates.fb35 补。 |
| G0-115 | 练功 | 不适用 | internal/modules/meridian/action.go:1-285；internal/modules/hanguptask/doc.go:1-100 | 纯客户端/练功数值与 UI（打坐读书加速、倍率、面板刷新、GM 经脉页），Go 服务端不参与打坐/读书/挂机收益计算也不提供对应路由，天然不触发。 |
| G0-116 | 练功/传承 | 不适用 | internal/modules/meridian/action.go:1-285；internal/modules/hanguptask/doc.go:1-100 | 纯客户端/练功数值与 UI（打坐读书加速、倍率、面板刷新、GM 经脉页），Go 服务端不参与打坐/读书/挂机收益计算也不提供对应路由，天然不触发。 |
| G0-117 | 练功/客户端 | 不适用 | internal/modules/meridian/action.go:1-285；internal/modules/hanguptask/doc.go:1-100 | 纯客户端/练功数值与 UI（打坐读书加速、倍率、面板刷新、GM 经脉页），Go 服务端不参与打坐/读书/挂机收益计算也不提供对应路由，天然不触发。 |
| G0-119 | 武学 | 已对齐 | internal/modules/meridian/insight.go:27-376；internal/modules/fist/service.go:662-706 | 6 个领悟接口已实现（get/start/cancel/complete/fuse/advance），按表算时长/熟练度并扣尘世感悟；特性领悟扣 CharacterPoint。 |
| G0-120 | 武学/GM | 不适用 | internal/modules/gm/handlers_selfskill.go:1-230；internal/modules/gm/handlers_task.go:1-110 | GM 一键学会/满级与技能等级封顶为 Python GM 扩展或客户端规则；Go GM 只有官方 test_* 路由（add_zhaoNum/clear_book 等），无批量写武学入口，不存在脏写路径。 |
| G0-121 | 传承 | 已对齐 | internal/modules/inheritskin/inherit.go:422-446 | get_other_skills 以 skill id 为 key 构建 list map，天然按 id 去重，不会与服务端列表重复。 |
| G0-122 | 心神 | 已对齐 | internal/modules/fist/service.go:1002-1036,1095-1100 | 提升心神上限消耗按 min(deplete, 基础 jingMax) 计算，stage1→2=100，与客户端基础口径一致。 |
| G0-123 | 心神 | 已对齐 | internal/modules/fist/service.go:1078-1100 | 直接读角色档 jing/jingMax，缺省 100/100，不依赖不存在的 roles/full.json 或旧账号映射。 |
| G0-124 | GM/经脉 | 不适用 | internal/modules/meridian/action.go:1-285；internal/modules/hanguptask/doc.go:1-100 | 纯客户端/练功数值与 UI（打坐读书加速、倍率、面板刷新、GM 经脉页），Go 服务端不参与打坐/读书/挂机收益计算也不提供对应路由，天然不触发。 |
| G0-125 | GM/心神 | 不适用 | internal/modules/gm/module.go:24-95 | Python 私服 GM 扩展 gm_xinshen_max；Go 仅移植官方 test_* 路由，无此入口。 |
| G0-126 | 神兵/升级 | 已对齐 | internal/modules/economy/content.go:180-205；internal/modules/economy/state.go:45-55 | upgrade_user_bag 四类档位分离：type3=godweaponCarry 写 bagShenBingNumLimit/ArsenalLevel，type5=godweaponhold 写 shenBingNumLimit/WeaponHoldLevel，不再落 1000..1094。 |
| G0-127 | 神兵/登录 | 存在缺陷 | internal/modules/account/login_payload.go:67-90；internal/modules/economy/state.go:49-51；internal/modules/economy/content.go:180-205 | P2：神兵上限状态写在 _economy.arsenalLevel/weaponholdLevel（已与 warehouseLevel 分离），但登录响应未下发 arsenal_level/weaponhold_level（也不含 bagShenBingNumLimit/shenBingNumLimit 反查），客户端仓库/神兵面板等级可能显示默认。建议：登录按档位表反查并下发把数与档位。 |
| G0-128 | 神兵/GM | 不适用 | internal/modules/shenbing/module.go:24-115 | 纯客户端 GM 神兵面板按钮崩溃（_currWeapon 未设），Go 服务端无对应入口。 |
| G1-12 | 心神/协议 | 已对齐 | internal/modules/fist/service.go:942-958,1038-1074 | getXinShenLevel 返回 1 起的 stage 并 clamp 1..last，不返回 0；三接口字段完整。 |
| G1-13 | 心神/数值 | 已对齐 | internal/modules/fist/service.go:1002-1036,1095-1100 | 提升心神上限消耗按 min(deplete, 基础 jingMax) 计算，stage1→2=100，与客户端基础口径一致。 |
| G1-15 | 传承/数值 | 已对齐 | internal/modules/inheritskin/inherit.go:422-446；internal/modules/inheritskin/doc.go:119-120 | 传承请教“阅历/35 章门槛”按官方基线由客户端自拦（PHP 无此闸）；Go 对无历史/越界回 errcode2 与 Python 探针可兼容。若要求服务端强拦属扩展需求，另行实现。 |
| G1-24 | 武学 | 不适用 | internal/modules/inheritskin/skills.go:109-145（仅先贤书案） | 武学学习/准备/使用条件、废案武学展示与加载顺序均为客户端 Lua/数据表；Go 服务端无技能准备/战斗过滤逻辑，不触碰这些分支。 |
| G1-25 | 武学/构建 | 不适用 | internal/modules/inheritskin/skills.go:109-145（仅先贤书案） | 武学学习/准备/使用条件、废案武学展示与加载顺序均为客户端 Lua/数据表；Go 服务端无技能准备/战斗过滤逻辑，不触碰这些分支。 |
| G1-26 | 武学 | 不适用 | internal/modules/inheritskin/skills.go:109-145（仅先贤书案） | 武学学习/准备/使用条件、废案武学展示与加载顺序均为客户端 Lua/数据表；Go 服务端无技能准备/战斗过滤逻辑，不触碰这些分支。 |
| G1-27 | 武学/崩溃 | 不适用 | internal/modules/inheritskin/skills.go:109-145（仅先贤书案） | 武学学习/准备/使用条件、废案武学展示与加载顺序均为客户端 Lua/数据表；Go 服务端无技能准备/战斗过滤逻辑，不触碰这些分支。 |
| G1-28 | 武学/数据 | 不适用 | internal/modules/inheritskin/skills.go:109-145（仅先贤书案） | 武学学习/准备/使用条件、废案武学展示与加载顺序均为客户端 Lua/数据表；Go 服务端无技能准备/战斗过滤逻辑，不触碰这些分支。 |
| G1-29 | 武学 | 不适用 | internal/modules/inheritskin/skills.go:109-145（仅先贤书案） | 武学学习/准备/使用条件、废案武学展示与加载顺序均为客户端 Lua/数据表；Go 服务端无技能准备/战斗过滤逻辑，不触碰这些分支。 |
| G1-30 | 武学/客户端载入 | 不适用 | internal/modules/inheritskin/skills.go:109-145（仅先贤书案） | 武学学习/准备/使用条件、废案武学展示与加载顺序均为客户端 Lua/数据表；Go 服务端无技能准备/战斗过滤逻辑，不触碰这些分支。 |
| G1-31 | 武学/崩溃 | 不适用 | internal/modules/inheritskin/skills.go:109-145（仅先贤书案） | 武学学习/准备/使用条件、废案武学展示与加载顺序均为客户端 Lua/数据表；Go 服务端无技能准备/战斗过滤逻辑，不触碰这些分支。 |
| G1-32 | 武学/战斗 | 不适用 | internal/modules/inheritskin/skills.go:109-145（仅先贤书案） | 武学学习/准备/使用条件、废案武学展示与加载顺序均为客户端 Lua/数据表；Go 服务端无技能准备/战斗过滤逻辑，不触碰这些分支。 |
| G1-33 | 武学/展示 | 不适用 | internal/modules/inheritskin/skills.go:109-145（仅先贤书案） | 武学学习/准备/使用条件、废案武学展示与加载顺序均为客户端 Lua/数据表；Go 服务端无技能准备/战斗过滤逻辑，不触碰这些分支。 |
| G1-37 | 武学/GM | 不适用 | internal/modules/gm/handlers_selfskill.go:1-230；internal/modules/gm/handlers_task.go:1-110 | GM 一键学会/满级与技能等级封顶为 Python GM 扩展或客户端规则；Go GM 只有官方 test_* 路由（add_zhaoNum/clear_book 等），无批量写武学入口，不存在脏写路径。 |
| G1-38 | 武学/存档 | 不适用 | internal/modules/gm/handlers_selfskill.go:1-230；internal/modules/gm/handlers_task.go:1-110 | GM 一键学会/满级与技能等级封顶为 Python GM 扩展或客户端规则；Go GM 只有官方 test_* 路由（add_zhaoNum/clear_book 等），无批量写武学入口，不存在脏写路径。 |
| G1-39 | 武学/GM | 不适用 | internal/modules/gm/handlers_selfskill.go:1-230；internal/modules/gm/handlers_task.go:1-110 | GM 一键学会/满级与技能等级封顶为 Python GM 扩展或客户端规则；Go GM 只有官方 test_* 路由（add_zhaoNum/clear_book 等），无批量写武学入口，不存在脏写路径。 |
| G1-43 | 武学/数值 | 不适用 | internal/modules/gm/handlers_selfskill.go:1-230；internal/modules/gm/handlers_task.go:1-110 | GM 一键学会/满级与技能等级封顶为 Python GM 扩展或客户端规则；Go GM 只有官方 test_* 路由（add_zhaoNum/clear_book 等），无批量写武学入口，不存在脏写路径。 |
| G1-44 | 武学/数值 | 不适用 | internal/modules/gm/handlers_selfskill.go:1-230；internal/modules/gm/handlers_task.go:1-110 | GM 一键学会/满级与技能等级封顶为 Python GM 扩展或客户端规则；Go GM 只有官方 test_* 路由（add_zhaoNum/clear_book 等），无批量写武学入口，不存在脏写路径。 |
| G1-48 | 地图/场景 | 不适用 | internal/modules/worldmap/overview.go:18-70 | 华山村/隐居地 fb05 地图、NPC、总览图与连通性是客户端地图数据与构建流程；Go 服务端只处理家园地图（worldmap），不持有 fb05 地图/NPC 定义。 |
| G1-49 | 地图/基线 | 不适用 | internal/modules/worldmap/overview.go:18-70 | 华山村/隐居地 fb05 地图、NPC、总览图与连通性是客户端地图数据与构建流程；Go 服务端只处理家园地图（worldmap），不持有 fb05 地图/NPC 定义。 |
| G1-50 | 地图/场景 | 不适用 | internal/modules/worldmap/overview.go:18-70 | 华山村/隐居地 fb05 地图、NPC、总览图与连通性是客户端地图数据与构建流程；Go 服务端只处理家园地图（worldmap），不持有 fb05 地图/NPC 定义。 |
| G1-51 | 地图/崩溃 | 不适用 | internal/modules/worldmap/overview.go:18-70 | 华山村/隐居地 fb05 地图、NPC、总览图与连通性是客户端地图数据与构建流程；Go 服务端只处理家园地图（worldmap），不持有 fb05 地图/NPC 定义。 |
| G1-53 | 地图/场景 | 不适用 | internal/modules/worldmap/overview.go:18-70 | 华山村/隐居地 fb05 地图、NPC、总览图与连通性是客户端地图数据与构建流程；Go 服务端只处理家园地图（worldmap），不持有 fb05 地图/NPC 定义。 |
| G1-54 | 地图/NPC | 不适用 | internal/modules/worldmap/overview.go:18-70 | 华山村/隐居地 fb05 地图、NPC、总览图与连通性是客户端地图数据与构建流程；Go 服务端只处理家园地图（worldmap），不持有 fb05 地图/NPC 定义。 |
| G1-55 | 地图/布局 | 不适用 | internal/modules/worldmap/overview.go:18-70 | 华山村/隐居地 fb05 地图、NPC、总览图与连通性是客户端地图数据与构建流程；Go 服务端只处理家园地图（worldmap），不持有 fb05 地图/NPC 定义。 |
| G1-56 | 地图/引用 | 不适用 | internal/modules/worldmap/overview.go:18-70 | 华山村/隐居地 fb05 地图、NPC、总览图与连通性是客户端地图数据与构建流程；Go 服务端只处理家园地图（worldmap），不持有 fb05 地图/NPC 定义。 |
| G1-57 | 地图/展示 | 不适用 | internal/modules/worldmap/overview.go:18-70 | 华山村/隐居地 fb05 地图、NPC、总览图与连通性是客户端地图数据与构建流程；Go 服务端只处理家园地图（worldmap），不持有 fb05 地图/NPC 定义。 |
| G1-59 | 地图/NPC | 不适用 | internal/modules/worldmap/overview.go:18-70 | 华山村/隐居地 fb05 地图、NPC、总览图与连通性是客户端地图数据与构建流程；Go 服务端只处理家园地图（worldmap），不持有 fb05 地图/NPC 定义。 |
| G1-60 | 地图/NPC | 不适用 | internal/modules/worldmap/overview.go:18-70 | 华山村/隐居地 fb05 地图、NPC、总览图与连通性是客户端地图数据与构建流程；Go 服务端只处理家园地图（worldmap），不持有 fb05 地图/NPC 定义。 |
| G1-91 | 拳脚/协议 | 已对齐 | internal/modules/fist/service.go:537-603 | 已实现 get_talent_page_count/get_talent_info/switch_talent_page，页数 clamp(10..12) 与 max(talentPage,配置) 一致。 |
| G1-92 | 拳脚/崩溃 | 已对齐 | internal/modules/fist/service.go:182-238 | branchInfo 按分支只返回本分支技巧，technologyList 补全有特性但无 techLv 的技巧（Lv1），避免客户端 nil。 |
| G1-93 | 拳脚/状态 | 已对齐 | internal/modules/fist/service.go:776-838,1187-1259 | reset_fist_technique 更新 pageReset/退回感悟点/删 TechLv/CharInUse/CharUnused；GM 写等级走 filterFeatures，Go 无 cleared 隐藏字段。 |
| G1-102 | 神兵/GM | 不适用 | internal/modules/shenbing/doc.go:90-111；internal/modules/economy/content.go:180-205 | 神兵一键发放/500 上限/GM 展示字段/重量合并等均为 Python GM 扩展或客户端 repair 规则；Go 神兵模块只实现官方 11 条端点与 cuilian 账，无 gmDesc/gmEffct/gmWeight/weapon_gm 扩展。 |
| G1-103 | 神兵/存档 | 已对齐 | internal/modules/shenbing/service.go:113-139 | get_user_shenbings 读角色档 shenBingItems 本体并补缺失 typeDesc；不依赖另一套路径或占位反查。 |
| G1-104 | 神兵/数值 | 不适用 | internal/modules/shenbing/doc.go:90-111；internal/modules/economy/content.go:180-205 | 神兵一键发放/500 上限/GM 展示字段/重量合并等均为 Python GM 扩展或客户端 repair 规则；Go 神兵模块只实现官方 11 条端点与 cuilian 账，无 gmDesc/gmEffct/gmWeight/weapon_gm 扩展。 |
| G1-105 | 神兵/登录 | 已对齐 | internal/modules/economy/state.go:45-55；internal/modules/economy/content.go:192-203 | 登录/读档不把神兵上限强制写回 99，合法档位字段不被覆盖。 |
| G1-106 | 神兵/数值 | 不适用 | internal/modules/shenbing/doc.go:90-111；internal/modules/economy/content.go:180-205 | 神兵一键发放/500 上限/GM 展示字段/重量合并等均为 Python GM 扩展或客户端 repair 规则；Go 神兵模块只实现官方 11 条端点与 cuilian 账，无 gmDesc/gmEffct/gmWeight/weapon_gm 扩展。 |
| G1-108 | 神兵/展示 | 不适用 | internal/modules/shenbing/doc.go:90-111；internal/modules/economy/content.go:180-205 | 神兵一键发放/500 上限/GM 展示字段/重量合并等均为 Python GM 扩展或客户端 repair 规则；Go 神兵模块只实现官方 11 条端点与 cuilian 账，无 gmDesc/gmEffct/gmWeight/weapon_gm 扩展。 |
| G1-109 | 神兵/存档 | 不适用 | internal/modules/shenbing/doc.go:90-111；internal/modules/economy/content.go:180-205 | 神兵一键发放/500 上限/GM 展示字段/重量合并等均为 Python GM 扩展或客户端 repair 规则；Go 神兵模块只实现官方 11 条端点与 cuilian 账，无 gmDesc/gmEffct/gmWeight/weapon_gm 扩展。 |
| G1-110 | 神兵/客户端 | 不适用 | internal/modules/shenbing/doc.go:90-111；internal/modules/economy/content.go:180-205 | 神兵一键发放/500 上限/GM 展示字段/重量合并等均为 Python GM 扩展或客户端 repair 规则；Go 神兵模块只实现官方 11 条端点与 cuilian 账，无 gmDesc/gmEffct/gmWeight/weapon_gm 扩展。 |
| G1-112 | 神兵/GM | 不适用 | internal/modules/shenbing/doc.go:90-111；internal/modules/economy/content.go:180-205 | 神兵一键发放/500 上限/GM 展示字段/重量合并等均为 Python GM 扩展或客户端 repair 规则；Go 神兵模块只实现官方 11 条端点与 cuilian 账，无 gmDesc/gmEffct/gmWeight/weapon_gm 扩展。 |
| G1-113 | 神兵/客户端 | 不适用 | internal/modules/shenbing/doc.go:90-111；internal/modules/economy/content.go:180-205 | 神兵一键发放/500 上限/GM 展示字段/重量合并等均为 Python GM 扩展或客户端 repair 规则；Go 神兵模块只实现官方 11 条端点与 cuilian 账，无 gmDesc/gmEffct/gmWeight/weapon_gm 扩展。 |
| G2-17 | 传承 | 存在缺陷 | internal/modules/inheritskin/inherit.go:273-370,520-531；internal/modules/inheritskin/doc.go:91-96 | P1：finishNextRoleTask 直接采信并落盘客户端 roleData，只改 userid/name/inheritCount，不按客户端白名单重建角色级 state，也不清空白名单外字段；旧客户端/改包可把拳脚、自创、师门、比武等前世进度带入继承人。建议：按官方/客户端白名单在服务端重建继承人档，非白名单服务端状态清空，旧角色归档仅保留请教快照。 |
| G2-18 | 传承 | 已对齐 | internal/modules/inheritskin/inherit.go:520-531 | Go 直接落盘客户端上行继承人 roleData（保留 equips/monthFenShenFu/baseCkLimit 等字段），不主动裁掉。 |
| G2-19 | 传承 | 存在缺陷 | internal/modules/account/login_payload.go:67-80；internal/modules/inheritskin/inherit.go:52-65 | P2：传承次数服务端以 inheritskin_chain 完成条数为准，canInherit 用链计数；但登录响应 role.inheritCount 恒写 0，与链/角色档口径不一致，客户端显示/门槛读取可能漂移。建议：登录用 chain 计数回填，去掉多处口径。 |
| G2-20 | 传承 | 不适用 | internal/modules/inheritskin/inherit.go:589-632 | 典籍等级与锻造知识是客户端 literaryBox 派生（客户端规则）；Go 无锻造知识持久化账，不会沿用旧知识。 |
| G2-28 | 传承/重置 | 不适用 | internal/modules/account/module.go:1-120 | Go 没有 0→1 转生重置角色接口（重置由存档导入/新档完成），不存在 inheritCount 清理口径问题。 |
| G2-34 | 武学 | 已对齐 | internal/modules/meridian/service.go:88-121,205-211 | 养真丹仅读写 economy 物品账（ygpill），无 meridian.ygpill 镜像或默认 999 回退。 |
| G2-70 | GM/经脉 | 已对齐 | internal/modules/meridian/service.go:646-693；internal/modules/meridian/state.go:82-96,160-175 | 师门指点以单账 GuidanceCount 为准，执行扣减与 GM test_reset_sect_guidance 均改同一字段，按周重置。 |
| G2-71 | GM/拳脚 | 已对齐 | internal/modules/fist/service.go:82-100,1106-1259 | GM test_* 写拳脚前均 ensureUnlocked；get_fist_info 门禁为 unlocked，GM 写入后自动解锁。 |
| G2-72 | GM/拳脚 | 存在缺陷 | internal/modules/gm/handlers_task.go:102-190；internal/modules/hanguptask/state.go:101-125 | P2：GM test_get/update_hang_task 把 _hangup 当 JSON 对象读写，而 hanguptask 模块把 _hangup 存为结构化 JSON 字符串；read 恒空、update/reset 会以扁平对象覆盖整账，导致挂机记录丢失/无法重置。建议：GM 走 hanguptask.Service 的状态读写与 reset，统一 schema。 |
| G2-73 | GM/自创 | 已对齐 | internal/modules/saves/document.go:244-285；internal/modules/account/login_payload.go:99-106 | _inherit_flags 随角色档保存且合并时客户端权威（仅家园引导服务端保护），Go 无“写内存不上传”的开关实现问题。 |
| G2-74 | GM/自创 | 存在缺陷 | internal/modules/dailymisc/handlers_debug.go:91-110；internal/modules/inheritskin/props.go:21-39；internal/modules/inheritskin/state.go:173-230 | P1：add_prop 写 dailymisc 私有 _dailyMiscState.prop，而 inherit_skin 的 get_propList/use_create_prop/use_improve_prop 读 _misc.prop；两本道具账分裂，GM/活动加的创作卷轴在自创面板看不到也用不了。建议：add_prop 统一写 _misc.prop（与本模块 propsOf/consumeProp 同一账本），并校验 propId 与负数下限。 |
| G2-75 | GM/心神 | 已对齐 | internal/modules/fist/service.go:1078-1100 | 直接读角色档 jing/jingMax，缺省 100/100，不依赖不存在的 roles/full.json 或旧账号映射。 |
| G2-76 | GM/心神 | 已对齐 | internal/modules/fist/service.go:1078-1100 | Go 无 30 秒属性缓存，每次请求从 roledata 读取最新档；GM/存档修改立即生效。 |
| G2-79 | GM/武学 | 不适用 | internal/modules/gm/handlers_selfskill.go:1-230；internal/modules/inheritskin/content.go:190-204 | GM 面板、师傅请教等级、废案武学展示/动画/条件与数据补丁均为客户端 Lua/构建数据；Go 服务端无技能教学/准备校验或 activeZhao 冷却读取。 |
| G2-80 | GM/神兵 | 不适用 | internal/modules/gm/handlers_selfskill.go:1-230；internal/modules/inheritskin/content.go:190-204 | GM 面板、师傅请教等级、废案武学展示/动画/条件与数据补丁均为客户端 Lua/构建数据；Go 服务端无技能教学/准备校验或 activeZhao 冷却读取。 |
| G2-81 | GM/武学 | 不适用 | internal/modules/gm/handlers_selfskill.go:1-230；internal/modules/inheritskin/content.go:190-204 | GM 面板、师傅请教等级、废案武学展示/动画/条件与数据补丁均为客户端 Lua/构建数据；Go 服务端无技能教学/准备校验或 activeZhao 冷却读取。 |
| G2-82 | 武学 | 不适用 | internal/modules/gm/handlers_selfskill.go:1-230；internal/modules/inheritskin/content.go:190-204 | GM 面板、师傅请教等级、废案武学展示/动画/条件与数据补丁均为客户端 Lua/构建数据；Go 服务端无技能教学/准备校验或 activeZhao 冷却读取。 |
| G2-83 | 武学 | 不适用 | internal/modules/gm/handlers_selfskill.go:1-230；internal/modules/inheritskin/content.go:190-204 | GM 面板、师傅请教等级、废案武学展示/动画/条件与数据补丁均为客户端 Lua/构建数据；Go 服务端无技能教学/准备校验或 activeZhao 冷却读取。 |
| G2-84 | 武学 | 不适用 | internal/modules/gm/handlers_selfskill.go:1-230；internal/modules/inheritskin/content.go:190-204 | GM 面板、师傅请教等级、废案武学展示/动画/条件与数据补丁均为客户端 Lua/构建数据；Go 服务端无技能教学/准备校验或 activeZhao 冷却读取。 |
| G2-85 | 武学 | 不适用 | internal/modules/gm/handlers_selfskill.go:1-230；internal/modules/inheritskin/content.go:190-204 | GM 面板、师傅请教等级、废案武学展示/动画/条件与数据补丁均为客户端 Lua/构建数据；Go 服务端无技能教学/准备校验或 activeZhao 冷却读取。 |
| G2-86 | 武学/数据 | 不适用 | internal/modules/gm/handlers_selfskill.go:1-230；internal/modules/inheritskin/content.go:190-204 | GM 面板、师傅请教等级、废案武学展示/动画/条件与数据补丁均为客户端 Lua/构建数据；Go 服务端无技能教学/准备校验或 activeZhao 冷却读取。 |
| G2-87 | 武学/数据 | 不适用 | internal/modules/gm/handlers_selfskill.go:1-230；internal/modules/inheritskin/content.go:190-204 | GM 面板、师傅请教等级、废案武学展示/动画/条件与数据补丁均为客户端 Lua/构建数据；Go 服务端无技能教学/准备校验或 activeZhao 冷却读取。 |
| G2-88 | 武学/数据 | 不适用 | internal/modules/gm/handlers_selfskill.go:1-230；internal/modules/inheritskin/content.go:190-204 | GM 面板、师傅请教等级、废案武学展示/动画/条件与数据补丁均为客户端 Lua/构建数据；Go 服务端无技能教学/准备校验或 activeZhao 冷却读取。 |
| G2-89 | 武学/数据 | 不适用 | internal/modules/gm/handlers_selfskill.go:1-230；internal/modules/inheritskin/content.go:190-204 | GM 面板、师傅请教等级、废案武学展示/动画/条件与数据补丁均为客户端 Lua/构建数据；Go 服务端无技能教学/准备校验或 activeZhao 冷却读取。 |
| G2-90 | 武学/数据 | 不适用 | internal/modules/gm/handlers_selfskill.go:1-230；internal/modules/inheritskin/content.go:190-204 | GM 面板、师傅请教等级、废案武学展示/动画/条件与数据补丁均为客户端 Lua/构建数据；Go 服务端无技能教学/准备校验或 activeZhao 冷却读取。 |
| G2-91 | 武学/数据 | 不适用 | internal/modules/gm/handlers_selfskill.go:1-230；internal/modules/inheritskin/content.go:190-204 | GM 面板、师傅请教等级、废案武学展示/动画/条件与数据补丁均为客户端 Lua/构建数据；Go 服务端无技能教学/准备校验或 activeZhao 冷却读取。 |
| G2-92 | 武学/数据 | 不适用 | internal/modules/gm/handlers_selfskill.go:1-230；internal/modules/inheritskin/content.go:190-204 | GM 面板、师傅请教等级、废案武学展示/动画/条件与数据补丁均为客户端 Lua/构建数据；Go 服务端无技能教学/准备校验或 activeZhao 冷却读取。 |
| G2-93 | 武学/数据 | 不适用 | internal/modules/gm/handlers_selfskill.go:1-230；internal/modules/inheritskin/content.go:190-204 | GM 面板、师傅请教等级、废案武学展示/动画/条件与数据补丁均为客户端 Lua/构建数据；Go 服务端无技能教学/准备校验或 activeZhao 冷却读取。 |
| G2-94 | 武学/数据 | 不适用 | internal/modules/gm/handlers_selfskill.go:1-230；internal/modules/inheritskin/content.go:190-204 | GM 面板、师傅请教等级、废案武学展示/动画/条件与数据补丁均为客户端 Lua/构建数据；Go 服务端无技能教学/准备校验或 activeZhao 冷却读取。 |
| G2-95 | 经脉 | 已对齐 | internal/modules/meridian/service.go:88-121,205-211 | 隐脉养真丹读钱包/物品真账本，异常显式报错，不回退镜像 999。 |
| G2-96 | 心神 | 已对齐 | internal/modules/fist/service.go:930-999 | getXinShenValue/getXinShenLevel/getXinShenRecoverStartTime 返回 curr/max/level/time 完整字段，无 500 风险。 |
| G2-97 | 心神 | 存在缺陷 | internal/modules/fist/service.go:1078-1093 | P2：jingNow 只在观察到的 role.jing != JingSeen 时清空 JingSpent；GM/存档把 jing 重设为同值时 JingSpent 不清零，仍误报资源不足（缺少角色档版本/mtime 判据）。建议：以角色档修改序号/版本或显式重置信号作缓存键，变化即清零 JingSpent。 |
| G2-98 | 自创/战斗 | 不适用 | internal/modules/selfskill/state.go:219-270 | 自创武学新战斗接入与书架下标查表为客户端 Lua；Go 自创模块只按数据 id/全串维护书本与招式存档，不生成客户端技能配置。 |
| G2-99 | 自创/书架 | 不适用 | internal/modules/selfskill/state.go:219-270 | 自创武学新战斗接入与书架下标查表为客户端 Lua；Go 自创模块只按数据 id/全串维护书本与招式存档，不生成客户端技能配置。 |
| G2-102 | 自创/道具 | 已对齐 | internal/modules/selfskill/service.go:198-237,997-1011,1139-1205；internal/modules/inheritskin/props.go:50-93 | 创作成功率计入 active prop 的 successRateAdd，一次创作后清除；已有 propActive 时拒绝重复使用；启发/灵感/神思加成来自 props 表。 |
| G2-103 | 自创/存档 | 已对齐 | internal/modules/selfskill/state.go:90-140,184-217 | Go 用 map 读取 creating，空对象归一为 None；缺 id 不抛异常（边界以 0 处理）。 |
| G2-104 | 自创/道具 | 已对齐 | internal/modules/selfskill/service.go:407-456,1139-1205 | Go 的 propActive 是全局单槽不绑定书籍，删书不会留下悬挂绑定；无需按书清理。 |
| G2-105 | 自创/战斗 | 存在缺陷 | internal/modules/selfskill/service.go:182-236 | P2：CreateZhao 在已有 creating 时沿用旧 templateId，未校验/用本次上行 methods 的 SkillByThird 模板回填；旧档 templateId 失效时客户端 SkillCreator 查不到模板。建议：methods 有效时回填 templateId=SkillByThird(methods).ID。 |
| G2-106 | 自创/技能 | 已对齐 | internal/modules/selfskill/state.go:219-270 | findBook 支持数据 id 与 userid_selfCreatedSkill_x 全串/后缀匹配，delete/learn 同口径。 |
| G2-108 | GM/自创 | 不适用 | internal/modules/gm/handlers_selfskill.go:1-230 | 客户端 GM TestLayer 刷新/清除回调问题；Go GM 已提供 clear/delete/add_zhaoNum 接口，客户端刷新行为不属服务端。 |
| G2-109 | GM/自创 | 不适用 | internal/modules/gm/handlers_selfskill.go:1-230 | 客户端 GM TestLayer 刷新/清除回调问题；Go GM 已提供 clear/delete/add_zhaoNum 接口，客户端刷新行为不属服务端。 |
| G2-110 | GM/自创 | 不适用 | internal/modules/gm/handlers_selfskill.go:1-230 | 客户端 GM TestLayer 刷新/清除回调问题；Go GM 已提供 clear/delete/add_zhaoNum 接口，客户端刷新行为不属服务端。 |
| G2-111 | GM/自创 | 已对齐 | internal/modules/gm/handlers_selfskill.go:169-216 | test_add_zhaoNum 写 books 同时 syncLearnedZhaos 同步 role.selfCreatedSkillData 对应 Skill 的 zhaos。 |
| G2-112 | 自创/存档 | 存在缺陷 | internal/modules/selfskill/state.go:113-126,210-217 | P2：normalize 的 nextId 只扫描 books 忽略 creating；旧账 creating.id 较大时，成书后 nextId 仍停在较小值，下一本新书可能复用已有 id 覆盖客户端 createdSkillData。建议：maxID 同时纳入 creating 的 id。 |
| G2-113 | 自创/存档 | 已对齐 | internal/modules/selfskill/service.go:976-988,1139-1205 | creatingPayload 回显 propActive 镜像到 creating.prop，创作/成书清空；重登可读。 |
| G2-114 | 神兵/书匣 | 不适用 | internal/modules/shenbing/content.go:230-326；internal/modules/gm/handlers_misc.go:37-70 | 典籍等级浮点边界、锻造列表刷新与 gm_forge_all 整箱覆盖均为客户端逻辑/Python GM 扩展；Go 无 gm_forge_all 与 literaryBox 下发，不存在整箱覆盖。 |
| G2-115 | 神兵/锻造 | 不适用 | internal/modules/shenbing/content.go:230-326；internal/modules/gm/handlers_misc.go:37-70 | 典籍等级浮点边界、锻造列表刷新与 gm_forge_all 整箱覆盖均为客户端逻辑/Python GM 扩展；Go 无 gm_forge_all 与 literaryBox 下发，不存在整箱覆盖。 |
| G2-119 | 书匣/神兵 | 不适用 | internal/modules/shenbing/content.go:230-326；internal/modules/gm/handlers_misc.go:37-70 | 典籍等级浮点边界、锻造列表刷新与 gm_forge_all 整箱覆盖均为客户端逻辑/Python GM 扩展；Go 无 gm_forge_all 与 literaryBox 下发，不存在整箱覆盖。 |
| G2-147 | 任务/自创 | 已对齐 | internal/modules/inheritskin/tasks.go:19-40；internal/modules/inheritskin/state.go:144-171 | task22 带 week 字段，读取/接取/完成/提交均 rollTask 跨周清回 IDLE，同周幂等。 |
| G2-148 | 经脉/存档 | 存在缺陷 | internal/modules/meridian/imprintings.go:242-333；internal/modules/saves/document.go:129-161 | P0：经脉印记镜像未接入存读档：reconcileImprintings 仅单测调用（全仓无生产调用者），serverOwnedFields 也未含 m_meridianImprintings/_meridianImprintMirror；旧档/备份上传可把 mPageList 清空且服务端无法补回 → 丢档。建议：在保存上传/下载/导入路径调用 SyncImprintings（导入 authoritative=true，普通上传 false）并把印记镜像并入服务端字段。 |
| G2-157 | 挂机 | 存在缺陷 | internal/modules/hanguptask/service.go:106-167；internal/modules/hanguptask/doc.go:39 | P1：stop_hang_up_task 找不到匹配挂机记录时回 errcode 2 参数异常，未按规则返回 phantom 零奖励结算让客户端收尾；配合客户端 update 每帧重试会形成请求风暴（GM 重置/删档/回滚可触发）。建议：无记录/已过期/重复停止返回 errcode 0 + 零奖励结算（phantom=true，不写钱包、不动仍在进行的记录）。 |
| G2-158 | 挂机 | 已对齐 | internal/modules/hanguptask/service.go:56-61,113-155,349-366 | start 同任务允许 requested==current 或 requested+1==current 重放；stop 只按 taskID + 版本/calStartTime 容错回放，版本漂移可对齐。 |
| G2-159 | 挂机 | 已对齐 | internal/modules/hanguptask/service.go:136-153 | 服务端不复算收益（reward 只审计存），无 startExtra/配置缺失导致的结算失败路径。 |
| G2-160 | 挂机/协议 | 不适用 | internal/modules/hanguptask/service.go:252-282 | 客户端 Http 重试/自动结算退避/启动上传错误语义问题；Go 接口均以 HTTP 200 + errcode 业务码返回，不制造网络层重试。 |
| G2-161 | 挂机 | 不适用 | internal/modules/hanguptask/service.go:252-282 | 客户端 Http 重试/自动结算退避/启动上传错误语义问题；Go 接口均以 HTTP 200 + errcode 业务码返回，不制造网络层重试。 |
| G2-162 | 挂机 | 存在缺陷 | internal/modules/hanguptask/request.go:42-56；internal/modules/hanguptask/service.go:73-81 | P2：start_hang_up_task 只校验 extra 是对象，不校验 kongfu/luck/inheritAddition/shiSiZhenValue 为有限数字；缺失/非法请求仍会落挂机记录，埋下客户端无法收尾的旧局。建议：按规则要求四项必填有限数字，缺失立即业务拒绝且不落记录。 |
| G2-163 | 挂机 | 已对齐 | internal/modules/hanguptask/service.go:168-198 | get_hangUp_yashi_time 实时读取 _shop.privilege.yashi_expired_time 并按 start→min(now,72h,expiry) 计算，续费雅士自动延长加成区间，不冻结在开始时刻。 |
| G2-164 | 协议/挂机 | 不适用 | internal/modules/hanguptask/service.go:252-282 | 客户端 Http 重试/自动结算退避/启动上传错误语义问题；Go 接口均以 HTTP 200 + errcode 业务码返回，不制造网络层重试。 |
| G2-174 | 武学/自创 | 无法确认 | internal/modules/selfskill/service.go:132-260,263-349；internal/modules/selfskill/doc.go:60-67 | Go 仅实现每日 1 本、5 秒创作锁、10 本上限、6 招/5 被动与幂等；官方后台 config_selfwx_* 的元宝/货币扣费与次数/CD 不在仓库，缺官方基线无法核对。 |
| G3-01 | 地图/客户端 | 不适用 | internal/modules/worldmap/doc.go:25-32；internal/modules/dailymisc/handlers_debug.go:201-220 | 金牛武馆全图分支与弹层按钮命中区为客户端 UI；Go 按官方返回 mid/map 数据，challengemap_leave 对 type 1/2/3 正常处理。 |
| G3-02 | 地图/副本 | 不适用 | internal/modules/worldmap/doc.go:25-32；internal/modules/dailymisc/handlers_debug.go:201-220 | 金牛武馆全图分支与弹层按钮命中区为客户端 UI；Go 按官方返回 mid/map 数据，challengemap_leave 对 type 1/2/3 正常处理。 |
| G3-40 | 自创武学 | 已对齐 | internal/modules/selfskill/content.go:187-201；internal/modules/selfskill/gen.go:77-163 | 词缀按品质选 1xxxx/3xxxx/4xxxx 档并过滤 effect1<=0 负面条；品质 4 固定 6 槽分三正面家族；只消费有数值规则的词缀，不补造 zhaosTrait。 |
| G3-41 | 自创武学 | 已对齐 | internal/modules/selfskill/content.go:187-201；internal/modules/selfskill/gen.go:77-163 | 词缀按品质选 1xxxx/3xxxx/4xxxx 档并过滤 effect1<=0 负面条；品质 4 固定 6 槽分三正面家族；只消费有数值规则的词缀，不补造 zhaosTrait。 |
| G3-42 | 自创武学 | 已对齐 | internal/modules/selfskill/content.go:187-201；internal/modules/selfskill/gen.go:77-163 | 词缀按品质选 1xxxx/3xxxx/4xxxx 档并过滤 effect1<=0 负面条；品质 4 固定 6 槽分三正面家族；只消费有数值规则的词缀，不补造 zhaosTrait。 |
| G3-43 | 拳脚 | 已对齐 | internal/modules/fist/service.go:182-238,662-706 | 首次领悟在 charInUse 为空时写 charInUse，已有装备才写 charUnused；branchInfo 补全有特性的无 techLv 技巧。 |
| G3-44 | 拳脚 | 已对齐 | internal/modules/fist/service.go:182-238,662-706 | 首次领悟在 charInUse 为空时写 charInUse，已有装备才写 charUnused；branchInfo 补全有特性的无 techLv 技巧。 |
| G3-45 | 拳脚/存档 | 存在缺陷 | internal/modules/fist/state.go:136-147；internal/modules/fist/service.go:690-694 | P2：读档 normalize 只把多槽 charUnused 截成末条，不把“charInUse 空、charUnused 有 1 条”的老档迁移到装备位；老档首次特性显示为未装备。建议：一次性 v1 迁移：charInUse 为空且 charUnused 非空时迁首条入 inUse，并写迁移版本标记。 |
| G3-46 | 拳脚/GM | 不适用 | internal/modules/fist/state.go:136-147 | Go 无 featureMigrateV 版本化迁移，也没有“每次读取把 charUnused 挪进 charInUse”的搬运逻辑，不存在该自动搬移问题。 |
| G3-55 | 挑战地图/账本 | 存在缺陷 | internal/modules/miscextra/extras.go:445-530；客户端 ChallengeClearTimes.lua:105 | P0：get_challengemap_task_reward 服务端 grantItem 真发物品同时把 reward 数组返回；客户端 ChallengeClearTimes:105 又 fromNetworkGrantGoods 本地再发一次，无去重标记，双账本/可能双计。建议：服务端只发一次并以服务端账为权威，回包不含可二次发放的 reward 或增加已发标记；与客户端统一单一发奖方。 |
| G3-86 | GM/武学 | 不适用 | internal/modules/gm/module.go:24-95 | Go GM 无“武学满级/批量技巧”接口（仅官方 test_* 路由），不存在知识武学误处理或批量中断。 |
| G3-87 | GM/武学 | 不适用 | internal/modules/gm/module.go:24-95 | Go GM 无“武学满级/批量技巧”接口（仅官方 test_* 路由），不存在知识武学误处理或批量中断。 |
| G3-89 | 武学/详情 | 不适用 | internal/modules/selfskill/state.go:90-140 | 武学详情表/动画/描述/武器资源、11 重关系注册、突破配置与主动技数据补丁均为客户端资源与构建数据；Go 服务端不持有 skillRes/activeZhao 表也不生成动画映射。 |
| G3-90 | 武学/详情 | 不适用 | internal/modules/selfskill/state.go:90-140 | 武学详情表/动画/描述/武器资源、11 重关系注册、突破配置与主动技数据补丁均为客户端资源与构建数据；Go 服务端不持有 skillRes/activeZhao 表也不生成动画映射。 |
| G3-91 | 武学/数据 | 不适用 | internal/modules/selfskill/state.go:90-140 | 武学详情表/动画/描述/武器资源、11 重关系注册、突破配置与主动技数据补丁均为客户端资源与构建数据；Go 服务端不持有 skillRes/activeZhao 表也不生成动画映射。 |
| G3-92 | 武学/动画 | 不适用 | internal/modules/selfskill/state.go:90-140 | 武学详情表/动画/描述/武器资源、11 重关系注册、突破配置与主动技数据补丁均为客户端资源与构建数据；Go 服务端不持有 skillRes/activeZhao 表也不生成动画映射。 |
| G3-93 | 武学/动画 | 不适用 | internal/modules/selfskill/state.go:90-140 | 武学详情表/动画/描述/武器资源、11 重关系注册、突破配置与主动技数据补丁均为客户端资源与构建数据；Go 服务端不持有 skillRes/activeZhao 表也不生成动画映射。 |
| G3-94 | 武学/描述 | 不适用 | internal/modules/selfskill/state.go:90-140 | 武学详情表/动画/描述/武器资源、11 重关系注册、突破配置与主动技数据补丁均为客户端资源与构建数据；Go 服务端不持有 skillRes/activeZhao 表也不生成动画映射。 |
| G3-95 | 武学/武器 | 不适用 | internal/modules/selfskill/state.go:90-140 | 武学详情表/动画/描述/武器资源、11 重关系注册、突破配置与主动技数据补丁均为客户端资源与构建数据；Go 服务端不持有 skillRes/activeZhao 表也不生成动画映射。 |
| G3-96 | 武学/客户端 | 不适用 | internal/modules/selfskill/state.go:90-140 | 武学详情表/动画/描述/武器资源、11 重关系注册、突破配置与主动技数据补丁均为客户端资源与构建数据；Go 服务端不持有 skillRes/activeZhao 表也不生成动画映射。 |
| G3-97 | 武学/我的武学 | 不适用 | internal/modules/selfskill/state.go:90-140 | 武学详情表/动画/描述/武器资源、11 重关系注册、突破配置与主动技数据补丁均为客户端资源与构建数据；Go 服务端不持有 skillRes/activeZhao 表也不生成动画映射。 |
| G3-98 | 武学/我的武学 | 不适用 | internal/modules/selfskill/state.go:90-140 | 武学详情表/动画/描述/武器资源、11 重关系注册、突破配置与主动技数据补丁均为客户端资源与构建数据；Go 服务端不持有 skillRes/activeZhao 表也不生成动画映射。 |
| G3-99 | 武学/详情 | 不适用 | internal/modules/selfskill/state.go:90-140 | 武学详情表/动画/描述/武器资源、11 重关系注册、突破配置与主动技数据补丁均为客户端资源与构建数据；Go 服务端不持有 skillRes/activeZhao 表也不生成动画映射。 |
| G3-100 | 武学/我的武学 | 不适用 | internal/modules/selfskill/state.go:90-140 | 武学详情表/动画/描述/武器资源、11 重关系注册、突破配置与主动技数据补丁均为客户端资源与构建数据；Go 服务端不持有 skillRes/activeZhao 表也不生成动画映射。 |
| G3-101 | 武学/突破 | 不适用 | internal/modules/selfskill/state.go:90-140 | 武学详情表/动画/描述/武器资源、11 重关系注册、突破配置与主动技数据补丁均为客户端资源与构建数据；Go 服务端不持有 skillRes/activeZhao 表也不生成动画映射。 |
| G3-102 | 武学/数据生成 | 不适用 | internal/modules/selfskill/state.go:90-140 | 武学详情表/动画/描述/武器资源、11 重关系注册、突破配置与主动技数据补丁均为客户端资源与构建数据；Go 服务端不持有 skillRes/activeZhao 表也不生成动画映射。 |
| G3-105 | 传承/存档 | 已对齐 | internal/modules/inheritskin/inherit.go:273-370,490-531 | decodeRoleData 解开 {roleData:{}} 包装；finish 先 writeHeirSave 预落盘再切链；heirName 存于 pending 并写入继承档；数组尾段 tail(roleSecond) 原样保留。 |
| G3-106 | 传承/存档 | 已对齐 | internal/modules/inheritskin/inherit.go:273-370,490-531 | decodeRoleData 解开 {roleData:{}} 包装；finish 先 writeHeirSave 预落盘再切链；heirName 存于 pending 并写入继承档；数组尾段 tail(roleSecond) 原样保留。 |
| G3-107 | 传承/存档 | 已对齐 | internal/modules/inheritskin/inherit.go:273-370,490-531 | decodeRoleData 解开 {roleData:{}} 包装；finish 先 writeHeirSave 预落盘再切链；heirName 存于 pending 并写入继承档；数组尾段 tail(roleSecond) 原样保留。 |
| G3-108 | 传承/存档 | 已对齐 | internal/modules/inheritskin/inherit.go:273-370,490-531 | decodeRoleData 解开 {roleData:{}} 包装；finish 先 writeHeirSave 预落盘再切链；heirName 存于 pending 并写入继承档；数组尾段 tail(roleSecond) 原样保留。 |
| G3-109 | 传承/存档 | 存在缺陷 | internal/modules/savetransfer/snapshot.go:35-138；internal/modules/savetransfer/progress_store.go:34-97 | P0：传承已切槽但客户端未下载窗口内，v2 导出只含 account_slots 对应 role_saves，不含待下载 pending 继承人的 role_saves/第二元素与传承链，迁移后备份缺新角色 → 丢档。建议：导出并入 pending nextRole.roleData/roleSecond 与 lineage/heirs，并清洗 nextRole/heir。 |
| G3-110 | 传承/存档 | 存在缺陷 | internal/modules/savetransfer/snapshot.go:35-138；internal/modules/savetransfer/progress_store.go:20-97 | P0：v2 导出/导入只覆盖角色档、钱包、邮箱、账户元数据；inheritskin_chain/theme/wash_record 与 lineage 前世快照未随包迁移，迁移后传承历史/皮肤/任务/道具/书案记录丢失 → 丢档。建议：把继承链、皮肤账、任务账、道具账与前世快照纳入迁移包。 |
| G3-111 | 传承/游戏 | 存在缺陷 | internal/modules/inheritskin/doc.go:91-96 | P2：官方新角色资质继承/门派生灭/背包转移公式未实现（doc 明示跨系统继承未搬入）；传承只完成链、继承人档、皮肤与请教。建议：按官方表补公式或明确标注为扩展缺口，不伪造数值。 |
| G3-124 | 地图/NPC | 不适用 | internal/modules/worldmap/doc.go:25-32 | 官方区 NPC 布局与 fb05 条件表引用属于客户端地图数据；Go 服务端无 fb05 角色/条件表。 |
| G3-125 | 地图/NPC | 不适用 | internal/modules/worldmap/doc.go:25-32 | 官方区 NPC 布局与 fb05 条件表引用属于客户端地图数据；Go 服务端无 fb05 角色/条件表。 |
| G4-08 | 传承/下载 | 不适用 | internal/modules/saves/handler.go:191-227 | Go 下载直接读落盘角色档，没有钱包投影/对账失败分支（只会在 ErrNoSave/坏档时回 errcode1）；不存在“wallet sync failed”导致的建号降级。 |
| G4-11 | 传承/协议 | 已对齐 | internal/modules/inheritskin/inherit.go:273-280,490-517 | 先解包再校验，{roleData:{}} 空对象会被 decodeRoleData 拒绝为数据异常；Go 不做钱包桶复制，不存在账号级元宝带入新角色。 |
| G4-41 | 挑战/协议 | 已对齐 | internal/modules/challengemap/service.go:418-436,496-515 | challengemap_unfinished 按 CurrentMap/Attempt.Charged 返回 status 1/2；reenter_challengemap 有进行中副本时返回 map 信息，不恒 0。 |
| G4-46 | 武学/自创 | 已对齐 | internal/modules/selfskill/gen.go:77-101；internal/modules/selfskill/content.go:187-201 | 新建品质按 1:14/2:3/3:12/4:1 随机，GM qualityMode=top 固定 4，旧账号默认 random；q4 词缀保持官方 effect1=25，不自行计算体力/伤害。 |
| G4-47 | 武学/自创 | 已对齐 | internal/modules/selfskill/gen.go:77-101；internal/modules/selfskill/content.go:187-201 | 新建品质按 1:14/2:3/3:12/4:1 随机，GM qualityMode=top 固定 4，旧账号默认 random；q4 词缀保持官方 effect1=25，不自行计算体力/伤害。 |
| G4-48 | 武学/副本 | 不适用 | internal/modules/challengemap/doc.go:54-58 | 副本战斗 Builder 过滤自创武学、准备列表展示与旧战斗熟练度映射均为客户端 Lua；Go 副本只做进入/结算状态机，不构建战斗技能。 |
| G4-49 | 武学/副本 | 不适用 | internal/modules/challengemap/doc.go:54-58 | 副本战斗 Builder 过滤自创武学、准备列表展示与旧战斗熟练度映射均为客户端 Lua；Go 副本只做进入/结算状态机，不构建战斗技能。 |
| G4-50 | 武学/副本 | 不适用 | internal/modules/challengemap/doc.go:54-58 | 副本战斗 Builder 过滤自创武学、准备列表展示与旧战斗熟练度映射均为客户端 Lua；Go 副本只做进入/结算状态机，不构建战斗技能。 |
| G4-51 | 武学/数据 | 不适用 | internal/modules/shenbing/content.go:370-374 | gh 后缀排除与主动技 11 重补丁为客户端数据生成（fz_skill_active11.py）；Go 服务端不读取 activeZhao 静态表。 |
| G4-52 | 武学/GM | 不适用 | internal/modules/gm/module.go:24-95 | GM“主动技能招式满级”是客户端 GM 面板操作；Go 无对应服务端批量接口。 |
| G4-53 | 经脉/属性 | 不适用 | internal/modules/meridian/doc.go:60-72 | 先天属性加点面板与左右经络丸服用闸门为客户端 Lua 判定（Go 无道具使用/加点路由），服务端不执行这些条件。 |
| G4-54 | 经脉/道具 | 不适用 | internal/modules/meridian/doc.go:60-72 | 先天属性加点面板与左右经络丸服用闸门为客户端 Lua 判定（Go 无道具使用/加点路由），服务端不执行这些条件。 |
| G4-55 | 经脉/道具 | 不适用 | internal/modules/meridian/doc.go:60-72 | 先天属性加点面板与左右经络丸服用闸门为客户端 Lua 判定（Go 无道具使用/加点路由），服务端不执行这些条件。 |
| G4-56 | 拳脚 | 已对齐 | internal/modules/fist/service.go:546-603,776-838；internal/modules/fist/state.go:195-204 | resetCount=1+sum(pageReset) 恒>=1；显示/实扣同按 priceIndex 查 resetCost；switch_talent_page 回真实 branchInfo（exp/costTechnique）。 |
| G4-57 | 拳脚 | 已对齐 | internal/modules/fist/service.go:546-603,776-838；internal/modules/fist/state.go:195-204 | resetCount=1+sum(pageReset) 恒>=1；显示/实扣同按 priceIndex 查 resetCost；switch_talent_page 回真实 branchInfo（exp/costTechnique）。 |
| G4-58 | 拳脚 | 已对齐 | internal/modules/fist/service.go:776-838；internal/modules/gm/handlers_task.go:291-360 | 本页无技巧且 refund<=0 时回 errcode=2“无需重置”不扣款；Go 无 cleared 隐藏过滤，GM gm_fist_all 也无残留隐藏。 |
| G4-59 | 拳脚/GM | 已对齐 | internal/modules/fist/service.go:776-838；internal/modules/gm/handlers_task.go:291-360 | 本页无技巧且 refund<=0 时回 errcode=2“无需重置”不扣款；Go 无 cleared 隐藏过滤，GM gm_fist_all 也无残留隐藏。 |
| G4-60 | 经脉/修炼 | 已对齐 | internal/modules/meridian/action.go:34-66 | getXiuLianState/getLianGongState 按 active 回 1/0；getXiuLianData/getLianGongData 的 startAction.data 返回对象而非 JSON 字符串。 |
| G4-62 | 经脉/幂等 | 已对齐 | internal/modules/meridian/action.go:137-240 | FinishPractice 按 requestId 在 Finished 表回放上次结算（最多 200 条），重试不重复加经验，且无未定义函数错误。 |
| G4-63 | 经脉/幂等 | 已对齐 | internal/modules/meridian/insight.go:162-376 | complete/fuse/advance 均有持久回放（LastDone/LastFuse/LastAdv 短 TTL）；多币种扣款先全量预检再扣，失败 refundResources。 |
| G4-78 | 地图/任务面板 | 已对齐 | internal/modules/miscextra/extras.go:425-429 | task_list 每项同时返回 task_id 与 state/reward，客户端排序与 getTaskInfo 可正常读取。 |
| G4-82 | 地图/行动次数 | 存在缺陷 | internal/modules/miscsystems/official.go:348-366；internal/modules/mapshop/handlers_activity.go:218-253 | P1：get_config_times 读 _misc.configTimes（消费模块未回写，通常恒 0），remove_config_point 却按 _mapshop 当日计数计价扣钱包；界面显示免费/低价，实际每次扣 20-100 元宝，限购展示失效。建议：两者统一读 _mapshop 的 spent/Counts（同一日键与 action 键），旧 _misc.configTimes 仅作兼容兜底。 |
| G4-97 | 地图/雅士 | 已对齐 | internal/modules/miscextra/shop.go:13-109 | 雅士福利 type=2 固定只换凝神丹 goodsID，type=1 只允许配置内残页；扣额度与发货失败回滚/幂等已实现。 |
| G4-98 | 地图/房间 | 已对齐 | internal/modules/homeland/extension.go:19-130；internal/modules/homeland/module.go:189 | 正式路由由 homeland 注册，扩建费用按 len(links)*800 服务端计算，校验房间/连接/归属/银票，不采信客户端 point（mapshop 内旧实现已不注册）。 |
| G4-110 | 地图 | 存在缺陷 | MAP-08=G7-349 已对齐；MAP-09=G7-350（internal/modules/intelligence/service.go:84-216）；MAP-13=G7-354 已对齐 | P0：合并项中 MAP-09 仍开放：情报购买价格/币种由客户端上行，可 0 元购买（详见 G7-350 P0，建议按模板重算价格并服务端扣款）；MAP-08 冥币/美誉价格与货架校验、MAP-13 OR 条件已对齐。 |
| G4-120 | 挑战/副本 | 存在缺陷 | internal/modules/challengemap/service.go:221-258,265-368 | P0：匆匆了事资格/一次一单已收紧，但 Award 仍按 def.Resources() 发整档服务端资源并 st.Finished++，未用 CleanID 降为基础奖励、也未禁止增加通关计数；重复扫荡可刷资源/通关数。建议：finish_type=2 使用 CleanID 的奖励档（仅基础奖励），不增加 finished，保留 pending_award 一次一单。 另：Award 在第二次状态提交前就 grantResources，提交失败/多进程下重试可重复发奖，建议先落 pending/awarded 或做补偿。 |
| G4-121 | 挑战/轶闻 | 已对齐 | internal/modules/challengemap/service.go:149-199；internal/modules/challengemap/state.go:202-229 | 轶闻值按 05:00 游戏日补满（上限 90），confirm 真扣 strain，退出/失败不会永久锁死副本（每日恢复路径存在）。 |
| G4-122 | 挑战/奖励 | 存在缺陷 | internal/modules/challengemap/service.go:265-368,371-395；客户端 ChallengeMapSystem.lua:557-577 | P0：award 的 type=2 只回 isEmail 文案/标志，不调用 mailbox 投递；客户端 getAward 在 grantAwardType==2 时跳过 Loc_Item（ChallengeMapSystem.lua:563-566），award_list 中 type=1 本地物品既未入包也无邮件，确定性丢失。服务端资源 rsesources 虽直接入账，但本地物品奖励丢失。建议：type=2 真调 mailbox.add_system_mail 投递，失败回 errcode1 不置已领。 |
| G4-123 | 挑战/轶闻 | 存在缺陷 | internal/modules/challengemap/service.go:149-199,265-368；internal/modules/challengemap/state.go:202-229 | P1：confirm_consume 真扣 strain，但 finish_type=1 正常结算/Award 未返还真正扣过的轶闻值（仅跨 05:00 补满）；札记/拜帖免扣与同组门票优先由客户端本地，服务端未识别。建议：finish(1)/award 返还 attempt 实际扣点，入场预检并按 ExpendItem 识别 challengeticket 免扣，旧账补余额。 |
| G4-124 | 挑战/轶闻 | 存在缺陷 | internal/modules/challengemap/state.go:208-229 | P2：loadAnecdote 以 AnecdoteMax=90 初始化并按存储值只升上限，但旧账 max=5 且当日已过时只抬 Max 不补 Number，仍只有 5；attempt 清理与 finish(2) 约束基本对齐。建议：旧上限<90 时把 Number 补到 90 并落盘。 |
| G4-125 | 论剑/榜单 | 已对齐 | internal/modules/biwu/service.go:418-446；internal/modules/biwu/module.go:155-185 | Board 的 addVer=false：type1/2 返回 {body}，type3 直接返回 [名次,人数] 数组，不在 data 顶层加 dataVer。 |
| G4-126 | 论剑/幂等 | 已对齐 | internal/modules/biwu/service.go:861-1003 | Report 校验 fid/id 与当前 FightID/FID，结算后清 FightID；同 fid+id+result 10 秒内回放防重复加人气/连胜。 |
| G4-127 | 副本/客户端 | 不适用 | internal/modules/challengemap/service.go:265-368 | 副本主线程 await/武器实体缺失/逃跑暂停/同步异常均为客户端 Lua 异步与战斗回调；Go 服务端只按状态机回包，无主线程等待。 |
| G4-128 | 副本/客户端 | 不适用 | internal/modules/challengemap/service.go:265-368 | 副本主线程 await/武器实体缺失/逃跑暂停/同步异常均为客户端 Lua 异步与战斗回调；Go 服务端只按状态机回包，无主线程等待。 |
| G4-129 | 副本/客户端 | 不适用 | internal/modules/challengemap/service.go:265-368 | 副本主线程 await/武器实体缺失/逃跑暂停/同步异常均为客户端 Lua 异步与战斗回调；Go 服务端只按状态机回包，无主线程等待。 |
| G4-130 | 副本/客户端 | 不适用 | internal/modules/challengemap/service.go:265-368 | 副本主线程 await/武器实体缺失/逃跑暂停/同步异常均为客户端 Lua 异步与战斗回调；Go 服务端只按状态机回包，无主线程等待。 |
| G4-131 | 副本/客户端 | 不适用 | internal/modules/challengemap/service.go:265-368 | 副本主线程 await/武器实体缺失/逃跑暂停/同步异常均为客户端 Lua 异步与战斗回调；Go 服务端只按状态机回包，无主线程等待。 |
| G4-132 | 神兵/角色 | 不适用 | internal/modules/shenbing/doc.go:90-111 | 神兵 effctN/gmEffctN 的客户端 repair 与 Python GM 字段合并；Go 无 GM 神兵特效扩展，角色档字段原样保存，不做该合并。 |
| G4-133 | 神兵/角色 | 不适用 | internal/modules/shenbing/doc.go:90-111 | 神兵 effctN/gmEffctN 的客户端 repair 与 Python GM 字段合并；Go 无 GM 神兵特效扩展，角色档字段原样保存，不做该合并。 |
| G4-134 | 神兵/幂等 | 已对齐 | internal/modules/shenbing/service.go:169-237；internal/modules/shenbing/doc.go:85-88 | incr_weapon_cuilian_num 按 wid+results 同请求 10s 回放、并做服务端成功总数单调上限，重复批次不累加/熔兵返料不翻倍。 |
| G4-136 | 神兵/GM | 不适用 | internal/modules/gm/module.go:24-95 | Go GM 无“清空背包”接口，不存在只清 items 不清神兵账本的服务端路径。 |
| G4-145 | 战斗/体力 | 不适用 | internal/modules/battle/doc.go:40-46 | 体力×5 回复倍率与 NPC/舍友切磋数据兜底都在客户端战斗计算；Go battle 只接收结果上传，不模拟战斗/体力。 |
| G4-146 | 战斗/体力 | 不适用 | internal/modules/battle/doc.go:40-46 | 体力×5 回复倍率与 NPC/舍友切磋数据兜底都在客户端战斗计算；Go battle 只接收结果上传，不模拟战斗/体力。 |
| G4-150 | 战斗/切磋 | 已对齐 | internal/modules/miscextra/extras.go:42-89 | pvp_roleData_verify 只要求 roleDatas/roleAttrData 为对象、自创条目有 id/templateId；缺展示字段不拒绝（空 roleAttrData 也放行）。 |
| G4-151 | 战斗/切磋 | 不适用 | internal/modules/battle/doc.go:40-46 | 体力×5 回复倍率与 NPC/舍友切磋数据兜底都在客户端战斗计算；Go battle 只接收结果上传，不模拟战斗/体力。 |
| G5-01 | 拳脚 | 已对齐 | internal/modules/fist/state.go:136-147；internal/modules/fist/service.go:662-706,748-773,1187-1259 | charUnused 单槽归一（保留最新），首次领悟写 charInUse，替换用未装备槽；仅在旧档 charUnused→charInUse 迁移上见 G3-45 缺陷。 |
| G5-02 | 拳脚 | 已对齐 | internal/modules/fist/state.go:136-147 | Go 无 featureMigrateV 字段/迁移开关；读档 normalize 每次按单槽截断，GM 写入单槽不会自动搬运。 |
| G5-03 | 拳脚 | 已对齐 | internal/modules/fist/service.go:776-838,1187-1259；internal/modules/fist/state.go:97-147 | 回溯直接删除 TechLv/CharInUse/CharUnused 并释放感悟点，重新修炼/升级不受 cleared 隐藏（Go 无 cleared 过滤）。 |
| G5-04 | 拳脚 | 不适用 | internal/modules/fist/service.go:182-238 | 客户端本地缺技巧对象时写死 Lv1；Go get_fist_info 已按 techniqueList 返回 lv，客户端行为不属服务端。 |
| G5-10 | GM/武学 | 不适用 | internal/modules/gm/module.go:24-95 | 客户端 GM 一帧内批量 setSkill 导致 ANR 与上传异常；Go 无对应批量接口。 |
| G5-11 | 副本 | 不适用 | internal/modules/challengemap/service.go:149-199 | 客户端 createPlayer 解析背包脏物品报错；Go 服务端不解析客户端背包，consume_map 只审计回显，无脏件崩溃点。 |
| G5-12 | 副本 | 已对齐 | internal/modules/challengemap/request.go:48-126 | enter/confirm/finish/award/is_customs 均强制 map_id 非空字符串，缺失即参数错误，不兜底默认地图。 |
| G5-13 | 副本 | 已对齐 | internal/modules/challengemap/service.go:149-199 | confirm_consume 对同图已 charged 的进行中 attempt 幂等回放，不重复扣 strain；enter 只读不改 attempt。 |
| G5-14 | 副本 | 已对齐 | internal/modules/challengemap/service.go:397-414,455-493；internal/modules/dailymisc/handlers_debug.go:201-220 | abort_entry 仅回滚已确认从未进入的 strain；leave 只清状态不退款；finish 要求 CurrentMap==map_id，leave 后无法 finish/award。 |
| G5-18 | 副本 | 已对齐 | internal/modules/challengemap/service.go:86-108 | enter 只返回配表真实 level（600）与 sign，不做客户端等级强校验，未混入私服放行扩展。 |
| G5-19 | 副本 | 不适用 | internal/modules/dailymisc/handlers_debug.go:201-220 | 客户端状态面板确认框点击链路；Go challengemap_leave 接受 type 1/2/3 正常清理，不拒绝合法离开。 |
| G5-23 | 练功 | 已对齐 | internal/modules/meridian/action.go:137-240 | FinishPractice 按 requestId 在 Finished 表回放上次结算（最多 200 条），重试不重复加经验，且无未定义函数错误。 |
| G5-28 | 挂机 | 已对齐 | internal/modules/hanguptask/service.go:168-198,290-346 | upload_abnormal_hangUp_task 已实现（校验 task_id/version/taskStartTime，冲突拒绝、同版幂等）；get_hangUp_yashi_time 版本找不到回 errcode 2。 |
| G5-51 | 神兵 | 不适用 | internal/modules/shenbing/doc.go:90-111 | GM 神兵重量 gmWeight 保护属 Python GM 扩展；Go 无 gmWeight/GM 重量入口。 |
| G5-52 | 练功/自创 | 不适用 | internal/modules/selfskill/state.go:253-270 | 自创 skillId 客户端归一、nil 技能/经验空值与练功 DetailPresenter 均为客户端 Lua；Go 自创/练习接口按技能 id 与 requestId 处理。 |
| G5-53 | 武学/客户端 | 不适用 | internal/modules/selfskill/state.go:253-270 | 自创 skillId 客户端归一、nil 技能/经验空值与练功 DetailPresenter 均为客户端 Lua；Go 自创/练习接口按技能 id 与 requestId 处理。 |
| G5-54 | 武学/客户端 | 不适用 | internal/modules/selfskill/state.go:253-270 | 自创 skillId 客户端归一、nil 技能/经验空值与练功 DetailPresenter 均为客户端 Lua；Go 自创/练习接口按技能 id 与 requestId 处理。 |
| G5-55 | 武学/客户端 | 不适用 | internal/modules/selfskill/state.go:253-270 | 自创 skillId 客户端归一、nil 技能/经验空值与练功 DetailPresenter 均为客户端 Lua；Go 自创/练习接口按技能 id 与 requestId 处理。 |
| G5-57 | 战斗 | 不适用 | internal/modules/challengemap/doc.go:54-58 | 轶闻副本准备栏自创/废案武学 Builder 构造与主动技 assert 为客户端 Lua；Go 不构造战斗技能。 |
| G5-58 | 战斗 | 不适用 | internal/modules/challengemap/doc.go:54-58 | 轶闻副本准备栏自创/废案武学 Builder 构造与主动技 assert 为客户端 Lua；Go 不构造战斗技能。 |
| G5-63 | 副本/制作组 | 已对齐 | internal/modules/common/content.go:150-165；internal/modules/common/spend.go:11-21 | get_config_fuben 来自合并目录，map.lua 存在 status=1，仅 SQL 旧户型 fb311..318 回 status=0，未知 fbId 回 1。 |
| G6-17 | 武学/轶闻 | 不适用 | internal/modules/selfskill/gen.go:24-74 | 新战斗武学验证、主动技懒加载/释放、NPC/自创招容错均为客户端 Lua/数据；Go 自创模块只保存 templateId+词缀，不参与战斗构建。 |
| G6-18 | 武学/轶闻 | 不适用 | internal/modules/selfskill/gen.go:24-74 | 新战斗武学验证、主动技懒加载/释放、NPC/自创招容错均为客户端 Lua/数据；Go 自创模块只保存 templateId+词缀，不参与战斗构建。 |
| G6-19 | 武学 | 已对齐 | internal/modules/selfskill/gen.go:24-74；internal/modules/selfskill/state.go:90-140 | 自创存档只保存 templateId+词缀（atkAffixs/defAffixs），不存基础填充招/四维/攻击均值，不计算伤害或体力公式；词缀缺失/坏条按配置消费。 |
| G6-20 | 武学 | 已对齐 | internal/modules/selfskill/gen.go:24-74；internal/modules/selfskill/state.go:90-140 | 自创存档只保存 templateId+词缀（atkAffixs/defAffixs），不存基础填充招/四维/攻击均值，不计算伤害或体力公式；词缀缺失/坏条按配置消费。 |
| G6-21 | 武学 | 已对齐 | internal/modules/selfskill/gen.go:24-74；internal/modules/selfskill/state.go:90-140 | 自创存档只保存 templateId+词缀（atkAffixs/defAffixs），不存基础填充招/四维/攻击均值，不计算伤害或体力公式；词缀缺失/坏条按配置消费。 |
| G6-22 | 武学 | 不适用 | internal/modules/selfskill/gen.go:24-74 | 新战斗武学验证、主动技懒加载/释放、NPC/自创招容错均为客户端 Lua/数据；Go 自创模块只保存 templateId+词缀，不参与战斗构建。 |
| G6-23 | 战斗 | 不适用 | internal/modules/selfskill/gen.go:24-74 | 新战斗武学验证、主动技懒加载/释放、NPC/自创招容错均为客户端 Lua/数据；Go 自创模块只保存 templateId+词缀，不参与战斗构建。 |
| G6-24 | 战斗 | 不适用 | internal/modules/selfskill/gen.go:24-74 | 新战斗武学验证、主动技懒加载/释放、NPC/自创招容错均为客户端 Lua/数据；Go 自创模块只保存 templateId+词缀，不参与战斗构建。 |
| G6-25 | 武学 | 不适用 | internal/modules/selfskill/gen.go:24-74 | 新战斗武学验证、主动技懒加载/释放、NPC/自创招容错均为客户端 Lua/数据；Go 自创模块只保存 templateId+词缀，不参与战斗构建。 |
| G6-26 | 武学 | 不适用 | internal/modules/selfskill/gen.go:24-74 | 新战斗武学验证、主动技懒加载/释放、NPC/自创招容错均为客户端 Lua/数据；Go 自创模块只保存 templateId+词缀，不参与战斗构建。 |
| G6-29 | 武学 | 已对齐 | internal/modules/selfskill/gen.go:24-74；internal/modules/selfskill/state.go:90-140 | 自创存档只保存 templateId+词缀（atkAffixs/defAffixs），不存基础填充招/四维/攻击均值，不计算伤害或体力公式；词缀缺失/坏条按配置消费。 |
| G6-30 | 武学 | 已对齐 | internal/modules/selfskill/gen.go:24-74；internal/modules/selfskill/state.go:90-140 | 自创存档只保存 templateId+词缀（atkAffixs/defAffixs），不存基础填充招/四维/攻击均值，不计算伤害或体力公式；词缀缺失/坏条按配置消费。 |
| G6-31 | 武学 | 不适用 | internal/modules/selfskill/content.go:1-301 | zhaosDscTemplates 区间表是客户端显示数据；Go 服务端不读取该表。 |
| G6-32 | 武学 | 已对齐 | internal/modules/selfskill/gen.go:24-74；internal/modules/selfskill/state.go:90-140 | 自创存档只保存 templateId+词缀（atkAffixs/defAffixs），不存基础填充招/四维/攻击均值，不计算伤害或体力公式；词缀缺失/坏条按配置消费。 |
| G6-33 | 武学 | 不适用 | internal/modules/selfskill/state.go:29-140 | 手调自创基础四维是尚未实施的设计功能；Go 自创存档只存 templateId+词缀，不提供四维覆盖入口。 |
| G6-42 | 传承/登录 | 存在缺陷 | internal/modules/inheritskin/inherit.go:520-531 | P2：heirDocument 只补 userid/name/inheritCount，不按 Role.lua 模板补齐 inherit 22 字段与 inheritHistory；上行 roleData 缺字段时继承人档直接缺结构，客户端读 inherit.userid/ipairs(inheritHistory) 可崩。建议：落盘前 setdefault 补齐默认结构且不覆盖已有值。 |
| G6-43 | 神兵 | 不适用 | internal/modules/gm/module.go:24-95 | GM 一键神兵（26/28 件 weapon_gm）为 Python GM 扩展；Go 无该入口，不会越界/挤占编号。 |
| G6-44 | 传承 | 已对齐 | internal/modules/inheritskin/inherit.go:29-92,129-152 | canInherit 真实校验次数上限、等级门槛、破境/冲脉、孩子四项+亲密度、邮件与领悟；失败回 errcode，不再宽容兜底。 |
| G6-45 | 传承 | 已对齐 | internal/modules/inheritskin/inherit.go:449-485 | study_other_skill 按 userid 聚合该前辈所有匹配世代 parentSkills；未知身份/目标不在池/空池均业务失败且不写 studied。 |
| G6-46 | 传承 | 已对齐 | internal/modules/inheritskin/inherit.go:313-341；internal/modules/inheritskin/store.go:174-256 | 无 heir 的 GM 直传会 createPending 生成独立 9 位 userid，不回落前世 id。 |
| G6-47 | 传承/存档 | 不适用 | internal/modules/saves/handler.go:140-190 | Go 没有 walletSync/钱包对账 409 校验；继承预落盘后上传不会因钱包未对账被拒。 |
| G6-48 | 传承 | 已对齐 | internal/modules/inheritskin/inherit.go:293-299,534-541 | 传承幂等用 90 秒窗口 + roleDigest 同档摘要判断，同档重试不重复计次，不同档可再生成继承人并计次。 |
| G6-49 | 传承 | 存在缺陷 | internal/modules/inheritskin/inherit.go:422-446,520-531；internal/modules/inheritskin/store.go:257-288 | P2：服务端 chain 保存了历史/旧角色快照，但下载与预落盘不把服务端 history 投影到 role.inheritHistory，仅依赖客户端自写；客户端存档缺失/旧档时地图不出现历代前辈 NPC、无法请教。建议：下载与预落盘前按 history 投影 inheritHistory（尊重客户端已有条目/retireMap）。 |
| G6-50 | 传承 | 存在缺陷 | internal/modules/inheritskin/inherit.go:520-531；internal/modules/inheritskin/store.go:257-288 | P2：多世服务端历史未与客户端 inheritHistory 合并投影，仅依赖客户端克隆逻辑；旧档/异常客户端历史不完整时新追加世不下发，第 2 世前辈 NPC/请教入口丢失。建议：实现按 userid+时间窗去重的合并投影，保留客户端字段并追加服务端新世、最多 5 条。 |
| G6-51 | 传承 | 已对齐 | internal/modules/inheritskin/inherit.go:589-632 | parentSkills 读 bookSkills.skills[id].belong，belong==1 的门派书页武学剔除，只留 belong==0 江湖书页武学。 |
| G6-52 | 传承 | 不适用 | internal/modules/inheritskin/inherit.go:520-531 | Go 不投影/合并 inheritHistory（继承档由客户端生成并原样落盘），不执行 _history_match/字段归一，故不存在同名合并或坏时间解析问题。 |
| G6-53 | 传承 | 不适用 | internal/modules/inheritskin/inherit.go:520-531 | Go 不投影/合并 inheritHistory（继承档由客户端生成并原样落盘），不执行 _history_match/字段归一，故不存在同名合并或坏时间解析问题。 |
| G6-54 | 传承 | 已对齐 | internal/modules/inheritskin/inherit.go:449-485 | study_other_skill 按 userid 聚合该前辈所有匹配世代 parentSkills；未知身份/目标不在池/空池均业务失败且不写 studied。 |
| G6-55 | 传承 | 不适用 | internal/modules/inheritskin/inherit.go:520-531 | Go 不投影/合并 inheritHistory（继承档由客户端生成并原样落盘），不执行 _history_match/字段归一，故不存在同名合并或坏时间解析问题。 |
| G6-56 | 传承 | 不适用 | internal/modules/inheritskin/inherit.go:520-531 | Go 不投影/合并 inheritHistory（继承档由客户端生成并原样落盘），不执行 _history_match/字段归一，故不存在同名合并或坏时间解析问题。 |
| G6-57 | 传承 | 已对齐 | internal/modules/inheritskin/inherit.go:422-446 | 无服务端历史/越界 inheritIndex 回 errcode 2 明确失败，不返回可点空清单。 |
| G6-58 | 传承 | 已对齐 | internal/modules/inheritskin/inherit.go:449-485 | study_other_skill 按 userid 聚合该前辈所有匹配世代 parentSkills；未知身份/目标不在池/空池均业务失败且不写 studied。 |
| G6-59 | 传承 | 已对齐 | internal/modules/inheritskin/inherit.go:449-474 | 请教必须 userid 命中链上 OldUserID，不猜测旧档身份；不满足即拒绝，与“不误授权”一致。 |
| G6-60 | 战斗/轶闻 | 不适用 | internal/modules/challengemap/content.go:1-240 | 韩戚/NPC 主动技动画表 animRes 补行与全量审计是客户端数据表；Go 只按配表返回副本信息。 |
| G6-61 | 战斗 | 不适用 | internal/modules/challengemap/content.go:1-240 | 韩戚/NPC 主动技动画表 animRes 补行与全量审计是客户端数据表；Go 只按配表返回副本信息。 |
| G6-62 | 战斗 | 不适用 | internal/modules/challengemap/content.go:1-240 | 韩戚/NPC 主动技动画表 animRes 补行与全量审计是客户端数据表；Go 只按配表返回副本信息。 |
| G7-01 | 武学/战斗 | 不适用 | internal/modules/battle/doc.go:40-46 | 副本/战斗双拳脚、影流补表、NPC 武器条件、动画兜底均为客户端 Lua/数据表；Go battle 只校验上传结果，不做技能/武器条件与动画解析。 |
| G7-02 | 战斗/拳脚 | 不适用 | internal/modules/battle/doc.go:40-46 | 副本/战斗双拳脚、影流补表、NPC 武器条件、动画兜底均为客户端 Lua/数据表；Go battle 只校验上传结果，不做技能/武器条件与动画解析。 |
| G7-03 | 武学/影流 | 不适用 | internal/modules/battle/doc.go:40-46 | 副本/战斗双拳脚、影流补表、NPC 武器条件、动画兜底均为客户端 Lua/数据表；Go battle 只校验上传结果，不做技能/武器条件与动画解析。 |
| G7-08 | 战斗/轶闻 | 不适用 | internal/modules/battle/doc.go:40-46 | 副本/战斗双拳脚、影流补表、NPC 武器条件、动画兜底均为客户端 Lua/数据表；Go battle 只校验上传结果，不做技能/武器条件与动画解析。 |
| G7-10 | 战斗/客户端 | 不适用 | internal/modules/battle/doc.go:40-46 | 副本/战斗双拳脚、影流补表、NPC 武器条件、动画兜底均为客户端 Lua/数据表；Go battle 只校验上传结果，不做技能/武器条件与动画解析。 |
| G7-11 | 战斗/数据 | 不适用 | internal/modules/battle/doc.go:40-46 | 副本/战斗双拳脚、影流补表、NPC 武器条件、动画兜底均为客户端 Lua/数据表；Go battle 只校验上传结果，不做技能/武器条件与动画解析。 |
| G7-40 | 战斗/拳脚 | 不适用 | internal/modules/battle/doc.go:40-46 | 副本/战斗双拳脚、影流补表、NPC 武器条件、动画兜底均为客户端 Lua/数据表；Go battle 只校验上传结果，不做技能/武器条件与动画解析。 |
| G7-41 | 战斗/NPC | 不适用 | internal/modules/battle/doc.go:40-46 | 副本/战斗双拳脚、影流补表、NPC 武器条件、动画兜底均为客户端 Lua/数据表；Go battle 只校验上传结果，不做技能/武器条件与动画解析。 |
| G7-42 | 武学/影流 | 不适用 | internal/modules/battle/doc.go:40-46 | 副本/战斗双拳脚、影流补表、NPC 武器条件、动画兜底均为客户端 Lua/数据表；Go battle 只校验上传结果，不做技能/武器条件与动画解析。 |
| G7-176 | 战斗/轶闻 | 不适用 | internal/modules/battle/doc.go:40-46 | 副本/战斗双拳脚、影流补表、NPC 武器条件、动画兜底均为客户端 Lua/数据表；Go battle 只校验上传结果，不做技能/武器条件与动画解析。 |
| G7-177 | 战斗/武学 | 不适用 | internal/modules/battle/doc.go:40-46 | 副本/战斗双拳脚、影流补表、NPC 武器条件、动画兜底均为客户端 Lua/数据表；Go battle 只校验上传结果，不做技能/武器条件与动画解析。 |
| G7-178 | 战斗/动画 | 不适用 | internal/modules/battle/doc.go:40-46 | 副本/战斗双拳脚、影流补表、NPC 武器条件、动画兜底均为客户端 Lua/数据表；Go battle 只校验上传结果，不做技能/武器条件与动画解析。 |
| G7-179 | 传承/多世 | 存在缺陷 | internal/modules/inheritskin/inherit.go:520-531；internal/modules/inheritskin/store.go:257-288 | P2：同 G6-50，服务端未做多世历史合并投影，第二世及以后新增世完全依赖客户端自行写入 inheritHistory。建议：补齐服务端合并/去重/截断。 |
| G7-180 | 传承/武学 | 已对齐 | internal/modules/inheritskin/inherit.go:589-632 | parentSkills 读 bookSkills.skills[id].belong，belong==1 的门派书页武学剔除，只留 belong==0 江湖书页武学。 |
| G7-181 | 传承/校验 | 已对齐 | internal/modules/inheritskin/inherit.go:29-92,129-152 | canInherit 真实校验次数上限、等级门槛、破境/冲脉、孩子四项+亲密度、邮件与领悟；失败回 errcode，不再宽容兜底。 |
| G7-182 | 传承/多世 | 已对齐 | internal/modules/inheritskin/inherit.go:449-485 | study_other_skill 按 userid 聚合该前辈所有匹配世代 parentSkills；未知身份/目标不在池/空池均业务失败且不写 studied。 |
| G7-183 | 传承/GM | 已对齐 | internal/modules/inheritskin/inherit.go:313-341；internal/modules/inheritskin/store.go:174-256 | 无 heir 的 GM 直传会 createPending 生成独立 9 位 userid，不回落前世 id。 |
| G7-184 | 传承/存档 | 不适用 | internal/modules/saves/handler.go:140-190 | Go 没有 walletSync/钱包对账 409 校验；继承预落盘后上传不会因钱包未对账被拒。 |
| G7-185 | 传承/幂等 | 已对齐 | internal/modules/inheritskin/inherit.go:293-299,534-541 | 传承幂等用 90 秒窗口 + roleDigest 同档摘要判断，同档重试不重复计次，不同档可再生成继承人并计次。 |
| G7-186 | 传承/展示 | 存在缺陷 | internal/modules/inheritskin/inherit.go:520-531；internal/modules/inheritskin/store.go:257-288 | P2：同 G6-49，服务端 history 未投影到角色档 inheritHistory，下载后前辈 NPC 依赖客户端本地历史。建议：下载投影 inheritHistory。 |
| G7-187 | 传承/登录 | 存在缺陷 | internal/modules/inheritskin/inherit.go:520-531 | P2：同 G6-42：预落盘/下发未补 inherit 默认模板与 inheritHistory，缺字段的继承档可直接导致客户端登录崩溃。建议：统一补全函数。 |
| G7-188 | 传承/存档 | 存在缺陷 | internal/modules/inheritskin/inherit.go:344-348,490-531；internal/modules/savetransfer/snapshot.go:35-138 | P0：roleData 拆包、heirName、第二元素 tail 已处理；但 savetransfer v2 快照不含待下载 pending 继承人档与传承链，切槽窗口导出会缺新角色/第二元素 → 丢档。建议：导出时并入 pending heir 与 chain/lineage 表。 |
| G7-198 | 副本/制作组 | 已对齐 | internal/modules/shop/handlers_vault.go:476-566 | add_npc_record 同时维护当日 today 与累计 total，get_npc_list 的 data2 读累计值。 |
| G7-203 | 战斗/轶闻 | 已对齐 | internal/modules/selfskill/gen.go:24-74；internal/modules/selfskill/state.go:90-140 | 自创武学只落 templateId+词缀，不算 getAttackAverage、不混入基础填充招；均值/坏招过滤由客户端战斗读取时处理。 |
| G7-204 | 战斗/自创 | 已对齐 | internal/modules/selfskill/gen.go:24-74；internal/modules/selfskill/state.go:90-140 | 自创武学只落 templateId+词缀，不算 getAttackAverage、不混入基础填充招；均值/坏招过滤由客户端战斗读取时处理。 |
| G7-205 | 战斗/自创 | 已对齐 | internal/modules/selfskill/gen.go:24-74；internal/modules/selfskill/state.go:90-140 | 自创武学只落 templateId+词缀，不算 getAttackAverage、不混入基础填充招；均值/坏招过滤由客户端战斗读取时处理。 |
| G7-206 | 战斗/主动技 | 不适用 | internal/modules/gm/module.go:24-95 | GM 满级主动技与霸王枪法/血煞狂刀数据结论均为客户端/GM 扩展；Go 未造这两门主动技数据，也无 GM 满级入口。 |
| G7-207 | 武学/数据 | 不适用 | internal/modules/gm/module.go:24-95 | GM 满级主动技与霸王枪法/血煞狂刀数据结论均为客户端/GM 扩展；Go 未造这两门主动技数据，也无 GM 满级入口。 |
| G7-208 | 战斗/拳脚 | 不适用 | internal/modules/challengemap/state.go:70-125 | 副本第二拳脚清理、年龄推进、自创 id 归一与 client createPlayer 脏物品均为客户端逻辑；Go 服务端不构造角色背包/不推进 gamingTime。 |
| G7-209 | 副本/年龄 | 不适用 | internal/modules/challengemap/state.go:70-125 | 副本第二拳脚清理、年龄推进、自创 id 归一与 client createPlayer 脏物品均为客户端逻辑；Go 服务端不构造角色背包/不推进 gamingTime。 |
| G7-211 | 自创/练功 | 不适用 | internal/modules/challengemap/state.go:70-125 | 副本第二拳脚清理、年龄推进、自创 id 归一与 client createPlayer 脏物品均为客户端逻辑；Go 服务端不构造角色背包/不推进 gamingTime。 |
| G7-218 | 经脉/练功 | 已对齐 | internal/modules/meridian/action.go:137-240 | FinishPractice 按 requestId 在 Finished 表回放上次结算（最多 200 条），重试不重复加经验，且无未定义函数错误。 |
| G7-219 | 副本/天龙诡寺 | 不适用 | internal/modules/challengemap/state.go:70-125 | 副本第二拳脚清理、年龄推进、自创 id 归一与 client createPlayer 脏物品均为客户端逻辑；Go 服务端不构造角色背包/不推进 gamingTime。 |
| G7-220 | 副本/等级 | 已对齐 | internal/modules/challengemap/service.go:86-108 | enter 只返回配表真实 level（600）与 sign，不做客户端等级强校验，未混入私服放行扩展。 |
| G7-221 | 拳脚/特性 | 存在缺陷 | internal/modules/fist/state.go:136-147；internal/modules/fist/service.go:690-694,1187-1259 | P2：charUnused 单槽归一、首次写 charInUse、无 cleared 过滤已对齐；但老档 charUnused-only 未迁移到 charInUse（与 G3-45 同），旧档特性仍显示未装备。建议：补一次性 v1 迁移标记。 |
| G7-224 | 副本/进入 | 已对齐 | internal/modules/challengemap/service.go:149-199 | confirm_consume 对同图已 charged 的进行中 attempt 幂等回放，不重复扣 strain；enter 只读不改 attempt。 |
| G7-228 | 存档/传承 | 不适用 | internal/modules/saves/handler.go:191-227 | Go 传承接档直接读落盘继承人档，无钱包投影/坏币值修复分支；不存在继承后下载因钱包 NaN 判无存档的路径。 |
| G7-230 | 论剑 | 已对齐 | internal/modules/miscextra/extras.go:42-89 | pvp_roleData_verify 只要求 roleDatas/roleAttrData 为对象、自创条目有 id/templateId；缺展示字段不拒绝（空 roleAttrData 也放行）。 |
| G7-231 | 战斗/切磋 | 不适用 | internal/modules/battle/doc.go:40-46 | NPC/舍友切磋数据兜底为客户端 FightRole 逻辑；Go 不模拟切磋战斗。 |
| G7-234 | 副本/轶闻 | 存在缺陷 | internal/modules/challengemap/service.go:149-199,265-368；internal/modules/challengemap/state.go:202-229 | P1：轶闻上限 90、confirm 扣 strain 已对齐，但正常通关 finish_type=1 不返还，札记入场免扣未实现（与 G4-123 同）。建议：finish(1) 返还 attempt 扣点并按票据规则免扣。 |
| G7-236 | 神兵/特性 | 不适用 | internal/modules/shenbing/doc.go:90-111 | 神兵 effctN 收档保护属 Python GM 扩展；Go 无 GM 特效写入与对应合并。 |
| G7-238 | 战斗/主动技 | 不适用 | internal/modules/gm/module.go:24-95 | GM 主动技满级与客户端副本 Builder/异步卡死均为客户端或 GM 扩展；Go 无该 GM 入口，副本结算回包无主线程等待。 |
| G7-239 | 战斗/副本 | 不适用 | internal/modules/gm/module.go:24-95 | GM 主动技满级与客户端副本 Builder/异步卡死均为客户端或 GM 扩展；Go 无该 GM 入口，副本结算回包无主线程等待。 |
| G7-240 | 拳脚/经脉 | 不适用 | internal/modules/meridian/doc.go:60-72 | 左右经络丸使用条件是客户端道具闸门；Go 无道具使用判定路由。 |
| G7-241 | 武学/主动技 | 不适用 | internal/modules/selfskill/content.go:1-301 | 废案主动技补丁/11 重数据、体力×5 与武学详情回退均为客户端数据/战斗；Go 服务端不持有 skillRes/activeZhao/animRes 表。 |
| G7-242 | 战斗/体力 | 不适用 | internal/modules/selfskill/content.go:1-301 | 废案主动技补丁/11 重数据、体力×5 与武学详情回退均为客户端数据/战斗；Go 服务端不持有 skillRes/activeZhao/animRes 表。 |
| G7-245 | GM/技能 | 不适用 | internal/modules/gm/module.go:24-95 | GM 主动技满级与客户端副本 Builder/异步卡死均为客户端或 GM 扩展；Go 无该 GM 入口，副本结算回包无主线程等待。 |
| G7-254 | 武学/详情 | 不适用 | internal/modules/selfskill/content.go:1-301 | 废案主动技补丁/11 重数据、体力×5 与武学详情回退均为客户端数据/战斗；Go 服务端不持有 skillRes/activeZhao/animRes 表。 |
| G7-255 | 武学/数据 | 不适用 | internal/modules/selfskill/content.go:1-301 | 废案主动技补丁/11 重数据、体力×5 与武学详情回退均为客户端数据/战斗；Go 服务端不持有 skillRes/activeZhao/animRes 表。 |
| G7-260 | 自创/词缀 | 已对齐 | internal/modules/selfskill/content.go:187-201；internal/modules/selfskill/gen.go:106-163 | 品质 2/3/4 分别取 1xxxx/3xxxx/4xxxx 正面家族池最高值档，剔除 effect1<=0 负面词缀，新建默认 quality=4 或随机。 |
| G7-261 | 拳脚/特性 | 存在缺陷 | internal/modules/fist/state.go:136-147；internal/modules/fist/service.go:662-706,1187-1259 | P2：首次领悟写 charInUse、branchInfo 补仅特性技巧已对齐；缺旧档 charUnused→charInUse 迁移（与 G3-45 同），并需保证迁移一次性。建议：补迁移版本标记并在 GM 写入口前执行。 |
| G7-266 | 历史/武学 | 不适用 | internal/modules/inheritskin/doc.go:64-90 | 历史轮次的客户端数据/定义顺序/密钥修复；Go 服务端无对应 Lua 加载逻辑。 |
| G7-276 | 论剑/挑战/梦境 | 已对齐 | internal/modules/biwu/service.go:418-446；internal/modules/biwu/module.go:155-185 | Board 的 addVer=false：type1/2 返回 {body}，type3 直接返回 [名次,人数] 数组，不在 data 顶层加 dataVer。 |
| G7-277 | 论剑/挑战/梦境 | 已对齐 | internal/modules/challengemap/service.go:149-199；internal/modules/challengemap/state.go:202-229 | 轶闻值按 05:00 游戏日补满（上限 90），confirm 真扣 strain，退出/失败不会永久锁死副本（每日恢复路径存在）。 |
| G7-278 | 论剑/挑战/梦境 | 存在缺陷 | internal/modules/challengemap/service.go:221-258,265-368 | P0：is_customs 资格、pending 一次一单已实现，但匆匆了事仍按 def.Resources() 发整档奖励并增加 finished（与 G4-120 同），可反复扫荡集资源/刷通关数。建议：按 CleanID 只发基础奖励、不增 finished。 |
| G7-279 | 论剑/挑战/梦境 | 存在缺陷 | internal/modules/challengemap/service.go:265-368,371-395；客户端 ChallengeMapSystem.lua:557-577 | P0：同 G4-122，grant_type=2 未真实发邮件；客户端 type=2 分支不执行 addItemCount，award_list 中 Loc_Item 奖励丢失。建议：服务端用 mailbox 投递并核对回包 msg。 |
| G7-281 | 拳脚 | 已对齐 | internal/modules/fist/service.go:546-603,776-838；internal/modules/fist/state.go:195-204 | resetCount 恒>=1，显示价与实扣同序号；switch_talent_page 回真实 branchInfo；无投入时回 errcode=2 不扣元宝。 |
| G7-282 | 拳脚 | 已对齐 | internal/modules/fist/service.go:546-603,776-838；internal/modules/fist/state.go:195-204 | resetCount 恒>=1，显示价与实扣同序号；switch_talent_page 回真实 branchInfo；无投入时回 errcode=2 不扣元宝。 |
| G7-283 | 拳脚 | 已对齐 | internal/modules/fist/service.go:546-603,776-838；internal/modules/fist/state.go:195-204 | resetCount 恒>=1，显示价与实扣同序号；switch_talent_page 回真实 branchInfo；无投入时回 errcode=2 不扣元宝。 |
| G7-285 | 地图/杂项 | 已对齐 | internal/modules/shop/handlers_market.go:236-430；internal/modules/shop/content.go:448-474 | buy_trader_goods 不接受 voucher_num 当价格，按服务端货架与 priceOf 扣元宝并校验 itemId 属于当日货架，收据记录 price/priceUnit；不额外扣游字令。 |
| G7-286 | 地图/杂项 | 已对齐 | internal/modules/zhenpinge/doc.go:30-88；internal/modules/zhenpinge/service.go:64-372 | 珍品阁三接口已真实扣江湖令/珍品券、按次数发奖、扣兑换库存并礼券账；保底/兑换限次/幂等均有服务端状态。 |
| G7-287 | 地图/杂项 | 已对齐 | internal/modules/miscextra/extras.go:425-429 | task_list 每项同时返回 task_id 与 state/reward，客户端排序与 getTaskInfo 可正常读取。 |
| G7-288 | 地图/杂项 | 存在缺陷 | internal/modules/shop/handlers_vault.go:660-717；internal/modules/economy/service.go:681-700；internal/modules/festival/handlers_user.go:166-208；internal/modules/miscextra/official.go:508-570 | P0：礼券/活动积分账本已统一到 economy/wallet，兑换会校验并扣减；但 add_currency 仍采信客户端 number 且负数走 remove 时被 scaleAmount 二次取反成加款（Amount=-n、sign=-1 → +n），任意客户端可给自己加 zhounianqin_jf 积分再兑换商品，属经济漏洞。建议：负数取绝对值调用 remove（或拒绝负 number），给 add_currency 加来源/上限/幂等校验，未知币种不要静默落私有账。 |
| G7-289 | 经脉/领悟 | 已对齐 | internal/modules/meridian/action.go:34-66 | getXiuLianState/getLianGongState 与 getXiuLianData/getLianGongData 已实现，data 为对象，状态按 active 恢复。 |
| G7-318 | 论剑/挑战/梦境 | 已对齐 | internal/modules/biwu/service.go:861-1003 | Report 校验 fid/id 与当前 FightID/FID，结算后清 FightID；同 fid+id+result 10 秒内回放防重复加人气/连胜。 |
| G7-319 | 论剑/挑战/梦境 | 存在缺陷 | internal/modules/biwu/state.go:200-237；internal/modules/biwu/service.go:1159-1170,1202-1343 | P0：周切换时 LastWeekSort 取上次 LastSort 快照且 <=0 时默认 1，未按最终榜单固化名次；未开榜或没算过榜的高人气角色可能按第 1 名领取奖励，奖励虚高/多领元宝。建议：周切换时固化最终榜单名次，缺失名次按实际垫底或拒绝领取，不得默认 1。 |
| G7-320 | 论剑/挑战/梦境 | 已对齐 | internal/modules/biwu/service.go:1202-1343 | get_fight_reward 用 wallet.Ledger.Credit 真发元宝（trans_id 幂等），奖励列表/领取共用 rewardRule。 |
| G7-321 | 论剑/挑战/梦境 | 已对齐 | internal/modules/dreamworld/service.go:595-608,691-699；internal/modules/dreamworld/content.go:272-299 | 梦境/南柯结算经验写入 loc_attrTab（1=exp），由客户端 role:addAttr 生效；服务端不写角色档经验，与官方口径一致。 |
| G7-322 | 论剑/挑战/梦境 | 存在缺陷 | internal/modules/dreamworld/service.go:595-604；internal/modules/dreamworld/content.go:241-257 | P2：梦内呓语只发“天随人愿”天赋加成的额外量（TalentYiyuBonus），没有任何基础产出；未解锁该天赋的号每次结算得 0，摘梦阁无法消费。建议：确认官方基础值；无表则按层/难度给基础呓语并叠加天赋加成。 |
| G7-326 | 拳脚 | 存在缺陷 | internal/modules/homeland/zhao.go:172-260 | P2：zhao_practice 的 curr_num 已改为凝神丹并扣费，但回包缺少 max_num（未与 get_zhao_practiceInfo 同口径返回凝神丹上限），也未另字段返回精力/精力上限；客户端对练后显示可能缺上限。建议：补 max_num=currency_limit(ningshendan)，并按官方字段另回精力信息。 |
| G7-327 | 拳脚 | 存在缺陷 | internal/modules/fist/service.go:303-316,432-434；internal/modules/fist/assets/tasks.json（cdType=3 共 51 条） | P0：taskState/FinishTask 只处理 CDType==2，cdType=3（Fixed cd=[3,week,...]）的 51 条任务不写 CDEnd、无冷却，可无限重复领奖。建议：按 cd=[类型,周/日,时,分,秒] 计算下次刷新写入 CDEnd，并与 Interval 共用判定。 |
| G7-328 | 拳脚 | 存在缺陷 | internal/modules/meridian/action.go:69-132,137-240；internal/modules/fist/service.go:873-1036 | P1：lianGongStart/xiuLianStart 只记录 XinShen/Tili 字段，不扣 xsCurr 与练功体力（fist 模块也无扣减接口），finish 也不回加；心神与笃志可无限使用。建议：在 Start 扣 xsCurr/tili 并落盘、Finish 按规则回加，或统一并入 fist 账本。 |
| G7-329 | 拳脚 | 存在缺陷 | internal/modules/fist/service.go:395-399 | P1：finish_fist_task 在奖励含 type=3 道具且 bagEnough!=1 时直接 errcode1“背包空间不足”拒绝；客户端/官方语义是允许完成并把道具邮寄/记待领。建议：bagEnough=0 仍结算并记账，type-3 奖励走 mailbox 或待领附件，回包照常含 reward。 |
| G7-330 | 拳脚 | 已对齐 | internal/modules/hanguptask/service.go:168-198 | get_hangUp_yashi_time 实时读取 _shop.privilege.yashi_expired_time 并按 start→min(now,72h,expiry) 计算，续费雅士自动延长加成区间，不冻结在开始时刻。 |
| G7-348 | 地图/杂项 | 已对齐 | internal/modules/intelligence/service.go:121-165 | buy_day_intelligence 返回 intelligence_list={id,is_read} 对象数组，不是裸 id 列表。 |
| G7-349 | 地图/杂项 | 已对齐 | internal/modules/shop/handlers_market.go:236-289；internal/modules/shop/handlers_vault.go:397-450；internal/modules/shop/content.go:448-474 | buy_mingbi_goods/buy_mask_piece_2 按服务端 priceOf（与列表同函数）扣冥币/美誉并校验当日货架，不固定扣 1。 |
| G7-350 | 地图/杂项 | 存在缺陷 | internal/modules/intelligence/service.go:84-119,126-216 | P0：upload_intelligence_data 把客户端上行的 currency_type/price 直接存进当日账，buy_day_intelligence 按该值扣款；currency_type 0/1 直接免费、price=0 也免费，改包即可 0 元购买情报。建议：服务端保存模板 id 并按模板表重算 price/currency_type，校验 currency_type∈{1,2,3} 且 price>0，扣款走钱包并返回扣后余额。 |
| G7-351 | 地图/杂项 | 已对齐 | internal/modules/miscextra/shop.go:225-380 | get_sect_supportShop/buy 校验解锁条件、角色门派归属与每日兑换次数（05:00 重置），预检余额后扣款发放。 |
| G7-352 | 地图/杂项 | 已对齐 | internal/modules/miscextra/shop.go:13-109 | 雅士福利 type=2 固定只换凝神丹 goodsID，type=1 只允许配置内残页；扣额度与发货失败回滚/幂等已实现。 |
| G7-353 | 地图/杂项 | 已对齐 | internal/modules/homeland/extension.go:19-130；internal/modules/homeland/module.go:189 | 正式路由由 homeland 注册，扩建费用按 len(links)*800 服务端计算，校验房间/连接/归属/银票，不采信客户端 point（mapshop 内旧实现已不注册）。 |
| G7-354 | 地图/杂项 | 已对齐 | internal/modules/miscextra/extras.go:573-640 | conditionMet 支持 and/or 条件组合与 map 进度累计，3 个“完成一项即可”任务可正常判定领奖。 |
| G7-355 | 地图/杂项 | 存在缺陷 | internal/modules/shop/service.go:111-243 | P0：purchase 在 roledata.Update 内先 ledger.Debit 元宝，再做角色扣款/发放/落盘；后续步骤或保存失败时没有失败补偿，只依赖同一请求键重试，可能短时/长期钱货分离。建议：角色档失败时逆序回滚钱包流水（或改用同事务/outbox），sold 账与成功一起提交。 |
| G7-356 | 经脉/领悟 | 已对齐 | internal/modules/meridian/insight.go:162-376 | complete/fuse/advance 均有持久回放（LastDone/LastFuse/LastAdv 短 TTL）；多币种扣款先全量预检再扣，失败 refundResources。 |
| G7-357 | 经脉/领悟 | 已对齐 | internal/modules/meridian/service.go:124-143,215-264,509-568 | unlock_hidden_meridian_gems/start_break_through_realm 通过 economy.UpdateCurrencies 真扣 dmartial/amartial/bmartial 等，失败回滚。 |
| G7-358 | 经脉/领悟 | 已对齐 | internal/modules/meridian/insight.go:27-45,304-376；internal/modules/meridian/service.go:124-187 | get_insight_data 的 meditateenergyNum 读钱包/角色档同源；advance 扣款后把 state.Energy 同步为钱包余额，无双账。 |
| G7-359 | 经脉/领悟 | 存在缺陷 | internal/modules/meridian/insight.go:442-499；tools/contentgen/custom_meridian.go:258-272 | P1：advanceMissing 用 containsString 或单串相等匹配 wxclassify，不按 # 拆分多分类；roleSkills 统计所有已学技能（含自创/基本功/知识），未按客户端排除口径，NeedTotal 与分类计数可偏差导致合法晋升被拒或误判。建议：拆分逗号/# token 匹配，排除 selfCreated 与 type 1/6/7 等，补快意剑法/一刀流单测。 |
| G7-370 | 自创/传承/神兵 | 已对齐 | internal/modules/inheritskin/inherit.go:449-485 | study_other_skill 按 userid 聚合该前辈所有匹配世代 parentSkills；未知身份/目标不在池/空池均业务失败且不写 studied。 |
| G7-371 | 自创/传承/神兵 | 已对齐 | internal/modules/shenbing/service.go:89-94；internal/modules/shenbing/shenbing_test.go:42-52 | contains_blocked_word 仅真正命中屏蔽词回 errcode=1，缺参数回 2，空串回 0；不会触发客户端 errcode=1 的 nil 拼接。 |
| G7-372 | 自创/传承/神兵 | 已对齐 | internal/modules/inheritskin/wash.go:39-53,126-131,134-143 | get_attribute_times cooltime 返回剩余秒数（ExpiresAt-now，过期归 0），不是总时长；remove 成功后再延长窗口。 |
| G7-373 | 自创/传承/神兵 | 存在缺陷 | internal/modules/shenbing/doc.go:108-109；internal/modules/shenbing/service.go:141-167 | P2：get_weapon_cuilian_num 只读 SQL 账；未合并角色档旧 shenBingItems[].cuilianitems/cuilianCount 作基线（doc 明示未合并），老武器熔兵返料拿不到如意。建议：空账时用客户端 cuilianCount 建基线或 min(账本, 上报)。 |
| G7-408 | 地图/杂项 | 已对齐 | internal/modules/mapshop/handlers_misc.go:58-116；internal/modules/mapshop/assets/wish_rewards.json | get_seventh_reward/2 的 daoju 配表键均为真实物品 id（jiu106/yeshushuji*/…），无武学 skill id；服务端入账 currency、daoju/shuxing 原样返回。 |
| G7-411 | 自创/传承/神兵 | 已对齐 | internal/modules/shenbing/service.go:169-237；internal/modules/shenbing/doc.go:85-88 | incr_weapon_cuilian_num 按 wid+results 同请求 10s 回放、并做服务端成功总数单调上限，重复批次不累加/熔兵返料不翻倍。 |
| G7-417 | 地图/杂项 | 存在缺陷 | internal/modules/miscextra/board.go:291-332 | P2：榜单行数不足 10 时不做补位，body.list 仅真实行；客户端在 #list<10 时不渲染 body.mine，小服玩家看不到自己的名次。建议：按 ceil(len/10)*10 补位行（排序键 0，过 _row_of）。 |
| G7-418 | 地图/杂项 | 存在缺陷 | internal/modules/miscextra/board.go:164-198 | P2：boardRow 未返回 guanzhi（officialType）与 zhengji（officialAchievement），藏书榜/排名行缺少官职政绩字段，客户端称号列恒显示白身。建议：boardRow 补 guanzhi/zhengji 数字字段。 |
| G7-419 | 地图/杂项 | 存在缺陷 | internal/modules/mapshop/handlers_activity.go:286-318；internal/modules/dailymisc/service.go:42-50 | P1：update_daily_point 写 _mapshop 日账（daily.FzMax/QuestionPoint），dailymisc get_daily_board/get_daily_reward 读角色 daily_point/_dailyMiscState，二者无桥接；答题活动积分永远进不了榜单/奖励。建议：写入榜单实际读取的账本或让 get_daily_* 合并读 _mapshop 日账。 |
| G7-443 | 拳脚 | 不适用 | internal/modules/fist/module.go:17-95；internal/modules/biwu/module.go:20-40 | 死接口/客户端无活调用：Go 注册的是官方 camelCase 路由本体且无重复别名；get_fight_yuanbao/get_fond_dream_reward 均按官方实现，清理客户端封装不属服务端缺陷。 |
| G7-444 | 拳脚 | 已对齐 | internal/modules/hanguptask/service.go:168-198,290-346 | upload_abnormal_hangUp_task 已实现（校验 task_id/version/taskStartTime，冲突拒绝、同版幂等）；get_hangUp_yashi_time 版本找不到回 errcode 2。 |
| G7-445 | 经脉/领悟 | 存在缺陷 | internal/modules/meridian/service.go:333-371,509-615 | P1：FinishVessel/FinishBreakThrough 不校验 now>=FinishTime，可立即完成跳过 60s~50280s 计时；StartBreakThrough 不校验当前图窍关全通/非最高层，Finish 不校验前置。建议：Finish 校验 slot.active、id 匹配、now >= finishTime-2s，破境要求本图 groove 全激活；Start 校验前置与层级。 |
| G7-446 | 经脉/领悟 | 不适用 | internal/modules/meridian/doc.go:60-72 | fzBreak100 支线随机事件读取在客户端 Meridian.lua；Go 服务端无该事件分支。 |
| G7-447 | 自创/传承/神兵 | 已对齐 | internal/modules/shenbing/service.go:404-452；internal/modules/selfskill/service.go:263-349,352-404 | remove_yuanbao 失败应答也带非空余额壳；complete_book/learn_book 失败走 errcode/errmsg，不伪造 {createdBooks:[]} 成功。 |
| G7-448 | 自创/传承/神兵 | 已对齐 | internal/modules/shenbing/service.go:404-452；internal/modules/selfskill/service.go:263-349,352-404 | remove_yuanbao 失败应答也带非空余额壳；complete_book/learn_book 失败走 errcode/errmsg，不伪造 {createdBooks:[]} 成功。 |
| G7-449 | 自创/传承/神兵 | 已对齐 | internal/modules/dailymisc/handlers_misc.go:360-378；internal/modules/shenbing/service.go:467-530 | martial_upgrade 走 economy 扣款并更新角色档货币；get_martial_upgrade_currency 读同一角色档四币余额（amartial 等为 serverOwned，上传不可回滚）。 |
| G7-450 | 自创/传承/神兵 | 存在缺陷 | internal/modules/selfskill/service.go:263-349,459-532；internal/modules/inheritskin/inherit.go:177-184；internal/modules/selfskill/doc.go:36,46,66 | P1：自创书名/招式名与继承人名服务端只做非空/长度（继承名）/本账号重名，未接屏蔽词表、未校验官方全局重名（doc 明示 Name::isForbid 未接）；客户端本地校验可被绕过。建议：三处统一调用 shenbing.BlockedWord 或公共屏蔽词模块+长度检查，complete_book 对照官方技能名去重。 |
| G7-451 | 论剑/挑战/梦境 | 存在缺陷 | internal/modules/dreamworld/service.go:405-425,831-873；internal/modules/dreamworld/assets/rewards.json | P2：梦境币无产出：奖励表无 dreamCoins 条目，grantCurrency 仅发 dreamYiYu；get_event_record.point 恒 0，upload_event_record 的天赋事件扣费永远失败。建议：确认官方梦想币产出（结算/事件/奖励表）并补内容基线，余额不足拒绝事件并回 errcode。 |
| G7-452 | 论剑/挑战/梦境 | 存在缺陷 | internal/modules/dreamworld/service.go:560-580,676-697；internal/modules/dreamworld/module.go:205-220 | P2：重复 dreamworld_complete/fond 结算命中持久签名后回放缓存 data 且 errcode=0；客户端以 errcode==1 表示“角色信息重复上传”，重试会再次弹结算/奖励。建议：重复请求回 errcode=1 或空 data，仅同签名短 TTL 可回放。 |
| G7-453 | 论剑/挑战/梦境 | 不适用 | internal/modules/fist/module.go:17-95；internal/modules/biwu/module.go:20-40 | 死接口/客户端无活调用：Go 注册的是官方 camelCase 路由本体且无重复别名；get_fight_yuanbao/get_fond_dream_reward 均按官方实现，清理客户端封装不属服务端缺陷。 |
| G7-454 | 论剑/挑战/梦境 | 存在缺陷 | internal/modules/biwu/service.go:1033-1050 | P2：can_watch_fight 已观战已回 errcode 2 + data.fid（该部分对齐）；但未实现 23 点关闭/休赛窗口回 errcode 6，客户端查看窗口可能错过专用分支。建议：按官方时间窗在 23 点后回 errcode 6。 |
| G7-455 | 论剑/挑战/梦境 | 已对齐 | internal/modules/challengemap/service.go:418-436,496-515；internal/modules/dailymisc/handlers_debug.go:201-220 | challengemap_unfinished 按 CurrentMap/Charged 返回 1/2，reenter 有状态下返回 map 信息，断线续玩链路可用。 |
| G7-456 | 论剑/挑战/梦境 | 已对齐 | internal/modules/biwu/state.go:244-249 | gameWeek 以周三 00:00 为周起点切周，与客户端周三清榜一致。 |

## 三、缺陷修复建议清单（按优先级）

### P0（经济/扣款/发奖/越权/丢档）

1. **G2-148**：经脉印记镜像未接入存读档：reconcileImprintings 仅单测调用（全仓无生产调用者），serverOwnedFields 也未含 m_meridianImprintings/_meridianImprintMirror；旧档/备份上传可把 mPageList 清空且服务端无法补回 → 丢档。
2. **G3-55**：get_challengemap_task_reward 服务端 grantItem 真发物品同时把 reward 数组返回；客户端 ChallengeClearTimes:105 又 fromNetworkGrantGoods 本地再发一次，无去重标记，双账本/可能双计。
3. **G3-109**：传承已切槽但客户端未下载窗口内，v2 导出只含 account_slots 对应 role_saves，不含待下载 pending 继承人的 role_saves/第二元素与传承链，迁移后备份缺新角色 → 丢档。
4. **G3-110**：v2 导出/导入只覆盖角色档、钱包、邮箱、账户元数据；inheritskin_chain/theme/wash_record 与 lineage 前世快照未随包迁移，迁移后传承历史/皮肤/任务/道具/书案记录丢失 → 丢档。
5. **G4-110**：合并项中 MAP-09 仍开放：情报购买价格/币种由客户端上行，可 0 元购买（详见 G7-350 P0，建议按模板重算价格并服务端扣款）；MAP-08 冥币/美誉价格与货架校验、MAP-13 OR 条件已对齐。
6. **G4-120**：匆匆了事资格/一次一单已收紧，但 Award 仍按 def.Resources() 发整档服务端资源并 st.Finished++，未用 CleanID 降为基础奖励、也未禁止增加通关计数；重复扫荡可刷资源/通关数。
7. **G4-122**：award 的 type=2 只回 isEmail 文案/标志，不调用 mailbox 投递；客户端 getAward 在 grantAwardType==2 时跳过 Loc_Item（ChallengeMapSystem.lua:563-566），award_list 中 type=1 本地物品既未入包也无邮件，确定性丢失。服务端资源 rsesources 虽直接入账，但本地物品奖励丢失。
8. **G7-188**：roleData 拆包、heirName、第二元素 tail 已处理；但 savetransfer v2 快照不含待下载 pending 继承人档与传承链，切槽窗口导出会缺新角色/第二元素 → 丢档。
9. **G7-278**：is_customs 资格、pending 一次一单已实现，但匆匆了事仍按 def.Resources() 发整档奖励并增加 finished（与 G4-120 同），可反复扫荡集资源/刷通关数。
10. **G7-279**：同 G4-122，grant_type=2 未真实发邮件；客户端 type=2 分支不执行 addItemCount，award_list 中 Loc_Item 奖励丢失。
11. **G7-288**：礼券/活动积分账本已统一到 economy/wallet，兑换会校验并扣减；但 add_currency 仍采信客户端 number 且负数走 remove 时被 scaleAmount 二次取反成加款（Amount=-n、sign=-1 → +n），任意客户端可给自己加 zhounianqin_jf 积分再兑换商品，属经济漏洞。
12. **G7-319**：周切换时 LastWeekSort 取上次 LastSort 快照且 <=0 时默认 1，未按最终榜单固化名次；未开榜或没算过榜的高人气角色可能按第 1 名领取奖励，奖励虚高/多领元宝。
13. **G7-327**：taskState/FinishTask 只处理 CDType==2，cdType=3（Fixed cd=[3,week,...]）的 51 条任务不写 CDEnd、无冷却，可无限重复领奖。
14. **G7-350**：upload_intelligence_data 把客户端上行的 currency_type/price 直接存进当日账，buy_day_intelligence 按该值扣款；currency_type 0/1 直接免费、price=0 也免费，改包即可 0 元购买情报。
15. **G7-355**：purchase 在 roledata.Update 内先 ledger.Debit 元宝，再做角色扣款/发放/落盘；后续步骤或保存失败时没有失败补偿，只依赖同一请求键重试，可能短时/长期钱货分离。

### P1（玩法规则偏差）

1. **G2-17**：finishNextRoleTask 直接采信并落盘客户端 roleData，只改 userid/name/inheritCount，不按客户端白名单重建角色级 state，也不清空白名单外字段；旧客户端/改包可把拳脚、自创、师门、比武等前世进度带入继承人。
2. **G2-74**：add_prop 写 dailymisc 私有 _dailyMiscState.prop，而 inherit_skin 的 get_propList/use_create_prop/use_improve_prop 读 _misc.prop；两本道具账分裂，GM/活动加的创作卷轴在自创面板看不到也用不了。
3. **G2-157**：stop_hang_up_task 找不到匹配挂机记录时回 errcode 2 参数异常，未按规则返回 phantom 零奖励结算让客户端收尾；配合客户端 update 每帧重试会形成请求风暴（GM 重置/删档/回滚可触发）。
4. **G4-82**：get_config_times 读 _misc.configTimes（消费模块未回写，通常恒 0），remove_config_point 却按 _mapshop 当日计数计价扣钱包；界面显示免费/低价，实际每次扣 20-100 元宝，限购展示失效。
5. **G4-123**：confirm_consume 真扣 strain，但 finish_type=1 正常结算/Award 未返还真正扣过的轶闻值（仅跨 05:00 补满）；札记/拜帖免扣与同组门票优先由客户端本地，服务端未识别。
6. **G7-234**：轶闻上限 90、confirm 扣 strain 已对齐，但正常通关 finish_type=1 不返还，札记入场免扣未实现（与 G4-123 同）。
7. **G7-328**：lianGongStart/xiuLianStart 只记录 XinShen/Tili 字段，不扣 xsCurr 与练功体力（fist 模块也无扣减接口），finish 也不回加；心神与笃志可无限使用。
8. **G7-329**：finish_fist_task 在奖励含 type=3 道具且 bagEnough!=1 时直接 errcode1“背包空间不足”拒绝；客户端/官方语义是允许完成并把道具邮寄/记待领。
9. **G7-359**：advanceMissing 用 containsString 或单串相等匹配 wxclassify，不按 # 拆分多分类；roleSkills 统计所有已学技能（含自创/基本功/知识），未按客户端排除口径，NeedTotal 与分类计数可偏差导致合法晋升被拒或误判。
10. **G7-419**：update_daily_point 写 _mapshop 日账（daily.FzMax/QuestionPoint），dailymisc get_daily_board/get_daily_reward 读角色 daily_point/_dailyMiscState，二者无桥接；答题活动积分永远进不了榜单/奖励。
11. **G7-445**：FinishVessel/FinishBreakThrough 不校验 now>=FinishTime，可立即完成跳过 60s~50280s 计时；StartBreakThrough 不校验当前图窍关全通/非最高层，Finish 不校验前置。
12. **G7-450**：自创书名/招式名与继承人名服务端只做非空/长度（继承名）/本账号重名，未接屏蔽词表、未校验官方全局重名（doc 明示 Name::isForbid 未接）；客户端本地校验可被绕过。

### P2（边界/校验/兼容/展示）

1. **G0-17**：登录/下载路径均未向角色档下发 `_flags.PVP战斗状态=离线模式`；客户端 BaseMap:__connectWeb 仍可能尝试连 PVP/读本地 MapPvp。
2. **G0-127**：神兵上限状态写在 _economy.arsenalLevel/weaponholdLevel（已与 warehouseLevel 分离），但登录响应未下发 arsenal_level/weaponhold_level（也不含 bagShenBingNumLimit/shenBingNumLimit 反查），客户端仓库/神兵面板等级可能显示默认。
3. **G2-19**：传承次数服务端以 inheritskin_chain 完成条数为准，canInherit 用链计数；但登录响应 role.inheritCount 恒写 0，与链/角色档口径不一致，客户端显示/门槛读取可能漂移。
4. **G2-72**：GM test_get/update_hang_task 把 _hangup 当 JSON 对象读写，而 hanguptask 模块把 _hangup 存为结构化 JSON 字符串；read 恒空、update/reset 会以扁平对象覆盖整账，导致挂机记录丢失/无法重置。
5. **G2-97**：jingNow 只在观察到的 role.jing != JingSeen 时清空 JingSpent；GM/存档把 jing 重设为同值时 JingSpent 不清零，仍误报资源不足（缺少角色档版本/mtime 判据）。
6. **G2-105**：CreateZhao 在已有 creating 时沿用旧 templateId，未校验/用本次上行 methods 的 SkillByThird 模板回填；旧档 templateId 失效时客户端 SkillCreator 查不到模板。
7. **G2-112**：normalize 的 nextId 只扫描 books 忽略 creating；旧账 creating.id 较大时，成书后 nextId 仍停在较小值，下一本新书可能复用已有 id 覆盖客户端 createdSkillData。
8. **G2-162**：start_hang_up_task 只校验 extra 是对象，不校验 kongfu/luck/inheritAddition/shiSiZhenValue 为有限数字；缺失/非法请求仍会落挂机记录，埋下客户端无法收尾的旧局。
9. **G3-45**：读档 normalize 只把多槽 charUnused 截成末条，不把“charInUse 空、charUnused 有 1 条”的老档迁移到装备位；老档首次特性显示为未装备。
10. **G3-111**：官方新角色资质继承/门派生灭/背包转移公式未实现（doc 明示跨系统继承未搬入）；传承只完成链、继承人档、皮肤与请教。
11. **G4-124**：loadAnecdote 以 AnecdoteMax=90 初始化并按存储值只升上限，但旧账 max=5 且当日已过时只抬 Max 不补 Number，仍只有 5；attempt 清理与 finish(2) 约束基本对齐。
12. **G6-42**：heirDocument 只补 userid/name/inheritCount，不按 Role.lua 模板补齐 inherit 22 字段与 inheritHistory；上行 roleData 缺字段时继承人档直接缺结构，客户端读 inherit.userid/ipairs(inheritHistory) 可崩。
13. **G6-49**：服务端 chain 保存了历史/旧角色快照，但下载与预落盘不把服务端 history 投影到 role.inheritHistory，仅依赖客户端自写；客户端存档缺失/旧档时地图不出现历代前辈 NPC、无法请教。
14. **G6-50**：多世服务端历史未与客户端 inheritHistory 合并投影，仅依赖客户端克隆逻辑；旧档/异常客户端历史不完整时新追加世不下发，第 2 世前辈 NPC/请教入口丢失。
15. **G7-179**：同 G6-50，服务端未做多世历史合并投影，第二世及以后新增世完全依赖客户端自行写入 inheritHistory。
16. **G7-186**：同 G6-49，服务端 history 未投影到角色档 inheritHistory，下载后前辈 NPC 依赖客户端本地历史。
17. **G7-187**：同 G6-42：预落盘/下发未补 inherit 默认模板与 inheritHistory，缺字段的继承档可直接导致客户端登录崩溃。
18. **G7-221**：charUnused 单槽归一、首次写 charInUse、无 cleared 过滤已对齐；但老档 charUnused-only 未迁移到 charInUse（与 G3-45 同），旧档特性仍显示未装备。
19. **G7-261**：首次领悟写 charInUse、branchInfo 补仅特性技巧已对齐；缺旧档 charUnused→charInUse 迁移（与 G3-45 同），并需保证迁移一次性。
20. **G7-322**：梦内呓语只发“天随人愿”天赋加成的额外量（TalentYiyuBonus），没有任何基础产出；未解锁该天赋的号每次结算得 0，摘梦阁无法消费。
21. **G7-326**：zhao_practice 的 curr_num 已改为凝神丹并扣费，但回包缺少 max_num（未与 get_zhao_practiceInfo 同口径返回凝神丹上限），也未另字段返回精力/精力上限；客户端对练后显示可能缺上限。
22. **G7-373**：get_weapon_cuilian_num 只读 SQL 账；未合并角色档旧 shenBingItems[].cuilianitems/cuilianCount 作基线（doc 明示未合并），老武器熔兵返料拿不到如意。
23. **G7-417**：榜单行数不足 10 时不做补位，body.list 仅真实行；客户端在 #list<10 时不渲染 body.mine，小服玩家看不到自己的名次。
24. **G7-418**：boardRow 未返回 guanzhi（officialType）与 zhengji（officialAchievement），藏书榜/排名行缺少官职政绩字段，客户端称号列恒显示白身。
25. **G7-451**：梦境币无产出：奖励表无 dreamCoins 条目，grantCurrency 仅发 dreamYiYu；get_event_record.point 恒 0，upload_event_record 的天赋事件扣费永远失败。
26. **G7-452**：重复 dreamworld_complete/fond 结算命中持久签名后回放缓存 data 且 errcode=0；客户端以 errcode==1 表示“角色信息重复上传”，重试会再次弹结算/奖励。
27. **G7-454**：can_watch_fight 已观战已回 errcode 2 + data.fid（该部分对齐）；但未实现 23 点关闭/休赛窗口回 errcode 6，客户端查看窗口可能错过专用分支。

