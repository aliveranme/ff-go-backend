# 内容库与单机更新

## 当前内容库

Go 服务端的内容快照位于 `internal/modules/*/assets/*.json`，由各模块用 `go:embed` 编入二进制：

- 当前 104 个 JSON 文件，约 4.7 MB；
- 内容来源是官方原版 APK（`third_party/official/base.apk`）+ 对应版本官方热更新包（`third_party/official/hotupdate/`）的构建期快照；
- 每个模块只读取自己的快照，启动时一次解析；
- `internal/platform/contentmeta/manifest.json` 记录文件列表、SHA-256、总 digest、内容版本，以及清单写入时选择的官方基线输入（`source`：`base_apk_sha256`、`hotupdate_id`、`hotupdate_md5`、`hotupdate_size`）；这是输入记录，不是生成器输出的证明；
- `/version` 返回 `content_version` 与 `content_digest`，启动日志也会输出这两个值；
- 所有模块共享 `internal/modules` 根包的一份 `//go:embed */assets/*.json`（`modules.ContentFS()` / `modules.ModuleFS(name)`）；`app.New` 启动时用 `Manifest.Verify(modules.ContentFS())` 把嵌入清单与实际嵌入资产逐文件比对，不一致直接启动失败（文件集合、大小、SHA-256、总 digest）。
- 每个快照都有表级 schema（`internal/platform/contentmeta/schema.json`，由 `contentpack -write` 与清单一起生成）：对象表按固定字段（必填字段 + 字段类型 + 拒绝未知字段）或 map 表（任意键 + 统一 value schema；键超过 32 个时按 map 推断）描述，推断深度上限 16。强类型代码为非 ASCII/数字键生成合成的导出字段名（如 `Field312C3135`）并保留精确 JSON tag，仍执行未知字段拒绝；含逗号/引号/反引号等无法用 struct tag 表示的键不再整表退化为 `map[string]any`，而是按合并后的 value schema 生成 `map[string]<强类型>`（如 `mapshop` 的区间键 `"1,15"`）；对象 schema 合并 `null` 与非空类型时保留 `nullable` 标记。固定长度异构数组会被推断为元组并在 Go 侧生成 `Tuple2`–`Tuple6`（如 `["sgbpoint", 190]` 生成 `Tuple2[string, json.Number]`），不再退化为 `[]any`。同时生成强类型 Go 消费层 `internal/platform/contentmeta/typed_gen.go`（104 张表的命名类型 + 导出的 `DecodeTable*` 未知字段拒绝解码器 + `VerifyTyped`），`contentpack -check` 与 `app.New` 启动都会执行 schema 校验与强类型解码；全部 22 个内容模块（`activity`、`biwu`、`challengemap`、`common`、`contentfill`、`dreamworld`、`economy`、`festival`、`fist`、`homeland`、`inheritskin`、`mapshop`、`meridian`、`miscextra`、`miscsystems`、`selfskill`、`shenbing`、`shop`、`social`、`tasksystem`、`worldmap`、`zhenpinge` 等）的运行时加载器均已消费生成强类型解码器，并在转换时保留原有域结构校验、索引与数值范围约定；`internal/platform/contentmeta/runtime_decoder_audit_test.go` 按 manifest 104 张资产逐项校验生成解码器引用。字段类型漂移、未知字段、缺必填字段都会失败，需显式 `contentpack -write` 更新 schema/类型才能通过。
- `internal/platform/contentmeta` 与 `internal/modules` 的测试同样会比对清单、schema 与 `internal/modules/*/assets/*.json`。

缓存目录可以按版本保留多个热更包，清单用 `source.hotupdate_id` 指向其中一个。

修改内容后先生成清单，再跑检查：

```bash
go run ./tools/contentpack -write -version client-2.1.02
go run ./tools/contentpack -check
```

- `tools/contentpack -write` 需要 `third_party/official/base.apk` 和所选热更包 `third_party/official/hotupdate/<id>/updatePackage`，现场重算并写入 `source`，同时根据当前快照生成 `schema.json` 与 `typed_gen.go`。热更 ID 优先取 `-hotupdate-id`，否则沿用已有清单的 `source.hotupdate_id`；没有清单且缓存里只有一个版本时自动选用，有多个版本时必须显式指定，否则报错。
`tools/contentpack -check` 在 `mise run check` 中运行；它会拒绝非法 JSON、顶层不是对象/数组的快照、超出 $2^{53}$ 安全范围的整数字面量、缺失的快照和清单漂移；当本机存在基线缓存时，用清单的 `source.hotupdate_id` 定位热更包并与 `base.apk` 一起重新哈希，比对 `source` 是否与当前输入一致（不要求缓存里只有这一个版本，也不对照 `third_party/official/README.md`）。基线文件不在本机时只跳过来源比对并打印提示。
`internal/modules/gameapi` 的握手与密钥交换状态带 10 分钟 TTL，过期条目在写入时清理，读取时按过期时间拒绝。

## 基线规则

项目基线是**官方原版 APK + 官方热更新包**。官方原版内容、资源、协议和数值是唯一基准；
Python 单机实现（例如隐居地/铸剑谷批量购买）只作为扩展参考，不属于官方基线，也不写入
官方内容库。完整规则见仓库根目录 `AGENTS.md`。

## JSON 是否合适

**适合作为运行时的编译产物，不适合作为手工维护的源数据。**

当前规模下 JSON 是合适的：

- 总量约 4.7 MB，解析一次，Go 标准库直接支持；
- 可读、可 diff，便于定位官方 Lua 表转换错误；
- 可通过 manifest 做确定性 digest，适合本地覆盖安装后的版本核对。

但它有三个约束：

1. **源数据不能是这些 JSON**。源数据应是官方原版 APK 与官方热更新包中的客户端 Lua/官方配置表；JSON 是生成结果，不应手工编辑。
2. **必须有清单和校验**。否则模块只嵌入各自文件，发布后无法回答“这个 APK 带的是哪个内容版本”。
3. **注意数字精度和 schema**。JSON 数字在 Go 的 `map[string]any` 中按 `float64` 解析；当前 ID 多用字符串、数值表在安全范围内，新增表应使用明确类型或字符串 ID，避免超过 $2^{53}$ 的整数丢精度。`contentpack` 已在校验时拒绝超出 $2^{53}$ 的整数字面量。

如果未来内容超过约 20 MB，或启动解析成为瓶颈，可以把同样的 JSON 文件压缩成 `content.json.gz` / 单个 zip 包，保持同一份 manifest 契约；不建议把运行格式切换成难以调试的自定义二进制格式。

## 单机更新目标：本地覆盖安装

目标是**新 APK 覆盖安装旧 APK**，而不是单独更新运行中的 Go 服务端内容：

1. 新 APK 必须使用同一签名证书，`versionCode` 严格递增。
2. APK 内同时包含新的 Go 服务端（`libffserver.so`）和新的内容快照；覆盖安装后两者原子切换，不会出现“新服务端 + 旧内容”或“旧服务端 + 新内容”。
3. Android 覆盖安装保留应用数据目录；现有 SQLite、存档、钱包等继续使用，启动时照常执行数据库迁移。
4. 安装后通过 `GET /version` 核对 `content_version` / `content_digest`，确认运行的是目标内容快照。
5. 客户端 Lua 热更包（官方 `updatePackage`）与 Go 内容快照必须来自同一个客户端版本基线；否则客户端脚本与 Go 服务端表可能不一致。`ffrelease` 发布前应同时核对客户端热更与 Go 内容快照的版本来源。

标准流程：

```bash
# 1. 查看生成器覆盖率；未映射快照存在时严格校验会失败，覆盖阶段可显式加 -allow-unmapped
go run ./tools/contentgen -coverage
go run ./tools/contentgen -check -allow-unmapped
# 2. 更新内容清单
go run ./tools/contentpack -write -version client-<版本>
# 3. 跑完整检查
mise run check
# 4. 构建并签名覆盖安装 APK
go run ./cmd/ffrelease build-apk -out-dir dist \
  -version-code <大于已安装版本的整数> -version-name <版本名> -keystore <keystore>
# 5. 本地覆盖安装并验收
powershell -File tools/verify-singleplayer-apk.ps1 -Apk dist/ff-go-backend-singleplayer-<版本>-arm64.apk -Install
```

## 为什么不默认热更新服务端内容

服务端内容与 Go 业务代码共享结构假设：商品 ID、状态字段、奖励表、存档字段都需要匹配。把内容目录做成可独立热替换的文件会让“内容更新”脱离 Go 二进制校验，旧存档可能遇到新表结构或缺少迁移；这与当前本地覆盖安装目标相反。

如果以后确实需要不改 APK 的内容更新，应单独设计为**签名内容包**：包含 `schema_version`、`content_version`、digest，由启动时校验后加载，并且只允许在启动时替换、失败回退内置内容；这不应成为默认路径。

## 当前边界

- 生成器在仓库内：`tools/contentgen` 会解包官方 base APK 与热更 MZIP，使用 `config/protocol.json` 的 JHHU02 密钥解密脚本，解析官方 `res/**`（含 `require`、`local`、长字符串，兼容无括号 require）与官方 PHP 后端 `template/src/.../res/**/*.json`，并按 `tools/contentgen/recipes.json` 与 `tools/contentgen/custom_*.go` 生成快照（`-check` 语义比对、`-parse-report`、`-dump-dir`、`-extract-dir`）。
- 当前覆盖 89 个快照：18 个声明式配方（`activity` 的 daily_tasks/dailygift/goods/store_goods、`dreamworld/goods`、`rewards` 与 `talents`、`shenbing/skill_break`、`zhao_break` 与 `takeoff`、`tasksystem/goods`、`zhenpinge/goods`、`economy/shenbing_carry`、`shenbing_hold`、`bag_upgrade`、`warehouse_upgrade`、`challengemap/maps`、`common/goods`）+ 71 个 Go 自定生成器（`meridian/meridian.json`、`meridian/insight.json`、`dreamworld/floor_exp.json`、`zhenpinge/config.json`、`activity/nian.json`、`activity/toast.json`、`activity/dailypay.json`、`activity/duobao.json`、`activity/sutra.json`、`activity/danqing.json`、`activity/treasury.json`、`activity/sachet.json`、`activity/luck.json`、`activity/training.json`、`activity/cuilian.json`、`activity/fistshop.json`、`activity/currencies.json`、`common/luck.json`、`fist/params.json`、`fist/branches.json`、`fist/tasks.json`、`fist/techniques.json`、`fist/characters.json`、`fist/progression.json`、`worldmap/furniture.json`、`worldmap/rooms.json`、`worldmap/jobs.json`、`worldmap/deeds.json`、`worldmap/houses.json`、`homeland/houses.json`、`worldmap/fuben.json`、`homeland/land.json`、`mapshop/wish_rewards.json`、`homeland/home.json`、`shenbing/break_items.json`、`shenbing/appearance.json`、`shenbing/specials.json`、`shenbing/mask_words.json`、`shenbing/furnace.json`、`shenbing/weapon_desc.json`、`shenbing/cuilian.json`、`shenbing/zhao_types.json`、`homeland/person.json`、`shop/sect_exchange.json`、`shop/merit_store.json`、`shop/prestige_goods.json`、`shop/storage_boxes.json`、`common/fuben.json`、`social/families.json`、`social/sect_buildings.json`、`social/sect_donations.json`、`social/sect_effects.json`、`social/sect_levels.json`、`social/sect_tasks.json`、`social/titles.json`、`social/gifts.json`、`social/npcs.json`、`contentfill/feats.json`、`contentfill/pursue.json`、`contentfill/teacher_goods.json`、`miscextra/barter.json`、`miscextra/families.json`、`miscextra/challenge_tasks.json`、`miscextra/recharge.json`、`miscextra/yashi_gifts.json`、`miscextra/goods_map.json`、`contentfill/festival_maps.json`、`contentfill/festival_products.json`、`festival/config.json`、`selfskill/catalog.json`）；其余 15 个快照无法由 base APK/hotupdate/后端静态表唯一重建，已在 `tools/contentgen/gaps.json` 逐项声明来源阻塞（含 reason/missing/origin 证据文件与端点；部分项已标记为“部分匹配/待追溯”，不宣称全部为准确来源）。
- 当前覆盖 90 个快照：18 个声明式配方（`activity` 的 daily_tasks/dailygift/goods/store_goods、`dreamworld/goods`、`rewards` 与 `talents`、`shenbing/skill_break`、`zhao_break` 与 `takeoff`、`tasksystem/goods`、`zhenpinge/goods`、`economy/shenbing_carry`、`shenbing_hold`、`bag_upgrade`、`warehouse_upgrade`、`challengemap/maps`、`common/goods`）+ 72 个 Go 自定生成器（`meridian/meridian.json`、`meridian/insight.json`、`dreamworld/floor_exp.json`、`zhenpinge/config.json`、`activity/nian.json`、`activity/toast.json`、`activity/dailypay.json`、`activity/duobao.json`、`activity/sutra.json`、`activity/danqing.json`、`activity/treasury.json`、`activity/sachet.json`、`activity/luck.json`、`activity/training.json`、`activity/cuilian.json`、`activity/fistshop.json`、`activity/currencies.json`、`common/luck.json`、`fist/params.json`、`fist/branches.json`、`fist/tasks.json`、`fist/techniques.json`、`fist/characters.json`、`fist/progression.json`、`worldmap/furniture.json`、`worldmap/rooms.json`、`worldmap/jobs.json`、`worldmap/deeds.json`、`worldmap/houses.json`、`homeland/houses.json`、`worldmap/fuben.json`、`homeland/land.json`、`mapshop/wish_rewards.json`、`homeland/home.json`、`shenbing/break_items.json`、`shenbing/appearance.json`、`shenbing/specials.json`、`shenbing/mask_words.json`、`shenbing/furnace.json`、`shenbing/weapon_desc.json`、`shenbing/cuilian.json`、`shenbing/zhao_types.json`、`homeland/person.json`、`shop/sect_exchange.json`、`shop/merit_store.json`、`shop/prestige_goods.json`、`shop/storage_boxes.json`、`common/fuben.json`、`social/families.json`、`social/sect_buildings.json`、`social/sect_donations.json`、`social/sect_effects.json`、`social/sect_levels.json`、`social/sect_tasks.json`、`social/titles.json`、`social/gifts.json`、`social/npcs.json`、`contentfill/feats.json`、`contentfill/pursue.json`、`contentfill/teacher_goods.json`、`miscextra/barter.json`、`miscextra/families.json`、`miscextra/challenge_tasks.json`、`miscextra/recharge.json`、`miscextra/yashi_gifts.json`、`miscextra/goods_map.json`、`contentfill/festival_maps.json`、`contentfill/festival_products.json`、`festival/config.json`、`selfskill/catalog.json`）；其余 14 个快照无法由 base APK/hotupdate/后端静态表唯一重建，已在 `tools/contentgen/gaps.json` 逐项声明来源阻塞（含 reason/missing/origin 证据文件与端点；部分项已标记为“部分匹配/待追溯”，不宣称全部为准确来源）。
- `contentgen -check` 默认 fail-closed：清单里有快照既无配方也未在 `gaps.json` 声明来源阻塞时直接报错退出；声明过阻塞的快照不伪造生成，由 `-coverage` 输出 BLOCKED 及原因。`-coverage` 同时输出 MAPPED/BLOCKED/PENDING，`-allow-unmapped` 仅用于未声明缺口下做部分语义校验。
- 清单只记录“写入时选择了哪份 base APK 与热更包（哈希）”并与当前缓存文件比对；它不核对 README，也不能单凭哈希证明转换正确；`contentgen -check` 只对其配方覆盖范围内的输出做语义校验。
- `common/fuben.json` 的 fb311–fb318 由官方 `tbl_fuben_data.sql` 的 INSERT 行生成：`name`/`title` 直接取列，`status` 取 `state` 列（与 `SystemFuben::verifyFuben` 的 `state == 0` 可用判定一致），并校验 8 行齐全。
- `contentfill/sect_buildings.json` 由官方 `family/sectBuildInfo.json` 与 PHP `BmaterialsA-F.php` 生成；建材名称对齐官方（青石砖/楠木/汉白玉/琉璃瓦/生漆），上限与 150 覆盖值均由 effecttext 推导。
- `festival/lua.json` 由官方客户端 `dragonBoat.lua`、`goodluck.lua`、`weekactivity.lua`、`newRoleTitleConf.lua`、`ActivityCalendarUtils.lua` 与 `RoleTitleConst.lua` 生成；周活动别名按当前客户端映射更新为 `weekbgsq/weekxqdm/weekxzzy/weekwjss/zhouhuodongtx1..3`。
- `festival/config.json` 由 17 份官方 `res/activity/*.json` 生成：caishenbang/mibao/mingshi/nian/practice/smithy/waking/wumen/ybconsume 九段；`contentfill/festival_maps` 取客户端 `challengeMap/mapInfo.lua` type=2 按 section 分组，`festival_products` 取 PHP `SpringFestival::$_money` 的 `real_price`。
- `miscextra/boards.json`、`common/spend.json`、`contentfill/activities.json`、`contentfill/sect_buildings.json` 依赖项目扩展/数据库活动表或手工评价档位；`shop` 的 `store/limit_package/privilege/catalog` 为官方应答抓包/聚合目录；`festival/activities.json`（运营表）、`festival/goods.json`（旧版商品集合）、`festival/lua.json`（历史周活动别名）、`miscsystems`、`selfskill`、`inheritskin`、`biwu`、`tasksystem/config` 仍在逐段核对官方来源。
- `economy` 的 `bag_upgrade.json` / `warehouse_upgrade.json` 官方资产只保留 31 档（1000–1030），由 `bagUpgrade.lua`/`wareHouseUpgrade.lua` 配方生成并纳入清单/schema/强类型校验；项目扩容的 64 个额外档位（1031–1094）放在 `internal/modules/economy/extensions/*.json`，通过独立 `//go:embed extensions/*.json` 加载，不进入官方清单；`economy.loadContent` 在运行时合并两部分并拒绝档位冲突。
- `shenbing/zhao_types.json` 官方资产只保留官方 `activeZhao.lua` 的 7379 条；补丁客户端多出的 740 条招式（如 `banchengjue10`）移至 `internal/modules/shenbing/extensions/zhao_types.json`，由独立 `//go:embed extensions/*.json` 加载并与官方表合并（冲突时报错），不再混入官方清单。
- `activity` 17、`fist` 6、`worldmap` 6、`homeland` 4、`social` 9 个快照现已全部纳入生成覆盖，不再存在模块内 PENDING（`worldmap/fuben` 的 57 个 fbId 由官方 `tbl_fuben_data.sql` seed 提取并排序比对）。
- `shenbing/mask_words.json` 已按官方客户端 `officalMaskWords1..3.lua` + `gameMaskWords.lua` 顺序拼接、换行归一（`\r\n`→`\n`、残留 `\r`→`\n`）、稳定去重重新生成；官方 `gameMaskWords` 含 NPC 词「流浪侠客」，旧快照漏 1 条，现已补入（57,789 → 57,790），manifest digest 同步更新。
- `activity/danqing.json` 已按官方基线重新生成：核对 `game-data/activity`、`game-server-109`、`pkg104`（iOS）与 `pkg107` 四份官方 `danqingpaviliongift.json` 后确认礼包 24/25 的 `retrievaltype` 官方均为 0（快照原为 1 属误改）；快照已改为 0 并新增面板输出回归测试，manifest/schema/typed 已随官方快照重新生成。
- 内容快照以官方原版 APK 与官方热更新包为基线；部分后台配置/概率表仍由模块内的等价规则补足，详见各模块 `doc.go` 的 gaps。
- Python 单机实现中的自造端点/货架/内容（如隐居地/铸剑谷批量购买）属于扩展，不进入官方基线内容库。
- 覆盖安装保留旧数据是 Android 应用数据目录的语义；如果用户清除应用数据，SQLite 存档不会保留。
