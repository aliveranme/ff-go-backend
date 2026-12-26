# main-reverse 开发期游戏问题清单 · Part 0（docs/00–23）

- 覆盖文档：`00-recon.md`、`01-lua-decrypt.md`、`02-price-analysis.md`、`03-gm-backdoor.md`、`04-offline-branch.md`、`05-report.md`、`06-integrity-check.md`、`07-offline-feasibility.md`、`08-remove-danji-license-gate.md`、`09-enable-gm-panel.md`、`10-official-backend-takeover-plan.md`、`11-official-data-sync-plan.md`、`12-official-capture-log.md`、`13-l2-relay-guide.md`、`14-official-request-signature.md`、`15-official-embedded-apk-build.md`、`16-fixes-2026-10-23.md`、`17-partial-machine-boot-failure.md`、`18-apk-audit-2026-10-24.md`、`19-five-issues-2026-10-24.md`、`20-three-issues-2026-10-24.md`、`21-shenbing-merchant-2026-10-24.md`、`22-gm-money-wallet-reconcile-2026-10-24.md`、`23-merchant-identity-2026-10-24.md`
- 条目总数：159 条（G0-01 至 G0-159）
- 说明：同一根因跨文档重复只保留一条，全部来源合并列出；纯构建/流程工具问题仅在不收录会遮挡游戏功能缺陷时收录并标注。

---

## 一、通用 / 启动与客户端平台

| 编号 | 模块 | 问题（现象 + 根因） | 官方规则 / 修复要求 | 来源 | main-reverse 状态 | Go 审查点 |
|:--|:--|:--|:--|:--|:--|:--|
| G0-01 | 通用/启动 | 启动链 `get_token`/`createAccount`/`getGameUserInfo`/`downloadUserData` 四道网络硬闸门无本地兜底，断网黑屏 | 必须按客户端契约返回成功态，或本地 Mock 完整链路 | `docs/07-offline-feasibility.md:80-101` | 已修复（M1 自建后端接管） | 核对 `gameapi`/`account` 启动四接口的返回结构与错误码 |
| G0-02 | 通用/授权 | base.apk 单机整合包客户端每 5 秒轮询 `/fz_license`，服务端 `_DANJI` 未授权时除 7 个白名单外所有 `/api/*` 回 `-999`；只删 `license_required.flag` 会卡「等待授权」页 | 拆除客户端激活闸与服务端总闸，恢复官方启动流程且零外联 | `docs/08-remove-danji-license-gate.md:12-134` | 已修复（仅 base.apk 线） | 确认 Go 服务端不引入授权闸和 `-999` 拦截；若复用单机包检查 `/fz_license` |
| G0-03 | 通用/热更新 | 官方热更新把 `DebugLayer` 下 12 个文件抹成 `return {}`，APK 内置完整 GM 层未同步替换 | 发行应抹除整个 DebugLayer（含 APK 内置层），或由服务端拒绝非授权 GM | `docs/01-lua-decrypt.md:88-101`、`docs/06-integrity-check.md:362-380` | 客户端侧（构建显式跳过抹除文件） | GM 权限与审计必须服务端做，不依赖客户端脚本存在 |
| G0-04 | 通用/完整性 | 修改 `assets/src/**` 或 `assets/res/**` 任一字节，原生 `UpdateManager::checkAllFileMD5()` 报「文件损坏, 请重启游戏」 | 改包须重建 MD5 清单，或让 `getMd5List` 回 `errcode=5` 跳过校验 | `docs/06-integrity-check.md:16-26`、`docs/06-integrity-check.md:307-322`、`docs/08-remove-danji-license-gate.md:135-164` | 客户端侧（补丁/errcode=5） | 若 Go 实现更新接口，保持 `getMd5List` 的跳过语义 |
| G0-05 | 通用/热更新 | 可写热更新目录 `files/updatePath_*` 优先于 APK assets，会遮蔽内置补丁与数据表 | 修改后需清理热更新目录或通过更新通道下发 | `docs/15-official-embedded-apk-build.md:123` | 客户端侧/待观察 | 服务端内容以官方基线为准，不能依赖设备残留客户端表 |
| G0-06 | 内嵌启动/ABI | 仅 `arm64-v8a` 有 `libpybin.so`/Python 运行时，`armeabi-v7a` 设备必起不来 | 为 32 位打包同版本 arm 运行时与 `pyroot_arm.zip` | `docs/17-partial-machine-boot-failure.md:30-98` | 已修复（静态断言，无真机） | Go 原生构建需同时覆盖 `armv7`/`arm64` |
| G0-07 | 内嵌启动/存储 | 解压 185MB 失败后返回值被调用方丢弃，半解压目录残留；无空间预检（需约 1GB） | 检查解压返回值、启动前 StatFs 预检并给出可见提示 | `docs/17-partial-machine-boot-failure.md:102-140`、`docs/17-partial-machine-boot-failure.md:332-337` | 部分修复（预检未做） | 启动自检校验资源完整性并快速失败 |
| G0-08 | 内嵌启动/ROM | 部分国产 ROM 的 SELinux/W^X 拦截 `/data/data` 下 PIE 可执行，启动失败仅 `Log.e` | 需 logcat/avc 取证并透出失败原因 | `docs/17-partial-machine-boot-failure.md:143-158` | 未修复 | 原生启动器需能上报明确错误码 |
| G0-09 | 内嵌启动/闸门 | Python 未启动时闸门空等 `PY_WAIT_MS=90s`，失败原因吞掉，表现为 App 卡死 | 启动明确失败即放弃等待并把原因回给客户端 | `docs/17-partial-machine-boot-failure.md:162-173`、`docs/17-partial-machine-boot-failure.md:339-340` | 部分修复 | 启动失败即时反馈客户端 |
| G0-10 | 内嵌启动/网络 | 内嵌服务端 `Server(('0.0.0.0', 7902))` 监听所有网卡，同 WiFi 可直连 | 改为仅监听 `127.0.0.1` | `docs/17-partial-machine-boot-failure.md:175-177`、`docs/17-partial-machine-boot-failure.md:342-345` | 未修复 | Go 服务端默认绑定 loopback，勿开 0.0.0.0 |
| G0-11 | 模拟器/依赖 | PackageManager/Houdini 只保留 `.so` 结尾库，丢弃带版本号 `libz.so.1`，模拟器启动必炸 | 补齐无版本号 soname 依赖（`pylibs_arm64/32.zip`） | `docs/19-five-issues-2026-10-24.md:27`、`docs/19-five-issues-2026-10-24.md:179` | 已修复 | 无（Go 单二进制/自带依赖） |
| G0-12 | 模拟器/ABI | x86_64（模拟器/平板/ChromeOS）Python 运行时未打包 | 如需支持则采集 x86_64 运行时 | `docs/17-partial-machine-boot-failure.md:328-331` | 未修复 | 确认 Go 构建目标是否含 x86_64 |

---

## 二、协议 / 登录 / 更新 / 长连接

| 编号 | 模块 | 问题（现象 + 根因） | 官方规则 / 修复要求 | 来源 | main-reverse 状态 | Go 审查点 |
|:--|:--|:--|:--|:--|:--|:--|
| G0-13 | 协议/引导 | `get_game_config` 曾把 `serverList` 放顶层，客户端解析不到后静默重试 5 次报 `get confit failed` 并 `SIG:9` 自杀；官方结构是 `{errcode,data:"json字符串"}`，`data` 内按渠道分键（`_common` 兜底） | 返回三层嵌套结构，含 `notice/serverList/updateList/socketList` 且 host 指向本机 | `docs/10-official-backend-takeover-plan.md:455-476` | 已修复 | `gameapi` 引导接口严格按 `_common`/渠道分段输出三层结构 |
| G0-14 | 协议/版本 | `get_version_info` 字段曾放顶层，`LauncherActivity` `getJSONObject("data")` 抛异常弹「更新失败」 | `{errcode:0,data:{versionCode,versionName,isOpen,...}}`，版本号低于已装且 `isOpen!=yes` 不触发更新 | `docs/10-official-backend-takeover-plan.md:478-497` | 已修复 | 核对启动版本闸门接口的 `data` 包装与字段 |
| G0-15 | 协议/更新 | `getMd5List` 回 `errcode=0` 会逐字节校验，任一不符永久「文件损坏」；须回 `errcode=5` 才跳过 | 官方合法跳过分支是 `errcode=5`；`v1/checkUpdate` 回 `errcode=1` 表示无需更新 | `docs/10-official-backend-takeover-plan.md:502-513` | 已修复 | Go 若实现 `/v1/getMd5List`、`/v1/checkUpdate` 需保持此语义 |
| G0-16 | 协议/加密 | 握手 `exchange_publickey` 换钥后未即时刷新 `FZJH03`，服务重启后首个带正文请求用默认钥解出乱码，参数静默全空 | 每次握手/启动后登记新会话钥 | `docs/10-official-backend-takeover-plan.md:546`、`docs/12-official-capture-log.md:16` | 已修复 | 会话密钥按 uuid/会话保存，握手与重启后全程一致 |
| G0-17 | 战斗/PVP | 客户端 `MapPvp` 在本地 SharedPreferences 服务端改不到；需下发角色存档 flag `PVP战斗状态=离线模式` 才拦住 `BaseMap:__connectWeb()`（残留：邮箱检查门控读本地 MapPvp，服务端改不到） | 三条下发路径都写 `role['_flags']['PVP战斗状态']='离线模式'` | `docs/10-official-backend-takeover-plan.md:555-574` | 已修复 | 核对 `battle/fight` 与存档 flag 让 PVP 走离线 |
| G0-18 | 协议/加密 | `FXXF03` 实际是 XXTEA 而非 AES（潜伏，当前未用） | 若启用须按 XXTEA 实现 | `docs/10-official-backend-takeover-plan.md:550` | 未修复（潜伏） | 核对 Go 加密容器是否涉及 `FXXF03` |
| G0-19 | 协议/加密 | `FZJH02` iv 应回退默认 `34857d973953e44a`；填充策略与官方 `ewh@0x6808c4` 字节级不忠实 | 补齐默认 iv 与填充细节 | `docs/10-official-backend-takeover-plan.md:551-552` | 待决策 | 核对加密容器对旧会话/填充的兼容 |
| G0-20 | 协议/长连接 | `socketList` 是死配置（Lua 零调用）；真正长连接是自研 TCP `Ifclient`（9529/9530）未复刻 | 如需联机玩法需复刻 Ifclient 握手与帧 | `docs/10-official-backend-takeover-plan.md:193-198`、`docs/10-official-backend-takeover-plan.md:553` | 未修复 | 确认 PVP/聊天等是否依赖 Ifclient 长连接 |
| G0-21 | 协议/签名 | 官方请求签名 `sig=md5(按首字符排序拼接[nouce,time,SALT])`；缺 sig 被误读为「需登录」，实际回 609 请求错误 | 排序比较器只比首字节；补 `sig/time/nouce` | `docs/14-official-request-signature.md:10-56`、`docs/14-official-request-signature.md:78-88` | 参考实现 | 若 Go 校验客户端请求签名须采用同算法（首字符排序） |
| G0-22 | 协议/版本头 | `hotver` 必须发热更新 `new_ver=18432`（填 APK `2.1.02` 被拒「游戏版本过低」）；显式发 `vercode=0` 会被判版本 0 | 按客户端实际头取值，不擅自补 `vercode` | `docs/14-official-request-signature.md:70-74`、`docs/11-official-data-sync-plan.md:509` | 已记录 | 核对 `gameapi` 版本头提取与兼容 |
| G0-23 | 账号/建号 | `create_account` 对已存在 uuid 用 `userid=-1` 回 `errcode=1`（客户端弹数据异常）；`-3` 幂等；响应不含 userid，须从 `download_user_file_2` 取 | 支持 `-1`/`-3` 语义并保持幂等 | `docs/14-official-request-signature.md:92-104`、`docs/11-official-data-sync-plan.md:510` | 待决策/客户端契约 | 核对 `account` create_account 的 userid 参数与返回 |
| G0-24 | 协议/接口面 | 客户端 652 个接口中 67 个缺口（A 类 GM/运维 43 个，B 类业务 24 个） | 逐接口按客户端调用点与下发字段补全，并带回执探针 | `docs/10-official-backend-takeover-plan.md:202-247` | 部分已补（GM 后续大量接入） | `gameapi` 路由表与客户端接口名全量对账 |
| G0-25 | 协议/业务缺口 | B 类 24 个业务接口未实现或缺失：`get_dream_world`、`get_fight_times`/`join_fight`、`get_growth_info`、`get_homeland_cost`、`get_jhsanyou_list`/`vote_to_jhsanyou`、`get_sign_prize`/`get_sign_history_prize`、`get_spring_festival_list`、`remove_room`、`check_failed_history_sign`/`resetDailyRecord`、`updata_teacherBuild_flag` 及 10 个 `upload_*` 上报接口 | 阻塞玩法类必须实现；上报类可宽容应答但需对齐返回 | `docs/10-official-backend-takeover-plan.md:234-247` | 部分（文档时未修复；后续有零星补齐） | 逐项核对 `dreamworld`/`biwu`/`activity`/`festival`/`homeland`/`social`/`dailymisc`/`telemetry` 等模块路由 |
| G0-26 | 协议/更新服 | 版本/热更新接口在 `update.xiaohoutiaotiao.com`，API 主机访问为 404；官方只读接口必须带 `uuid` 头，但匿名可读不强制 sig | 区分 API host 与 update host；握手须带 `uuid` | `docs/11-official-data-sync-plan.md:420-425`、`docs/12-official-capture-log.md:15-16` | 已记录 | 核对更新域名配置与 uuid 头处理 |

---

## 三、客户端安全 / 反作弊 / 存档可信度

| 编号 | 模块 | 问题（现象 + 根因） | 官方规则 / 修复要求 | 来源 | main-reverse 状态 | Go 审查点 |
|:--|:--|:--|:--|:--|:--|:--|
| G0-27 | 安全/GM | `OnlineGameStrategy:checkGMIsOpen` 恒 `true`、`getNotOpenDebugButtonConfig` 返回 `{}`，线上渠道普通玩家可点开全部 GM 指令（GM-01/02/V-01） | 线上隐藏调试按钮并按服务端权限位判定；GM 指令服务端独立鉴权 | `docs/03-gm-backdoor.md:13-62`、`docs/04-offline-branch.md:30-31`、`docs/05-report.md:28-52` | 已加固（离线补丁 A1/A2；单机 GM 包另行显式全开） | `gm` 每条指令服务端鉴权 + 审计日志 |
| G0-28 | 安全/GM | `MainLayer` KEY_C 读取工作目录 `command.lua` 并 `loadstring` 执行任意 Lua（GM-03/V-03/E1） | 整段移除该调试后门；发行构建不保留 loadstring 文件执行 | `docs/03-gm-backdoor.md:167-205`、`docs/05-report.md:91-115`、`docs/04-offline-branch.md:53-57` | 已加固（离线补丁 E1） | 无 |
| G0-29 | 安全/入口 | `Button_test` 无条件下 `DebugLayer`；`Game:isTesting()` 依赖运行时可改域名/包名，GM 面板可达（GM-04/V-06） | 编译期常量关闭 isTesting，移除无条件入口 | `docs/03-gm-backdoor.md:105-163`、`docs/09-enable-gm-panel.md:37-70` | 已加固/单机版主动开启 | GM 入口与权限由服务端授权，不依赖客户端域名判断 |
| G0-30 | 安全/存档 | GM 改属性纯本地写并被 `DataBase` 20–40 分钟自动上传持久化（GM-05/V-02），服务端直接接收完整本地存档 | 服务端校验属性/成长/时间序列，不采信客户端权威存档 | `docs/03-gm-backdoor.md:209-272`、`docs/05-report.md:56-88` | 单机版有意允许/待决策 | `saves`/`savetransfer` 校验属性、货币、成长上限 |
| G0-31 | 安全/存档 | GM 可将存档方式切「手动」（`ROLE_DATA_SAVE_STYLE_AUTO=false`），玩家控制上传时机 | 发行构建移除该开关 | `docs/03-gm-backdoor.md:256-271` | 单机可用 | 同 G0-30 |
| G0-32 | 安全/反作弊 | `getCheatType()` 真实检测循环被整体注释，恒返回 `"3"`，作弊标注由客户端自报（GM-06/V-04/B2） | 恢复真实检测并让服务端独立校验 | `docs/02-price-analysis.md:194-208`、`docs/03-gm-backdoor.md:275-294`、`docs/05-report.md:118-133` | 已加固（B2 置空） | 不采信 `cheatType`，服务端独立校验存档 |
| G0-33 | 安全/反作弊 | `CheatingAgainstSystem` 在 `DEBUG_MODE==1` 直接 `return`，跳过篡改检测与即时上报（GM-07/V-05/A4） | 删除 DEBUG_MODE 短路 | `docs/03-gm-backdoor.md:296-321`、`docs/05-report.md:137-160` | 已加固（A4） | 无 |
| G0-34 | 安全/调试 | `GMLayer:changePort` 运行时 `string.gsub` 改写全局 `DOMAIN` 端口，可与测试域名判定联动（GM-08/V-08） | 移除 changePort 与测试端口机制 | `docs/03-gm-backdoor.md:325-355`、`docs/05-report.md:212-226` | 未处理 | 无 |
| G0-35 | 安全/上报 | `Collection` 本地队列（cheat/proxy/errmsg/isEncrypt）位于可写目录，可删除或伪造 | 队列加完整性校验，服务端独立风控 | `docs/03-gm-backdoor.md:358-390`、`docs/05-report.md:228-238` | 未修复 | 服务端独立审计/去重 |
| G0-36 | 安全/遗留 | `NetworkingPeer` WebSocket JSON-RPC 回连 `127.0.0.1:5454`，注释保留两台历史公网 VPS 地址，本地端口可被劫持 | 清理远程地址或移除模块 | `docs/03-gm-backdoor.md:393-435`、`docs/05-report.md:240-258` | 未修复（建议清理） | 无 |
| G0-37 | 经济/价格 | 折扣/免单资格 `isDiscount`/`isFreeSingle` 由客户端按本地经脉印记计算并通过 `mark` 上报（V-07/B1） | 服务端按角色存档独立重算符惠印/符灵印；客户端 mark 只作展示 | `docs/02-price-analysis.md:135-166`、`docs/05-report.md:186-209`、`docs/04-offline-branch.md:71` | 客户端补丁清 mark；服务端重算未完整实测 | `shop`/`economy` 按存档判断免单/折扣，忽略客户端 mark |
| G0-38 | 经济/价格 | `buy_goods_3` 的 `discount`、`quantity`、`client_trans_id` 均可客户端伪造/重放（P1/P4/P5） | 服务端按商品目录重算、数量库存上限、trans_id 幂等 | `docs/02-price-analysis.md:114-134`、`docs/02-price-analysis.md:210-219` | 待实测 | 核对 `shop` 重算单价、数量上限与幂等 |
| G0-39 | 经济/价格 | `buy_black_goods` 上报每件 `price`/`priceUnit` 且曾被采信（P1-3） | 黑市价用服务端目录价，币种钉死服务端默认 | `docs/02-price-analysis.md:176-179`、`docs/10-official-backend-takeover-plan.md:548` | 已修复 | 核对 `mapshop`/`shop` 黑市价格与币种 |
| G0-40 | 经济/价格 | `remove_yuanbao/<num>`、`test_wish/<num>` 金额走 URL 路径，客户端可控（P6） | 服务端按业务重算金额 | `docs/02-price-analysis.md:170-174` | 待实测 | 核对相关接口不直接采信 URL 金额 |
| G0-41 | 存档 | `upload_user_file_3` 以客户端本地存档为权威，`cheatType` 自报，服务端无一致性校验（P7） | 服务端校验属性上限、成长曲线与时间序列 | `docs/02-price-analysis.md:180-208`、`docs/05-report.md:79-81` | 待实测 | `saves`/`savetransfer` 服务端校验 |
| G0-42 | 权限/渠道 | 线上渠道 `isOpenShiMing`/`isOpenPay` 恒 `true`，测试渠道恒 `false`（与直觉相反） | 按真实渠道配置核对开放策略 | `docs/04-offline-branch.md:30-38` | 已记录 | 核对实名/支付开关在 Go 侧的策略配置 |

---

## 四、商城 / 内容 / 支付 / 商品

| 编号 | 模块 | 问题（现象 + 根因） | 官方规则 / 修复要求 | 来源 | main-reverse 状态 | Go 审查点 |
|:--|:--|:--|:--|:--|:--|:--|
| G0-43 | 商城 | 官方四页签件数与自造不一致：限时 59→18、商城 44/43→11、神功 64→4；`storeItem.shangchengwupin` 是价目表不是货架清单；关卡存在两套价格 | 以官方 `get_store_list_4` 抓取结果为准：限时 18/商城 11/关卡 6/神功 4 | `docs/11-official-data-sync-plan.md:516-526`、`docs/12-official-capture-log.md:88-104` | 已修复（官方抓取） | `shop` 读取内容层官方 store 数据，禁止按客户端价目表推货架 |
| G0-44 | 活动/礼包 | 限时礼包内容物 `get_limit_package` 客户端完全缺失，点开为空 | 抓取官方 16 个 `libao1441..1456` 内容并下发 | `docs/12-official-capture-log.md:119`、`docs/12-official-capture-log.md:136-143` | 已修复 | `festival`/`shop` 礼包详情与发放 |
| G0-45 | 商城/特权 | `itype==1` 特权商品购买后不塞背包，靠 `checkGoodsValid({itemId})` 查 `number>0`；服务端不记到期则增益永不生效 | 服务端在 `buffs.json`/`privilege.json` 记到期时间 | `docs/12-official-capture-log.md:124-134` | 已修复 | `shop`/`payments` 购买后写 buff/特权到期并参与校验 |
| G0-46 | 商城/特权 | 八方游侠（游字令+10%、经验潜能+25% 每日上限 2500、14 天）、掌门令（30 天师门声望+10%）、包月分身符（30 天三线并行）等真实效果需按官方 `dsc1` 实现 | 对照官方抓取 `get_goods_2/<id>` 的 `dsc1` | `docs/12-official-capture-log.md:124-130` | 待核对 | `economy`/`players` 核对 `yuhuiling`/`zhangmenling` 等 buff 效果与上限 |
| G0-47 | 邮件 | `new_currencys` 附件客户端只 `PopText` 不加钱；`title_items` 为称号特权类；服务端必须真发货币 | 六类附件按官方语义发放 | `docs/12-official-capture-log.md:169-175` | 已修复（`_grant_currencies`） | `mailbox` 六类附件发放与已领状态 |
| G0-48 | 支付 | `check_pay_sign` 后原生支付页调 `/api/service_android/get_game_product_info`，官方也回「商品不存在」；原生页失败仅优雅报错 | 私服可在 `check_pay_sign` 当场开通（名士/雅士+30天、元宝包+元宝），且保持订单幂等 | `docs/12-official-capture-log.md:177-186` | 已修复（短路） | `payments` 核对下单、开通、重复回调幂等 |
| G0-49 | 支付/回归 | 自测 6 条既有失败含支付相关 404×4 | 核对客户端调用点补齐路由 | `docs/16-fixes-2026-10-23.md:7`、`docs/18-apk-audit-2026-10-24.md:142`、`docs/20-three-issues-2026-10-24.md:189` | 未修复 | 核对 `payments` 4 个路由（尤其是客户端实际调用名） |
| G0-50 | 支付/回归 | `update_order_state` 返回 404 | 按客户端调用点实现订单状态对账 | `docs/16-fixes-2026-10-23.md:7`、`docs/18-apk-audit-2026-10-24.md:142` | 未修复 | `payments` 实现 `update_order_state` |
| G0-51 | 传承/回归 | 自测「传承 35 章门槛」失败 | 按官方继承章节门槛核对 | `docs/16-fixes-2026-10-23.md:7`、`docs/18-apk-audit-2026-10-24.md:142`、`docs/20-three-issues-2026-10-24.md:189` | 未修复/待决策 | `inheritskin` 章节门槛条件 |
| G0-52 | 内容/数据 | 商城/活动早期用客户端表与无来源 `boot_templates`（`activities.py` 自述从客户端表抽），非官方实时数据 | 内容层以官方接口抓取为准，客户端表仅作结构契约/兜底 | `docs/11-official-data-sync-plan.md:55-67`、`docs/11-official-data-sync-plan.md:404-412` | 已修复（内容层+官方抓取） | `activity`/`festival`/`shop` 数据带来源、抓取时间与过期校验 |
| G0-53 | 特权/读取 | 名士/雅士 6 处读取点缺一即「买了不生效」；`_shst2` 仅在 else 分支 import 导致 `NameError` 被吞回默认；`account_id` 只认 dict，`HTTPMessage` 头和 `Uuid` 大小写导致落 default，特权恒 0 | 登录/商城/名士/挂机/藏经阁/名士之约全部读统一 `privilege.json` | `docs/11-official-data-sync-plan.md:287-311`、`docs/11-official-data-sync-plan.md:546-554` | 已修复 | 核对 `shop` 特权与登录下发 `yueka`/`yashi`/`yashiWelfarePoint`/到期时间 |
| G0-54 | 商城/商品 | 神兵加工/改名/快速结束挑战/江湖狂欢 4 个 id 只存在于客户端，服务端 `get_goods_2` 不认识→「获得商品数据出错」，且客户端无本地兜底 | 注册 `SERVICE_GOODS` 虚拟商品（`itype=13`）并在客户端入口短路；价格：加工按客户端文案 50 元宝，其余 50 为推断待确认 | `docs/21-shenbing-merchant-2026-10-24.md:7-80` | 已修复（价格待决策） | `shop` 的 `SERVICE_GOODS` 四件与价格来源标注 |
| G0-55 | 商城/商品 | 神兵重铸付费商品 `shenbingchongzhu1..21` 服务端不认识→「神兵重铸失败！数据出错」 | 注册 `REMAKE_GOODS`，价 `min(N×200+800,5000)` 元宝，虚拟商品不进背包 | `docs/23-merchant-identity-2026-10-24.md:257-261` | 已修复（价格为面板公式推断） | `shop`/`shenbing` 重铸商品与价格 |
| G0-56 | 商城/商品 | 拜访商人 `bf*` 元宝商品 `get_goods_2` 不认识→「获得商品数据出错」 | 注册 `visit_goods` 50 件；只扣元宝，奖励由客户端本地发放（与限时礼包同形态） | `docs/23-merchant-identity-2026-10-24.md:214-225` | 已修复 | `shop` 拜访商品注册、扣费与奖励约定 |
| G0-57 | 商城/经济 | 拜访商人碎银购买纯客户端本地扣减，重登后钱包「只增不减」对账会把碎银退回 | 需明确是否允许真扣费，避免只增对账把客户端消费冲回 | `docs/23-merchant-identity-2026-10-24.md:223-224` | 待决策 | `wallet` 对账规则与拜访碎银扣减的交互 |
| G0-58 | 商城/限购 | 新手礼包/实名礼包 0 价且无幂等，可无限购买 | 服务端 `gift_once` 记账 + 货架 `limitCount=1` | `docs/16-fixes-2026-10-23.md:49` | 已修复 | `shop` 0 价商品限购与购买幂等 |
| G0-59 | 商城/扩容 | `bagUpgrade`/`wareHouseUpgrade` 只到 180 格，500 格缺失；仓库反查直接 `error()` | 补 1031–1094 档（185–500 格，5M 碎银/档），仓库反查容错 | `docs/16-fixes-2026-10-23.md:41`、`docs/16-fixes-2026-10-23.md:38` | 已修复 | `economy`/`shop` 扩容档位表与计价 |
| G0-60 | 商城/扩展 | 隐居地缺五类货架：毒药 45 / 家具 462 / 毒药材料 59 / 锻造 21 / 淬炼 22 | 用官方表生成 `huashanCatalog` 货架并两端一致 | `docs/16-fixes-2026-10-23.md:50` | 已修复 | `contentfill`/`mapshop` 隐居地货架数据来自官方表 |
| G0-61 | 商城/扩展 | 铁匠程缺百炼寒髓 + 4 种燃料（temperatureItems 中 temperature>0 全部四种），21→26 件 | 补 `FORGE_EXTRA_IDS`：duanzaocailiao6 + duanzaoranliao1-4 | `docs/23-merchant-identity-2026-10-24.md:246-249` | 已修复 | `mapshop` 隐居地铁匠货架 |
| G0-62 | 商城/扩展 | 干将/莫邪 `canSale=1` 但无 `saleList`→空货架 | 干将=锻造材料+燃料 26 件，莫邪=淬炼材料 22 件，保留神兵重铸交互 | `docs/23-merchant-identity-2026-10-24.md:262-271` | 已修复 | `mapshop` fb18 店主语与货架 |

---

## 五、商人 / 货架 / 扣费

| 编号 | 模块 | 问题（现象 + 根因） | 官方规则 / 修复要求 | 来源 | main-reverse 状态 | Go 审查点 |
|:--|:--|:--|:--|:--|:--|:--|
| G0-63 | 商人 | `content_fill._npc_rows` 对所有 NPC 哈希抽签，覆盖官方 `saleList`，商人货不对 | 有 `saleList` 必须按原样下发 | `docs/16-fixes-2026-10-23.md:36` | 已修复 | `mapshop`/`contentfill` `saleList` 优先级 |
| G0-64 | 商人 | `saleList` 分支币种硬写碎银 `MONEY`，绕过 `displaycurrency[0]`（存在 `bmartial`/`canyechoice`/`amartial`/`jiaozi` 等 10 种） | 币种跟随 `_npc_unit`/`displaycurrency[0]` | `docs/21-shenbing-merchant-2026-10-24.md:136-152` | 已修复 | 核对 `mapshop`/`contentfill` 商人币种字段 |
| G0-65 | 商人 | `_npc_name_of` 路径重复拼 `script` 目录导致永远空串，`_NPC_KIND_HINTS` 从未生效 | 修正路径为 `RES/map/mapRole` 并返回该 baseId 全部名字 | `docs/23-merchant-identity-2026-10-24.md:31-36` | 已修复 | 核对 NPC 名字解析路径与多地图重名 |
| G0-66 | 商人 | 无货单商人全表随机抽签（新式 `isnew=1` 135 位、旧式 `isnew=0` 除老农外、门派 `22*cynpc`、城市家具商）；家具不在随机池→家具商人永不卖家具 | 按身份收敛抽签池，筛选为空回落全池；城市家具商/门派商人用双重白名单确定性货架 | `docs/11-official-data-sync-plan.md:678-692`、`docs/21-shenbing-merchant-2026-10-24.md:154-171`、`docs/23-merchant-identity-2026-10-24.md:12-26`、`docs/23-merchant-identity-2026-10-24.md:36-39` | 已修复（身份收敛 + identity shelf） | `mapshop`/`contentfill` 货架算法与白名单 |
| G0-67 | 商人/经济 | 银票为家园真货币但无消费口；城市家具商应卖家园家具；新式商人货架未按身份区分 | 12 位城市家具商 24 件家具@银票（官方 `buyPrice`）；门派商人本派四档残页@武学心得；其余名额从残页池补 | `docs/23-merchant-identity-2026-10-24.md:1-5`、`docs/23-merchant-identity-2026-10-24.md:27-29`、`docs/23-merchant-identity-2026-10-24.md:43-52` | 已修复（v2） | `mapshop` 家具/残页货架、币种与银票消费口 |
| G0-68 | 商人/客户端 | v1 一次下发 463 件家具（248KB），客户端 `initOneItem` 渲染崩溃、购买变开始任务；且行内带 `is_buy/is_buy_time` 客户端不认识的字段 | 单次货架商品数克制（≤24），行字段严格对齐现网工作分支，白名单双重校验，异常回落旧行为 | `docs/23-merchant-identity-2026-10-24.md:59-76` | 已回滚重做（v2） | 货架响应条数上限与字段集对齐客户端契约 |
| G0-69 | 商人/经济 | `buy_npc_goods`（真正归属 `map_shop`）服务端从不扣费，只回 `remove_point` 让客户端扣显示数，重开面板余额回满 | 服务端按货架行 price/unit 真扣 `add_currency`，余额不足明确拒绝；`cost=0` 兜底行保持旧行为 | `docs/23-merchant-identity-2026-10-24.md:27-29`、`docs/23-merchant-identity-2026-10-24.md:37-39`、`docs/23-merchant-identity-2026-10-24.md:55-57` | 已修复 | 核对 `mapshop` `buy_npc_goods` 服务端扣费与幂等 |
| G0-70 | 商人/家园 | 同一商人两套货架：客户端读 `content_fill`，`map_shop._npc_seller_list` 自造且 `price=0`→`buy_npc_goods` 查价不到、`remove_point` 恒 0 | 统一委托 `content_fill._npc_rows`（同货、同价、同币种） | `docs/11-official-data-sync-plan.md:710-718` | 已修复 | `mapshop`/`contentfill` 单一货架数据源 |
| G0-71 | 商人 | 无货单商人货架算法在官方服务端 DB，客户端资源无法 100% 还原（`goodsshelf` 与 `goodsSearch` 两套体系零交集） | 有 `saleList` 原样照搬；其余身份收敛；每行标 `priceSrc`，拿到官方截图后固化为白名单 | `docs/21-shenbing-merchant-2026-10-24.md:167-172`、`docs/11-official-data-sync-plan.md:690-692` | 限制/待决策 | 核对 Go 货架派生逻辑并标注 derived/官方 |
| G0-72 | 商人 | 商人货架价格用 `10 + hash % 990` 纯散列，不优先官方 `storeItem.buyPrice` | 优先官方 `buyPrice`，无官方价才退回推算并在行内标 `priceSrc: official/derived` | `docs/11-official-data-sync-plan.md:678-692` | 已修复 | `contentfill` 定价优先官方价并标注 `priceSrc` |

---

## 六、家园 / 地契 / 门联 / 地税

| 编号 | 模块 | 问题（现象 + 根因） | 官方规则 / 修复要求 | 来源 | main-reverse 状态 | Go 审查点 |
|:--|:--|:--|:--|:--|:--|:--|
| G0-73 | 家园/家具 | 首进家自动铺书桌/挂画，`_ROOM_FALLBACK` 自造 3 类房，覆盖官方 `neizhiitem` | 只铺官方 `neizhiitem`，删填充与兜底表，幂等 `_ensure_builtin` | `docs/16-fixes-2026-10-23.md:32` | 已修复 | `homeland` 家具模板与初始化幂等 |
| G0-74 | 家园/老农 | `HomelandRoleTemplate` 老农分支在忠诚度 0 级（新雇）不命中任何分支→`baseId=nil`→拼路径报错；服务端老农分支仅固定货架 | 任何等级回落 `laonong001..003`；服务端「家园物品表有货即发」 | `docs/16-fixes-2026-10-23.md:64-66`、`docs/16-fixes-2026-10-23.md:48` | 已修复 | `homeland` 老农货架与种子商品 |
| G0-75 | 家园/客户端 | 碎银购买回调（`MapBagLayer:buyMoneyItem`）没有 `return`，`BaseHttp` 把回调返回值当 `notNeedRetry`→成功响应被当失败弹「网络错误, 请重试」并锁界面（物品已入包） | 回调成功/业务失败都 `return true`，真网络失败 `return false`；隐居地购买与断线补投同样补齐 | `docs/16-fixes-2026-10-23.md:86-91` | 已修复 | 无（客户端）；核对服务端返回 JSON 结构满足回调 |
| G0-76 | 家园/经济 | 饰品材料 `spcl` 两本账未同步；老农链断导致种子买不到 | `spcl` 统一进钱包；`del_buy_npc_time` 老农分支发货 | `docs/16-fixes-2026-10-23.md:48` | 已修复 | `wallet` 纳入 `spcl`，核对老农发货 |
| G0-77 | 家园/管家 | `fq.mid` 为数字、`usermap.mid` 为字符串，Lua `2=="2"` 为 false→管家对话说「阁下是谁」 | 服务端回数字 + 客户端按字符串比较 | `docs/16-fixes-2026-10-23.md:45` | 已修复 | `homeland` 仆人/管家读取 `mid` 的类型一致 |
| G0-78 | 家园/流程 | 家园前置任务完成却不激活死锁：服务端只看 `_jy_flag>=2` 才下发 `switchs=1`，客户端仅 `switchs==1` 才写 2，`HomelandModule` 成功从不回写；`HomelandUtil:sysIsOpen` 还有第二道闸 | `get_home_switch` 成功即写 `jy_open_state.json`，登录 `_jy_done` 或 `_jy_open`；客户端 `jiayuantch` 回写标记 2 | `docs/19-five-issues-2026-10-24.md:116-167` | 已修复 | 核对 `homeland` 开启记账与登录 `jiayuantch`/`switchs`/`reset` |
| G0-79 | 家园/房契 | 购房列表写死 3 个房型而非官方 `familylist["房契模板"]` 152 种 | 读官方房契模板（名称/价格/描述/roomnum） | `docs/11-official-data-sync-plan.md:675` | 已修复 | `homeland` 房契模板来自官方 assets |
| G0-80 | 家园/购房 | 二次购房只写 `homeland.json` 未写 `homeland_state.json`，导致仍回旧房契、新 mid 无雇员像管家消失 | 购房同时写 `homeland_state.json` 并保留 `employees` | `docs/11-official-data-sync-plan.md:700-708` | 已修复 | `homeland` `buy_homeland` 状态落盘与雇员保留 |
| G0-81 | 家园/搬家 | `move_home_land` 只认 `owned` 列表；客户端按背包 `dq_<dpId>` 判可搬，但 `owned` 只在领地契时写入且搬走会删→点得动但服务端回「您还没有这块地的地契」 | 所有权判定同时接受背包地契物品 | `docs/21-shenbing-merchant-2026-10-24.md:84-114` | 已修复 | `homeland` `move_home_land` 双证据判定 |
| G0-82 | 家园/搬家 | `move_home_land` 只写地皮账，不落存档 `Homeland.fq.dpId/location`，也不清背包地契，中途退游等于没搬 | 搬入成功服务端直接落盘 `fq` 并精确清零地契 | `docs/23-merchant-identity-2026-10-24.md:251-255` | 已修复 | `homeland` 搬家落盘存档与地契清理 |
| G0-83 | 家园/搬家 | `get_user_map` 的 `dp_id=_pick_dp(fq_id)` 用房契模板默认地皮，搬家后 `usermap.dpId` 恒旧地，出门仍回旧城街道（「地契变更无效」真凶） | 优先读 `homeland_land_state.on_land.dpId`，再回退房契默认 | `docs/23-merchant-identity-2026-10-24.md:332-359` | 已修复 | `homeland`/`worldmap` `get_user_map` 真实所住地 |
| G0-84 | 家园/搬家 | `get_common_fuben` 宅院登记用房契模板默认地皮，搬新地后新地皮不显示新家、出门回不去 | 同样读 `on_land.dpId` 并带 `mid`/`uid` | `docs/23-merchant-identity-2026-10-24.md:363-389` | 已修复 | `worldmap`/`challengemap` `get_common_fuben` 宅院登记 |
| G0-85 | 家园/大门 | 改造大门/对联 `point=min(point,remain)`，银票不足时扣光余额仍成功；且信客户端 `point`（可 0 价） | 按表价（`大门信息.doorcost`/`对联.cost`）服务端扣费，不足明确拒绝 | `docs/23-merchant-identity-2026-10-24.md:113-116` | 已修复 | `homeland` `upload_map_extra` 服务端表价结算 |
| G0-86 | 家园/大门 | `upload_map_extra` 的 `map_extra` 无下发通道，`get_user_map` 不认识它，重登后大门/对联丢失 | 注入 `usermap.extra` 供 `UserMap:initUserMap` 读取 | `docs/23-merchant-identity-2026-10-24.md:117-120` | 已修复 | `homeland`/`worldmap` `map_extra` 下发 |
| G0-87 | 家园/大门 | 门家具 `door001`（`itype=12`，只能放 `tsfangjian004` 大门房）从不下发，房契自带大门房的房子没有门可点 | `map_furniture` 下发前为每个 `tsfangjian004` 房幂等补一扇门（`iType='门'`） | `docs/23-merchant-identity-2026-10-24.md:172-178` | 已修复 | `homeland` 房间家具补齐 `door001` |
| G0-88 | 家园/大门 | `build_user_map` 房间行从未带 `mid`；客户端 `templateByCustom["门"]` 判 `room.mid != fq.mid`→禁用改造按钮并提示「大门拦住了你」 | 每个 maproom 行盖 `mid` 与房契一致 | `docs/23-merchant-identity-2026-10-24.md:180-183` | 已修复 | `worldmap` room 行 `mid` 字段 |
| G0-89 | 家园/地契 | `bidding_land` 被压价分支给从未中标者 `setdefault bid_state=1`，`get_bidding_land` 认 `bid_state in (1,2)`→可零成本领地契 | 被压价只回显最高价，不落任何记录 | `docs/23-merchant-identity-2026-10-24.md:122-125` | 已修复 | `homeland` `bidding_land` 状态机与领契校验 |
| G0-90 | 家园/地税 | `_push_default_affairs` 用 `_dp.get(_dp_id)` 而行号不是 dpId→永远查空，恒回落第一条 150/天（25/天街道也被按 150 扣）；已有事务 `pay_base` 不随地块更新 | 按 dpId 扫行；已有事务 `pay_base` 跟随所住地块更新 | `docs/23-merchant-identity-2026-10-24.md:140-144` | 已修复 | `homeland` 地税事务按 dpId 计算 |
| G0-91 | 家园/地税 | 缴税币种写死 `pay_unit='yuanbao'`，玩家元宝普遍为 0→缴税必败、15 天后地被收回；应统一银票 | 缴税改银票（与竞价/储物箱/大门/对联一致）；客户端两处文案仍写「元宝」为遗留 | `docs/23-merchant-identity-2026-10-24.md:145-148` | 已修复（文案遗留） | `homeland` 地税币种与提示文案 |
| G0-92 | 家园/竞拍 | 领契/退票窗口复用 `BID_WINDOW=60s`，开奖后 `surplusTime` 仅 60 秒，客户端显示 0 小时 1 分钟随即归零 | 新增 `CLAIM_WINDOW=3 天` 对齐地契 3 天寿命，赢家/输家都用 | `docs/23-merchant-identity-2026-10-24.md:149-152` | 已修复 | `homeland` 竞拍开奖/领契窗口 |
| G0-93 | 家园/配置 | 老板要求地税与仆役工资改「展示制」：照常显示金额但不实际扣费，关闭 15 天欠税收地（`TAX_RECLAIM_ENABLED=False`） | 与官方扣费行为不同，属项目扩展决策；需明确保留/区分 | `docs/23-merchant-identity-2026-10-24.md:198-212` | 项目决策/扩展 | 确认 Go 是否采用同策略，若否则按官方真扣；扩展需标注 |
| G0-94 | 家园/GM | `test_homeland` 无 `type=5` 时回对象导致 `ipairs` 0 条，GM「查看所有仆人」为空 | 返回数组 | `docs/16-fixes-2026-10-23.md:46` | 已修复 | `gm`/`homeland` 仆人列表响应必须为数组 |
| G0-95 | 家园/身世 | 身世任务完成不显示结束且任务复活可反复领奖：`_shenshi_reward` 写在未接管端点（`ENDPOINTS` 已归属 `homeland_land`），生效端点不推进状态；客户端从不写 3；`repairData` 见 status=2 无 `ssTask` 重建任务 | `homeland_land.get_shenshi_reward` 写 `shenshi_status=3` 并按 type 记 `pay_half`/`free_pay_days`/`mobanSkill`；objId 不符单人兜底 | `docs/20-three-issues-2026-10-24.md:7-65` | 已修复 | `homeland` `get_shenshi_reward` 状态推进与奖励幂等 |
| G0-96 | 家园/扩展 | 隐居地单房 ≤4 NPC，缺东/西院与三位分卷师傅；602 门图鉴需按门派拆分 | 扩为隐居地/东院/西院三房（4+4+3 NPC），图鉴 204/179/224 分给三位师傅 | `docs/16-fixes-2026-10-23.md:74-77` | 扩展/已实现 | 核对 Go 扩展配置与官方基线分离并标注 |
| G0-97 | 家园/GM | 仆人特质只读，缺 `gm_set_person_trait` 与仆人菜单编辑入口 | 增加三槽特质修改 | `docs/16-fixes-2026-10-23.md:47` | 已补 | `gm`/`homeland` 仆人特质修改 |

---

## 七、隐居地（华山村）/ 请教 / 货架

| 编号 | 模块 | 问题（现象 + 根因） | 官方规则 / 修复要求 | 来源 | main-reverse 状态 | Go 审查点 |
|:--|:--|:--|:--|:--|:--|:--|
| G0-98 | 隐居地/热更新 | 11 件货品只存在热更新层，2.1.02 基线缺→`Npc:initNpc` assert 中断 fb05，表现为「华山村点击无效，其他副本正常」 | 内置官方 18464 热更新层（`mask` 5、`appearance` 1、`equipment` 5） | `docs/15-official-embedded-apk-build.md:61-71` | 已修复 | 内容资产快照需合并官方热更新层，避免 `initNpc` 缺物品 |
| G0-99 | 隐居地/语法 | `mapRole/fb05.lua` 新增两名商人条目 `["words"]=[[...]]` 后缺逗号，`require` 报 `'}' expected near '['`，`Map:initMapById` 中断导致华山村点击无反应 | 修正语法并加 `luaparser` 构建门禁 | `docs/15-official-embedded-apk-build.md:102-103` | 已修复 | 内容生成/导入需语法校验 |
| G0-100 | 隐居地/师傅 | 公共师傅 `initHuashanPublicTeacher` 用 `tonumber(npc.lv) or 1`，数据未写 `lv` 时全员 1 级 | 改为 `tonumber(npc.teacherSkillLv) or 1000`，需要调低写 `teacherSkillLv` | `docs/15-official-embedded-apk-build.md:104` | 已修复 | `social` 师傅技能等级初始化 |
| G0-101 | 隐居地/请教 | 公共师傅把 774 门全列出来，无范围限制 | `Npc.lua` 加 `teacherSkillScope`（`tujian`/`basic`/`families`） | `docs/16-fixes-2026-10-23.md:35` | 已修复 | 核对请教 NPC 可教技能范围过滤 |
| G0-102 | 隐居地/请教 | 请教白名单误读不存在的 `familyId`，真实字段是 `familyList`（中文门派名），导致沈怀素一门可教 | 改读 `familyList`，并新增 `teacherSkillFamilies`（`;` 分隔）过滤 | `docs/16-fixes-2026-10-23.md:67-68` | 已修复 | 核对门派过滤字段与数据类型 |
| G0-103 | 隐居地/请教 | 原版软门槛 `qingjiaojuexuedengjixianzhi=100`（部分武功只到 100 级）与逐级 `canLevelUp` 卡死大量武功 | 公共师傅跳过这两道，只受角色等级/突破上限/潜能约束；门派师傅保持原版 | `docs/16-fixes-2026-10-23.md:69-72` | 已修复 | `social` 请教升级校验区分公共/门派师傅 |
| G0-104 | 隐居地/请教 | `isPublicTeacher` 只在直接字段或 `getAttr` 单路径判断，`consultTeacher` 指回原师傅 role 时取不到标记→公共师傅按门派师傅走软门槛，提示「无法通过请教提升」「这怎么敢当」 | 多路径兜底：直接字段→`getAttr`→`consultTeacher` 两级；入口守卫同样兼顾 | `docs/19-five-issues-2026-10-24.md:196-215` | 已修复 | 核对公共师傅标记判定与请教入口守卫 |
| G0-105 | 隐居地/请教 | 面板不可请教时按钮凭空消失，无原因提示 | 返回明确原因（潜能不足/等级不足/需要突破） | `docs/16-fixes-2026-10-23.md:73` | 已修复（UX） | 请教接口回明确 `errmsg` |
| G0-106 | 隐居地/背包 | `addHuashanBagSnapshot` 只按 `huashanItemGoesToBag` 判断，书籍/饰品同时进文学箱/装饰箱与普通背包，关面板 `connectToUserData()` 重复写回 `role.items` | 快照只收 `huashanContainer(itemData)=="bag"` 的物品 | `docs/15-official-embedded-apk-build.md:97` | 已修复 | 核对背包容器归类与重复入库防护 |
| G0-107 | 隐居地/批量 | 批量购买按钮不显示/未走服务端结算真根因：#20 把隐居地货架从 `npc.items` 搬进 `blackMarket`（每件 count=1、无 price），`setRoles` 定价循环遍历空 `items`；round11 只改门槛且 count=999 未落盘 | 货架合并后对隐居地七位补平价碎银、`is_buy_time`、`count=999`（潘素心除外）并标 `isHuashanVillageSeller` | `docs/23-merchant-identity-2026-10-24.md:239-244`、`docs/23-merchant-identity-2026-10-24.md:393-428` | 已修复 | `mapshop` 隐居地货架行字段、批量上限（单笔 ≤99）与结算路由 |
| G0-108 | 隐居地/批量 | 批量 count=999 但潘素心（npc05_38）面具为单件收藏品需排除 | 潘素心保持 count=1 | `docs/23-merchant-identity-2026-10-24.md:410-419` | 已实现 | 核对收藏品不参与批量购买 |
| G0-109 | 隐居地/批量 | 干将/莫邪未纳入服务端结算货架与客户端批量入口；干将读 fb05、莫邪没有店主语映射 | 服务端 `map_shop` 纳入 `fb18sbnpc_1/2` 并按店主读 `fb18.lua`；客户端加 `HUASHAN_VILLAGE_SELLERS` | `docs/23-merchant-identity-2026-10-24.md:432-449` | 已修复 | `mapshop`/客户端货架源映射与批量结算 |

---

## 八、角色 / 背包 / 练功 / 武学 / 心神

| 编号 | 模块 | 问题（现象 + 根因） | 官方规则 / 修复要求 | 来源 | main-reverse 状态 | Go 审查点 |
|:--|:--|:--|:--|:--|:--|:--|
| G0-110 | 背包/升级 | 背包升级 90→35 还倒扣钱：服务端 `_ep_upgrade_user_bag` 只信 state `bagLevel` 默认 1000，与存档 `weight` 漂移；请求 999 时 `node is None` 先于 `level<=cur_level` 误报「已达最高等级」 | 真实档位以存档格数 `weight`/`baseCkLimit` 反查；升级只收 `cur+1`；修正判断顺序 | `docs/16-fixes-2026-10-23.md:38`、`docs/19-five-issues-2026-10-24.md:73-112` | 已修复 | `economy` 背包升级档位反查与防降级 |
| G0-111 | 背包/客户端 | 客户端本地预检 `checkCanUpgrade()` 读 `role:getAttr("money")` 默认 0，而服务端扣钱包 `wallet.json`；钱包有 500 万仍弹「升级所需货币不足」且请求未发出 | 客户端预检改一律 `return true`，由服务端按钱包判定并回明确文案 | `docs/21-shenbing-merchant-2026-10-24.md:194-219` | 已修复 | 无（服务端按钱包判定并回「碎银不足…」） |
| G0-112 | 经济/钱包 | GM 面板加钱写客户端存档不进钱包；`save_download --role ours` 主路径不调 `project_wallet`；钱包迁移源 `homeland_state.currency` 在设备上缺失→界面 999 万但扣费余额 0 | 存档与钱包「只增不减」对账；主下发路径补 `project_wallet`；GM 加钱即时 `test_currency set` 推钱包 | `docs/22-gm-money-wallet-reconcile-2026-10-24.md:9-51` | 已修复 | `wallet`/`saves`/`roledata` 核对存档与钱包对账、投影与幂等 |
| G0-113 | 登录/背包 | 登录不下发 `bag_level`/`warehouse_level`，重登后显示错误 | 按 `weight`/`baseCkLimit` 反查并下发 | `docs/16-fixes-2026-10-23.md:38`、`docs/20-three-issues-2026-10-24.md:96` | 已修复 | 核对登录响应 `bag_level`/`warehouse_level` |
| G0-114 | 皮肤 | 皮肤「使用中」标记不移动：`usedUiId` 写死 `uijiemian1`，读写玩家键不一致 | 登录读真账，与使用接口同源 | `docs/16-fixes-2026-10-23.md:52` | 已修复 | `roledata`/`players` 皮肤使用状态 |
| G0-115 | 练功 | 打坐/读书/修行加速无效：服务端与 UI 按 3600s/点，UI 却写 5 分钟（12 倍差） | 改 300s/点并同步 `SpeedUpGuaJiPresenter`；`fist_liangong` 挂机奖励按 `hangupStart` 缩放封顶；`save_upload` 钳制 `打坐时间`/`read_book.startTime` | `docs/16-fixes-2026-10-23.md:31` | 已修复 | `fist`/`saves` 核对打坐读书速率换算与存档时间钳制 |
| G0-116 | 练功/传承 | 传承「打坐读书加速倍率」未接入；`Role:getPracticeSpeedRate()` 默认 100，应作用于打坐 `neiLiRevSpeed` 与读书 EXP + 读书识字/锻造/毒术/振槁玄经四路经验（精力消耗不变）；注意 `neiliMax` 与 `neiLiLimit` 区分 | 接入倍率并区分最大内力与内力上限 | `docs/16-fixes-2026-10-23.md:78-80` | 已实现（扩展） | `inheritskin`/`fist` 核对倍率来源与上限语义 |
| G0-117 | 练功/客户端 | 打坐/读书数值不即时：属性面板 `self:daZuo()` 被官方注释、`ReadBook` 1 秒刷新且显示上次结算值 | 面板刷新前先结算，`neili/neiliMax` 进监控池；读书先 `role:read()`，刷新 1s→0.25s | `docs/16-fixes-2026-10-23.md:92-96` | 已修复 | 无 |
| G0-118 | 存档 | `_clamp_save_times` 只处理数字时间戳，字符串时间戳未钳制 | 兼容字符串时间戳 | `docs/16-fixes-2026-10-23.md:97` | 已修复 | `saves` 时间钳制兼容数字与字符串 |
| G0-119 | 武学 | 主动招式领悟假成功：6 个 `insight` 接口零实现；特性领悟不扣见解 | 按 `activeZhaoMeditateLevel/Canye/Const` 真表结算并扣 `characterPoint`，回溯回写 `techLv` | `docs/16-fixes-2026-10-23.md:34` | 已修复 | `selfskill` 领悟接口与扣费结算 |
| G0-120 | 武学/GM | GM 武学满级写终值：用 `setSkillExp` 不触发毒药解锁 | 改 `__addSkillExpUnchecked` 加经验到 1000，末尾 `PoisonFormula:init()` | `docs/16-fixes-2026-10-23.md:37` | 已修复 | `gm`/`fist` 技能升级与解锁副作用 |
| G0-121 | 传承 | 传承请教整屏重复：本地 `parentSkills` 与服务端列表直接拼接 | `InheritConsultLayer:getRenderList` 按 id 去重 | `docs/16-fixes-2026-10-23.md:39` | 已修复 | `inheritskin` 请教列表去重 |
| G0-122 | 心神 | 心神上限升不动：stage2 起需 130+ 精力而 `jingMax` 只有 100 | 客户端/服务端统一 `min(deplete, jingMax)` | `docs/16-fixes-2026-10-23.md:42` | 已修复 | `fist` 心神升级消耗公式 |
| G0-123 | 心神 | 提升心神上限报「消耗的资源不足」：`_role_attr` 只读不存在的 `roles/full.json`→jing=0；且账号映射指向旧档（旧档 jing=101） | `fist_liangong._read_role_save()` 按 `roles/full.json`→最新 `saves/*.json`→账号映射兜底，最新档优先 | `docs/11-official-data-sync-plan.md:606-620` | 已修复 | `fist` 读取角色存档的优先级与字段 |
| G0-124 | GM/经脉 | 经脉冲穴只能全选第 3 属性 | 客户端 `MeridianDebugLayer` 增加自选 1/2/3、单脉/全脉 | `docs/16-fixes-2026-10-23.md:44` | 已修复（客户端） | 无 |
| G0-125 | GM/心神 | GM 心神上限一键入口缺失（`gm_xinshen_max`，逐级升到顶） | 补 `fz_api/gm_ops.py` 的 `gm_xinshen_max` | `docs/16-fixes-2026-10-23.md:56` | 已补 | `gm` 心神上限指令服务端实现 |

---

## 九、神兵 / 榜单 / 师门 / 任务 / GM

| 编号 | 模块 | 问题（现象 + 根因） | 官方规则 / 修复要求 | 来源 | main-reverse 状态 | Go 审查点 |
|:--|:--|:--|:--|:--|:--|:--|
| G0-126 | 神兵/升级 | 神兵总数量/携带上限提升不了，提示「仓库已达最高等级」：type 3/5 复用 `upgrade_user_bag` 却落进背包表 1000..1094 | type=3 用 `godweaponCarry` 1..6（元宝，写 `bagShenBingNumLimit`）；type=5 用 `godweaponhold` 1..11（元宝，写 `shenBingNumLimit`） | `docs/20-three-issues-2026-10-24.md:69-91` | 已修复 | `economy`/`shenbing` `_UPGRADE_KINDS` 四类档位与计价 |
| G0-127 | 神兵/登录 | 神兵上限写出状态键写死 `warehouseLevel` 写坏仓库面板；登录从不下发 `arsenal_level`/`weaponhold_level`（语义不同：把数 vs 档位） | 独立 state 键；登录分别下发把数与反查档位 | `docs/20-three-issues-2026-10-24.md:93-107` | 已修复 | 核对登录响应与 state 键不复用 |
| G0-128 | 神兵/GM | GM 神兵重铸按钮直接 `showLayer()` 但 `_currWeapon` 未设→首行 assert 炸 | 客户端自动选首把神兵 + `npcType=1` | `docs/23-merchant-identity-2026-10-24.md:257-260` | 已修复（客户端） | 无 |
| G0-129 | 榜单 | 榜单行不含 `portrait` 头像 | `BRIEF_KEYS` 加 `portrait/head` 并透传 | `docs/16-fixes-2026-10-23.md:53` | 已修复 | `social` 榜单 brief 字段 |
| G0-130 | 榜单 | 神兵榜/武藏榜同一人占两个名次：`_roster_paths` 的 `seen` 只按文件路径去重；兜底枚举与多账号槽位可能指向同一 userid 的多个文件 | `roster()` 按 userid 去重（规范档优先）；userid 缺失的老档仅按 name 兜底，不跨 userid 合并 | `docs/20-three-issues-2026-10-24.md:123-156` | 已修复 | `roledata`/`social` 榜单 roster 去重键 |
| G0-131 | 师门 | `get_teacherBuild_info` 恒回 `gbpoint=5790` 其余 0，`get_teacherBuild_list` 恒回 17 项全 0，`teacher_build.snapshot()` 从未接线 | 两端点接 `snapshot(ctx)`（失败回退常量防崩） | `docs/23-merchant-identity-2026-10-24.md:292-310` | 已修复 | `social` 师门建设面板读真实档 |
| G0-132 | 师门/GM | 一键师门建设满级 `gm_max` 只写默认档 `'1'`，客户端面板按玩家门派名（如 `emei`）取档；各建筑最大等级 1~7 不一 | 覆盖全部已有档 + 玩家当前门派 + 默认档；「满级」=各自表内最大等级 | `docs/23-merchant-identity-2026-10-24.md:290-305` | 已修复 | `gm`/`social` 师门满级覆盖当前门派档 |
| G0-133 | 师门 | 无默认同门：`get_user_group`/`get_all_intimacy` 恒空→「你没有可供选择的同门」；`get_all_intimacy` 缺项还会 assert 卡界面 | 按玩家门派从 `bfrw["npc生成表"]` 幂等生成 5 位默认同门，亲密度 3000；`update_user_intimacy` 可改 | `docs/23-merchant-identity-2026-10-24.md:312-319` | 已修复 | `social` 同门/亲密度端点与默认数据 |
| G0-134 | 师门 | 随从无法跟随师门任务，缺具体场景与「随从」定义（type1..4、FollowInfo 的 `npcList`/`roomList`） | 待复现：明确门派/任务/随从对象/现象 | `docs/23-merchant-identity-2026-10-24.md:278-282` | 待决策/待复现 | 核对 `social`/`dailymisc` 副本 FollowInfo 与师门任务 |
| G0-135 | GM/假成功 | `_permissive=True`（未带 `--strict`）让未实现 `test_*` 回宽容成功，客户端弹「修改成功」但服务端无变化；涉及 `test_currency`、`test_exchange_goods`、`test_update_task`/`test_reset_task`、6 个 `test_set_fist_*` 等 43 个 | 逐条实现并接 `ENDPOINTS`，不以宽容成功兜底；A 类 43 个需清零 | `docs/09-enable-gm-panel.md:155-178`、`docs/10-official-backend-takeover-plan.md:220-233` | 已修复（`gm_test.py` 37 接口起，后续扩充） | `gm` 核对全部 `test_*` 路由与真实记账 |
| G0-136 | GM/隐脉 | `test_sect_build_action` type=17 只写 `sectBuild.17` 计数不发养真丹→GM 假成功、隐脉破境缺材料 | 改走 `items_currency.add_count(ctx,'ygpill',delta)`，支持负数、不足拒绝 | `docs/19-five-issues-2026-10-24.md:32-51` | 已修复 | `gm`/`meridian` 隐脉丹药发放与负数校验 |
| G0-137 | GM/货币 | `test_currency` 不支持 `action=set`，GM 加钱无法即时推钱包 | 支持 `set` 语义（`wallet.set_`），未知币种显式拒绝 | `docs/22-gm-money-wallet-reconcile-2026-10-24.md:40-42` | 已修复 | `gm` `test_currency` 的 set/add 与币种校验 |
| G0-138 | GM/师门 | 师门建设满级把 `gbpoint`/`sgbpoint`/`renown`/`reputation` 写 state，被 `_strip` 剥掉；货币四键应住钱包 | 写钱包（`teacher_build.gm_max` 导出） | `docs/23-merchant-identity-2026-10-24.md:273-277` | 已修复 | `gm`/`social`/`wallet` 师门货币落钱包 |
| G0-139 | 任务 | 任务开启/前置条件与官方不一致，比对出 56 处条件类差异未擅自回退（版本新增需决策） | 逐项对照官方任务表确认保留/回退 | `docs/16-fixes-2026-10-23.md:33` | 待决策 | `tasksystem` 核对任务开启/前置条件与官方基线 |

---

## 十、活动 / 笔录 / 签到 / 排行 / 观影

| 编号 | 模块 | 问题（现象 + 根因） | 官方规则 / 修复要求 | 来源 | main-reverse 状态 | Go 审查点 |
|:--|:--|:--|:--|:--|:--|:--|
| G0-140 | 活动/笔录 | 江湖笔录分级引导人物无法领取：任务状态由客户端 `AchievementSystem` 解锁点决定，9 条解锁记录（5000/5003/...）缺失→全部卡「进行中」 | `misc_daily._ep_update_unlock_record` 按客户端两张表反推主动补发 9 条解锁记录 | `docs/11-official-data-sync-plan.md:595-604` | 已修复 | `dailymisc`/`miscsystems` 核对解锁记录生成 |
| G0-141 | 活动/笔录 | 江湖笔录接取第二根因：`jid` 服务端存字符串，客户端 `unlockRecords[v.jid]` 按数字键查（`t[6000]≠t["6000"]`），首任务永远「待接取/接取无反应」 | `_jid()` 保持数字类型，输出兼容旧字符串状态 | `docs/11-official-data-sync-plan.md:642-649` | 已修复 | 同上，核对 JSON 数字/字符串类型 |
| G0-142 | 活动 | 官方 `get_activity_list` 返回 `errcode 1 参数错误`（需上行参数未查明）；红点/签到态契约未确认 | 抓包确定上行参数并实现活动红点 | `docs/11-official-data-sync-plan.md:556-558`、`docs/12-official-capture-log.md:107-111` | 未修复 | `activity` 活动红点接口契约 |
| G0-143 | 榜单 | `get_rank_list_4`/`get_board` 官方要求先绑邮箱（`errcode 2`）；私服榜曾使用样例种子（真实玩家 userid），需按账号名录实时算 | 榜由账号/存档实时聚合，无样例种子 | `docs/11-official-data-sync-plan.md:63`、`docs/11-official-data-sync-plan.md:348`、`docs/11-official-data-sync-plan.md:556-558`、`docs/12-official-capture-log.md:111` | 部分/待决策 | `social`/`roledata` 排行榜数据源与刷新 |
| G0-144 | 活动/春节 | 春节/上架活动清单与官方 19 条不一致（客户端表过期） | 用官方 `get_spring_festival_list` 的 `activity_id`/`start`/`end`/`remain_time`，支持自动下架与 override | `docs/11-official-data-sync-plan.md:533`、`docs/12-official-capture-log.md:83` | 已修复 | `festival`/`activity` 活动清单与时间窗口 |
| G0-145 | 活动/签到 | 签到赛季/奖励/补签价需官方 `get_sign_list`（赛季 75、20261021–20261208、补签 20 元宝）；补签先扣 `markData.yuanbao`；红点 `isSign` 与签到两套账本 | 赛季读官方，签到记录按 uuid 本地；两套账本合并 | `docs/11-official-data-sync-plan.md:264-274`、`docs/12-official-capture-log.md:84` | 已修复/部分 | `wallet`/`dailymisc` 签到账本唯一与补签扣费 |
| G0-146 | 活动/配置 | 活动上架判定分散在 `fz_boot_server`/`content_fill` 各写硬编码名单 | 统一走内容层，官方场次到期自动下架 | `docs/11-official-data-sync-plan.md:284` | 已修复 | `activity`/`festival` 统一活动清单与下架判定 |
| G0-147 | 活动/观影 | 观影堂官方 9 件商品、9 条 `ruleDesc`、冷却/特权字段需与官方一致 | 按官方 `get_viewing_hall` 结构实现；特权活动未开始返回 `errcode 1` | `docs/12-official-capture-log.md:145-167` | 待核对 | `activity`/`festival` 观影堂商品、次数与规则 |
| G0-148 | 活动/名士 | 名士月卡每日福利/一次性奖励/12 条特权需按官方 `get_jhms_desc`（元宝100/碎银20000/经验10000/潜能10000/美誉5；福缘丹2+精力上限100） | 官方字段来源，抓不到才客户端兜底并标 `client_fallback` | `docs/11-official-data-sync-plan.md:300-311`、`docs/12-official-capture-log.md:120` | 已抓取 | `shop` 名士面板与每日福利发放 |

---

## 十一、数据 / 账号 / 钱包 / 框架

| 编号 | 模块 | 问题（现象 + 根因） | 官方规则 / 修复要求 | 来源 | main-reverse 状态 | Go 审查点 |
|:--|:--|:--|:--|:--|:--|:--|
| G0-149 | 数据/基线 | 单机包改过 18 张表：改名（独孤九剑↔凌绝九剑）、扩容价归零、`fb03`/`fb10` 的 `inheritCountBig`、家园引导条件——与官方数据不一致 | 决策 D2=(a) 全部换回官方原表；要免费扩容改服务端计价而非改表 | `docs/10-official-backend-takeover-plan.md:278-286` | 已决策/已回退 | 核对 `internal/modules/*/assets` 与官方 APK+热更新一致，并经 `contentpack -check` |
| G0-150 | 数据/同步 | 热更新层 354/366 个文件落盘仍是 `JHHU02` 加密容器；`fz_luatable` 异常被 `shop_store._lua()` 的 `except` 吞掉→退化成 `{}`，商城静默为空 | 两条搬运通路统一解密为明文，落盘自检：不得是容器，仅 `res/script/**` 验 `return {...}` | `docs/10-official-backend-takeover-plan.md:595-606` | 已修复 | `content` 加载校验明文/表结构，禁止静默空表 |
| G0-151 | 账号 | `create_account` 恒回同一 userid，与「一 uuid 一身份」决策不符，多身份会串账 | 账号层按 uuid→account_id→userid/角色槽建模 | `docs/11-official-data-sync-plan.md:40`、`docs/11-official-data-sync-plan.md:361` | 待决策/未实施 | `account` 身份模型、存档槽与一 uuid 一身份 |
| G0-152 | 经济/钱包 | 货币散落 6 个文件（`homeland_state.currency`、`items_state`、`activities_state`、`misc_extra_state`、`teacherbuild_state`、wallet 快照）且单文件多身份串账；`bridge_bank` 共用全局钱袋 | `wallet.json` 为唯一真源，按 uuid 隔离；`bridge_bank` 加 `?account=`；活动计数器/门派维度账本明确保留 | `docs/11-official-data-sync-plan.md:41-42`、`docs/11-official-data-sync-plan.md:562-571` | 已迁移（部分旧 state 保留） | `wallet` 唯一账本、按 uuid 隔离、`bridge_bank` 账号参数 |
| G0-153 | 经济/钱包 | `store.py` `CURRENCIES` 只列 10 种，迁移会静默丢 `amartial`/`bmartial` 等武学货币 | 按 `monetarymanagement.lua` 29 种 + 私服自有 9 种补齐 | `docs/11-official-data-sync-plan.md:491-493` | 已修复 | `wallet` 币种清单与未知币种拒绝策略 |
| G0-154 | 经济/钱包 | `_migrate_once` 只认带 `load_json` 的 ctx，且已迁移时缺 `log` 键→`KeyError` 被 except 吞→迁移静默失败/回退旧钱袋 | 无 `load_json` 直接读盘；读不到不打 `migrated_at`；补齐 `log` | `docs/11-official-data-sync-plan.md:726-734` | 已修复 | `wallet` 迁移幂等、日志结构与失败不静默 |
| G0-155 | 活动/框架 | 29 个模块各写各的 `*_state.json`，无统一 schema/按用户隔离/迁移机制 | `fz_api/store.py` 三层框架：内容层/运行时层/账号层，原子写+schema_version+migration+audit.log | `docs/11-official-data-sync-plan.md:36-42`、`docs/11-official-data-sync-plan.md:250-262` | 部分（框架已建，旧模块未全迁） | `platform`/`saves` 核对统一存储层与迁移 |
| G0-156 | 家园/成本 | 官方 `get_homeland_cost` 返回 `servants_pay`/`land_pay` 结构；私服需按府务事务汇总薪资+地税，且家园运行时数据需有房产账号才能抓 | 字段结构与官方一致；配置数据以热更新表为准 | `docs/11-official-data-sync-plan.md:651-665` | 已实现（抓取受限） | `homeland` 核对 `get_homeland_cost` 计算与字段 |
| G0-157 | 账号/权限 | 建号/登录/绑定流程单机版应改本地 profile，不保留账号概念；官方无账号密码登录，启动必发 `create_account` | 明确产品决策：保留一 uuid 一身份或纯本地 profile | `docs/07-offline-feasibility.md:286-288`、`docs/13-l2-relay-guide.md:64-80` | 待决策 | `account` 登录/绑定策略与客户端契约 |

---

## 十二、其他 / 扩展 / 跨模块

| 编号 | 模块 | 问题（现象 + 根因） | 官方规则 / 修复要求 | 来源 | main-reverse 状态 | Go 审查点 |
|:--|:--|:--|:--|:--|:--|:--|
| G0-158 | 通用/存档 | `save_upload` 中 `plain` 是明文字符串不是对象，第一版对账判型失败静默跳过 | 解析后再对账，并加探针覆盖 | `docs/22-gm-money-wallet-reconcile-2026-10-24.md:94-95` | 已修复 | `saves` 上传体解码后核对结构 |
| G0-159 | 通用/工具 | 客户端补丁三棵源树（`client_ink`/`client_fz`/`rebase`）改错树不报错，改动静默丢包（导致修复未生效） | 补丁清单 `client_path` 指对源树并做成品逐字节校验 | `docs/16-fixes-2026-10-23.md:14-18`、`docs/21-shenbing-merchant-2026-10-24.md:221-228` | 已修复流程 | 无（Go 侧资产构建也需校验快照来源与清单） |

---

### 文末校验

- 条目总数：**159**（`G0-01` – `G0-159`，连续无占位）。
- 来源覆盖：docs/00–23 共 24 篇文档，全部问题表格/编号清单已逐项提取；相同根因跨文档已合并并保留全部来源。
