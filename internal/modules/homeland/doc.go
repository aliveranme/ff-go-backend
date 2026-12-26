// Package homeland implements the 54 client-facing homeland endpoints: 42
// ported from fz_api/homeland_furniture.py (15), homeland_land.py (13),
// homeland_life.py (1) and homeland_person.py (12), the three 房契商店
// endpoints of the PHP HomeStoreController (get_house_store_list,
// buy_homeland, rename_home), and nine HomelandController routes (zhao
// practice pages, room/person counts, map-list cache, test backdoors).
//
// # Routes
//
// Furniture / rooms / affairs (15):
//
//	POST /api/v5/putin_furniture
//	POST /api/v5/remove_furniture
//	POST /api/v5/upload_furniture_extra
//	POST /api/v5/revamp_room_attr
//	POST /api/v5/transform_room
//	POST /api/v5/extension_room
//	POST /api/v5/update_home_attr
//	POST /api/v5/push_affair
//	POST /api/v5/process_affair
//	POST /api/v5/process_pay_affairs
//	POST /api/v5/get_affair_list/{limit}
//	POST /api/v5/restore_user_map
//	POST /api/v5/upload_map_extra
//	POST /api/v5/get_client_data
//	POST /api/v5/get_ckitems_list_by_uid
//	POST /api/v5/upload_client_data
//
// Land / bidding / locations / dreams (13):
//
//	POST /api/v5/get_land_store_list
//	POST /api/v5/bidding_land
//	POST /api/v5/get_bidding_land
//	GET  /api/v5/query_bidding_info
//	POST /api/v5/move_home_land
//	POST /api/v5/get_bidding_return_point
//	GET  /api/v5/get_manage_payment/{dpId}
//	POST /api/v5/recycle_land
//	GET  /api/v5/get_location_max/{itype}
//	POST /api/v5/get_location_map
//	POST /api/v5/get_shenshi_reward
//	POST /api/v5/get_land_info_by_dp          (extension, see below)
//	GET  /api/v5/get_homeland_cost/{mid}
//
// Life (1):
//
//	POST /api/v5/test_homeland/{type}
//
// Employees / candidates / rewards / traits (12):
//
//	POST /api/v5/get_employee_data
//	POST /api/v5/update_employee_data
//	POST /api/v5/update_employee_extra
//	GET  /api/v5/get_employee_list/{npcId}/{mid}
//	POST /api/v5/add_employee
//	POST /api/v5/delete_employee
//	POST /api/v5/save_employee_list
//	POST /api/v5/get_all_persons
//	POST /api/v5/use_homebw
//	POST /api/v5/get_guaike_reward
//	POST /api/v5/gm_list_employees           (extension, see below)
//	POST /api/v5/gm_set_person_trait         (extension, see below)
//
// House store / deed purchase (3):
//
//	POST /api/v5/get_house_store_list
//	POST /api/v5/buy_homeland
//	POST /api/v5/rename_home
//
// Zhao practice / room counts / map list / test backdoors (9):
//
//	POST /api/v5/forget_zhao_page
//	POST /api/v5/get_all_numrsper
//	POST /api/v5/get_zhao_practiceInfo
//	POST /api/v5/gift_zhao_page
//	GET  /api/v5/test_add_loyal
//	GET  /api/v5/test_inherit_affair
//	GET  /api/v5/test_inherit_yinpiao
//	POST /api/v5/update_maplist
//	POST /api/v5/zhao_practice
//
// # House store endpoints
//
// Calibrated against HomeStoreController and HomeHouseStoreBase; the table
// records the official rule, the test and the remaining difference of each
// endpoint.
//
//	| endpoint | official controller/method | implemented rule | test | gap |
//	| --- | --- | --- | --- | --- |
//	| POST /api/v5/get_house_store_list | HomeStoreController::getHouseStoreList, HomeHouseStoreBase::{getHomeStoreList,getHouseList,getNowReduceYuanbao,resetReduceYuanbao} | npcId required, is_refresh default N / Y only; three weighted offers plus the yangzhou001 default deed; offers cached per day; a refresh charges 50, 60, … capped at 150 yuanbao and regenerates the offers; returns list/isBuy/point/costYb/removeYb | TestHouseStoreList | 房屋打折活动 absent, so no discount/cost scaling; offers are drawn from the whole 152-row deed table with a role+npc+generation+day seed instead of `ORDER BY RAND() LIMIT 50`; the surplus check uses the synthetic address pool, not tbl_homeland_location |
//	| POST /api/v5/buy_homeland | HomeStoreController::buyHomeland, HomeHouseStoreBase::{isSellHouse,buyHome}, Map::generateShift* | fqId+npcId required; deed and 户型 must exist; the deed must be on sale for that npc (yangzhou001 always); isChangeName N/D guard; charges the deed cost in yinpiao; unbound purchase allocates the next address mark, bound purchase keeps the plot location; a rebuy keeps mid/name/isbind, moves furniture to the new door, reassigns servants and deletes affair_id 1; returns location/mid/remove_point/mark | TestBuyHomeland, TestBuyHomelandRejections, TestBuyHomelandRequiresRoleName, TestBuyHomelandRebuy | 房屋打折活动 absent; the 开挂 (kaigua) flag and tbl_houses isdeleted/state columns are not modelled; jobLimit is approximated by one servant per room; dirMark/rotateTime use the shipped house layout instead; the address pool is synthetic |
//	| POST /api/v5/rename_home | HomeStoreController::renameHome, Map::updateUserName | new_name 1–5 characters, numeric mid, point >= 0; ownership required; the first rename is free (isChangeName N), later renames charge point yuanbao (isChangeName Y) and return remove_point; a used name is rejected | TestRenameHome | Name::isForbid and the 4399 word filter are absent; a global duplicate check is impossible without a cross-role name index, so only names registered for this role are rejected; the bound-map Redis cache refresh is skipped |
//
// # Zhao practice / room counts / map list / test backdoors
//
// Calibrated against HomelandController, Employee (addDailyLoyal,
// getPeiLianConfig/getPeiLianTimes/addPeiLianTimes), Affair
// (getRomPersonNum/inheritAffair), Map (setMapList/inheritMapListCache/
// delAllMapListCache) and YinpiaoStore::inheritYinpiao.
//
//	| endpoint | official method | rule | test | gap |
//	| --- | --- | --- | --- | --- |
//	| POST /api/v5/get_zhao_practiceInfo | HomelandController::getZhaoPracticeInfo, Employee::getPeiLianConfig/getPeiLianTimes | npcId/mid/currencyVersion required (参数异常); person must exist in mid (仆人不存在) and have a peilian job (参数异常); the fidelity level of defaultZhongCheng selects trainServant.lua {number,maxTimes,unlock}; returns practice_day_num, practice_max_num=maxTimes, curr_num=凝神丹, max_num=9999, and jing/jing_max for energy | TestZhaoPracticePages | ningshendan is the role-document currency (the same value `CurrencyFactory` reads), and currencyVersion is echoed from the role's own field instead of a currency-version object; trainServant is embedded because the admin option peilian_config is not in the repo |
//	| POST /api/v5/zhao_practice | HomelandController::zhaoPractice, Employee::getPeiLianTimes/addPeiLianTimes | npcId/mid/zhaoId/type(1,2)/price(>=0)/currencyVersion required; peilian checks as above; zhaoId must already be in extra.zhaoIdList (该特殊招式你还未习得！); refuses at maxTimes (今日就到此为止…); type 2 needs unlock=1 (忠诚度等级不足…) and spends price 凝神丹 (数量不足/扣除失败); returns practice_day_num, curr_num=凝神丹, max_num=9999, jing/jing_max, plus currencyVersion when something was spent | TestZhaoPracticePages | the daily counter is a date-bucketed _homeland.daily[date].zhao entry (role document) instead of the Redis fzjh:peilian:<uid> hash, so it survives a save/restart with the same reset semantics; no game log table |
//	| POST /api/v5/gift_zhao_page | HomelandController::giftZhaoPage | npcId/zhaoId/mid required; person and peilian checks; an already-learned zhao is rejected (该招式陪练已经学习过了); extra.zhaoIdList is initialised, zhaoLearnNum defaults to the list length, the zhao is appended and both are persisted only when len(list) < trainServant.number (该陪练目前的忠诚度有限…) | TestZhaoPracticePages | like the official controller this endpoint does not touch the item bag; the client removes the 残页 locally, so no item or money ledger is written |
//	| POST /api/v5/forget_zhao_page | HomelandController::forgetZhaoPage, homeServant.lua deleteCostYuanbao | npcId/zhaoId/mid required; person/peilian checks; zhaoId must be learned (你的陪练没有学习该招式); config must exist; charges 2300 yuanbao through wallet.Ledger after an explicit balance check (元宝不足), then removes the zhao, sets zhaoLearnNum to the remaining count and returns yuanbao_num | TestZhaoPracticePages | the 元宝计划 (YuanbaoPlan) hook and add_game_log have no counterpart; a wallet debit failure is refunded by updateWithCost instead of leaving the official half-deducted state |
//	| POST /api/v5/get_all_numrsper | HomelandController::getAllRoomPerson, Affair::getRomPersonNum | mid required (invalid param), actionType defaults to 3; 1 returns {rnum} from the effective house layout, 2 returns {pnum} from the servants assigned to mid, anything else returns both; an unknown mid yields zero counts | TestAllRoomPersonCounts | tbl_map_room/tbl_room_person are not SQL tables here; room rows come from the fq layout with transformed rooms applied and person rows from _homeland.employees |
//	| POST /api/v5/update_maplist | HomelandController::upMaplist, Map::{setMapList,getMapList,delAllMapListCache,inheritMapListCache} | type 1 rebuilds the fbId cache from the role's home and returns the rows, 2 returns the cached rows, 3 returns [-1] when the cache exists and [-2] when it does not, 4 clears fb10/fb15/fb20/fb25 and returns no data, 5 rebuilds the current home's row and returns 操作成功; fbId defaults to fb10 | TestUpdateMapList | the official fzjh:home:maplist:<fbId> Redis hash is global, while a role-document server can only cache the requesting role's home row; the row carries mid/uid/name/desc/entryRoom/dpRoomId/dpId, with dpRoomId left empty until the save stores it |
//	| GET /api/v5/test_add_loyal | routes.php → HomelandController::addDailyLoyal (method absent from the shipped controller), Employee::addDailyLoyal/updateAttrAndLoyal(type 1) | applies the daily fixed loyalty to every servant: each elapsed calendar day adds speedZhongCheng capped at 4000, rolls traits on a fidelity level-up, writes last_add_date=today and returns the updated rows; a replay the same day changes nothing | TestBackdoorInheritanceAndLoyalty | the shipped controller has no addDailyLoyal method (the route would fatal); this implements the Employee method the route names; a missing last_add_date starts today instead of treating null as epoch; the 月卡 +4 manager bonus is not modelled |
//	| GET /api/v5/test_inherit_affair | HomelandController::testInheritAffair, Affair::inheritAffair | rewrites affair uid/from_id 1006→2333 for the requesting role and returns success | TestBackdoorInheritanceAndLoyalty | the official statement also moves tbl_map_user, tbl_user_land and tbl_homeland_options; those rows already belong to this role's homes in the role document, so only the affair owner/sender ids can move |
//	| GET /api/v5/test_inherit_yinpiao | HomelandController::testInheritYinpiao, YinpiaoStore::inheritYinpiao | no-op success | TestBackdoorInheritanceAndLoyalty | exchange_yinpiao lives in the economy domain, which keeps its own counters; the role's yinpiao balance is part of the role save, so homeland has nothing to rename and no money is created |
//
// The three GET backdoors sit behind the official routes.php test-block gate:
// in production only requests whose uuid header contains "fzjhtest" pass,
// every other caller receives the plain 404 of an unregistered route. The
// composition root should pass WithProduction(cfg.IsProduction()) like the gm
// module; without it the module defaults to the official non-production
// behaviour (open).
//
// # Skipped paths
//
// None. Before this package the repository implemented no homeland route:
// internal/modules/{account,activity,anniversary,archive,economy,festival,fist,
// gameapi,mailbox,meridian,notice,players,recycle,saves,shop,system,telemetry}
// were searched for every path above; no overlap was found. get_house_info,
// get_land_info, get_user_map and get_common_fuben arguments referenced by
// the Python modules are either out of this ticket's scope (get_house_info/
// get_land_info) or not implemented anywhere in this repository
// (get_user_map/get_common_fuben). get_homeland_cost is implemented here
// because it is one of the 14 land endpoints in the contract; buy_homeland
// was out of the Python port and is implemented here from HomeStoreController.
//
// # Extensions
//
// docs/compat/official-routes.json lists 769 routes; three paths needed by the
// port are not in that table. They are server-side helpers with no official
// action to collide with and are registered under the same /api/v5 prefix:
//
//	POST /api/v5/get_land_info_by_dp   – the Python land module exposes it and
//	                                     the deed/auction panel can query one plot.
//	POST /api/v5/gm_list_employees     – GM "view every servant" panel.
//	POST /api/v5/gm_set_person_trait   – GM trait editor.
//
// # State
//
// All homestead state lives in the role document under a single key,
// "_homeland":
//
//	{
//	  "ver": 3,
//	  "homes": {"<mid>": {
//	      "furniture": [...], "rooms": {...}, "affairs": [...],
//	      "special": [...], "map_extra": {...}, "asks": {...},
//	      "paid": {...}, "furn_paid": {...}, "furn_builtin": {...},
//	      "builtin_removed": {...}, "pr_update": {...},
//	      "is_change_name": "N|Y"
//	  }},
//	  "bids": {"<userid>|<dpId>": {...}},
//	  "closed_auctions": {"<dpId>|<auction start>": {...}},
//	  "on_land": {"dpId": "...", "location": "...", "moved_at": 0, "mid": "..."},
//	  "owned": [...], "storage": {...}, "storage_seq": 0, "tax": {...},
//	  "lists": {"<npcId>|<mid>": {...}}, "employees": [...],
//	  "daily": {...}, "guaikeDaily": {...},
//	  "store": {"day": "2006-01-02", "gen": 0, "cost": 0,
//	            "lists": {"<npcId>": ["<fqId>", ...]}},
//	  "home_names": [...], "address_next": {"<itype>": 0}, "mid_seq": 0,
//	  "log": [...]
//	}
//
// Unknown keys are preserved at the "_homeland", per-home and per-room levels
// when the typed state is written back; the rest of the role document is never
// touched (roledata already preserves every other top-level field and array
// tail). Mutations run inside roledata.Service.Update, so updates for one
// role are serialised and either all of the state change is stored or none of
// it is. dataVer comes from the injected dataver.Counter and is attached to
// object responses; array responses (get_affair_list, save_employee_list,
// get_all_persons, test_homeland/5) carry it on the envelope because the
// client iterates data directly.
//
// The local market reads catalog plot ownership and auctions across the SQLite
// role saves when WithLandDatabase is set. A single server serializes bids,
// claims, refunds, moves and recycling through the role write. One shared
// deadline applies to every bidder. The highest bid reserves the deed until
// the claim window ends. Each losing or expired bid retains its own escrow
// for a refund. Closed auction records preserve the outcome after a deed is
// claimed or the expired winning bid is refunded. Ownership uses the persisted
// account ID and numeric user ID, which two accounts can share.
// Existing duplicate deeds resolve in favor of the bound house, earliest
// recorded acquisition, then the numeric user ID and account ID.
//
// Currency follows the repository's split: yinpiao (and other role
// currencies) are spent/credited inside the same role update through
// roledata; yuanbao is debited from wallet.Ledger before the update and
// refunded if the update fails. No fake success is returned on insufficient
// funds.
//
// # Content
//
// assets/*.json are generated from the client's own Lua tables, not invented:
//
//	home.json    familylist.lua ["家具"] (462), ["普通房间"] (42),
//	             ["特殊房屋"] (26), ["特殊房间类型"], ["大门信息"] (31),
//	             ["对联"] (23), plus familylist itype labels.
//	land.json    familylist.lua ["房屋地皮"] (1088), ["房契模板"] (152) and
//	             mapRoom/fb206..fb209.lua flag1 village rooms (14 per village).
//	houses.json  exact fjId/name/roomType layout per fqId, produced with the
//	             same room layout code as fz_homeland_map.build_user_map
//	             (familytype.lua + 房契模板).
//	person.json  familylist.lua ["人物模板设计"] (124), ["人物类型"] (10),
//	             ["高级门客招募需求"] (49); familyspecial.lua trait/Life/
//	             character/career; Helper.lua + PuRenModel.lua name tables;
//	             mapItemAttr/Items.lua types for the four 珍宝 ids and the
//	             沧浪帖 (menkecard1) type.
//
// get_homeland_cost has no separate expense table: its servant total is summed
// from the hired employees' price/price_unit and its land total is the
// 房屋地皮 cost for the current plot, exactly like homeland_land.py.
//
// # Official PHP calibration
//
// The production PHP controller/model code under
// ARCHIVE/unpacked/game-server-109/fzjh.android.app.production/src is the
// authority. The port was calibrated against HomelandController,
// HomeStoreController, MapController, ClientDataController,
// CkitemsController and DreamController plus modules/Homeland/{Employee,
// EmployeeList, Person, Affair, Room, Furniture, ShenshiReward, Map,
// HomelandBase}. Points calibrated to official behaviour:
//
//   - putin_furniture/remove_furniture require mid/fjId|fid/ver, check
//     hasMapTheUser and the integer version (errcode -1 + data.ver on drift;
//     respond() forwards data on business errors so the client can resync),
//     return furn_info/ver or ver, and never touch the item bag (official
//     leaves furniture accounting to the client).
//   - transform_room requires attr/fjId/mid/point (point > 0), charges point
//     in yinpiao, removes only isInit furniture, regenerates the room's
//     built-in furniture (respecting builtin_removed_items so removed
//     fixtures stay gone) and returns remove_point + specialFurn. All charged
//     homeland write endpoints (transform/upload_map_extra/restore/
//     update_home_attr/buy_homeland/extension/rename/move/store refresh) accept
//     an optional `ver` optimistic lock and keep a 30s request replay cache.
//   - upload_map_extra derives the price server-side from home.json doorcost /
//     couplet cost and rejects unknown ids (官方 PHP 采信客户端 point, 此处为
//     私服加固); collectScore-only updates stay free. upload_furniture_extra
//     merges (not replaces) extra; revamp_room_attr accepts only desc;
//     update_home_attr requires mid, validates rooms, charges cost.value in the
//     requested currency (yuanbao via wallet in the same tx), and persists
//     pr_update.defaultZhongCheng; restore_user_map charges
//     Map::getRestoreHomePoint (10000) and returns remove_point.
//   - get_land_store_list and get_land_info_by_dp expose public auction and
//     ownership data; an auction past its deadline reports state 3 (竞拍截止).
//     query_bidding_info shows the calling role's bid results.
//     bidding_land and get_bidding_land require a house; one active bid per
//     role. Auctions last 86400 seconds and a late bid leaves at least one hour.
//     A bidder pays only the increase over their previous escrow for that
//     plot. get_bidding_land awards the deed to the winning role during the
//     claim window and get_bidding_return_point releases each refund once.
//     move_home_land transfers the house to the owned plot and settles tax
//     on the previous plot. recycle_land releases an eligible owned deed.
//   - Affairs: push_affair checks the home, plot availability, price within
//     [startprice, startprice*2], and absence of an active bid before escrowing
//     a local purchase request. process_affair read/process/other deal_type
//     follows the official switch: affair 2 charges tax, affairs 3/4 charge
//     salary (没有 30 天截断) and add loyalty, affair 5 handles buy requests
//     (accepted ask 不能再取消退款), other affairs are deleted.
//     processPayAffairs charges yinpiao/yuanbao, adds loyalty, clears naoshi,
//     caps salary days at 30 and returns {cost_yinpiao, cost_yuanbao}. Land tax
//     is single-player extension pay_unit=yinpiao (官方 PHP 为 yuanbao, 单机无
//     元宝来源) and is pushed after 5 unpaid days; salary affairs after 7 days.
//     get_affair_list returns all unread/active functional rows before trimming
//     read rows so salary affairs cannot crowd out other requests.
//   - Employees: add_employee requires hid/objId/mid/npcId (hid=0 also needs
//     push_data), rejects a menke before a manager, rejects duplicate 身世 and
//     duplicate non-manager objId, charges price/price_unit and stores
//     pay_base={unit, val: price/14}. get_employee_data/get_all_persons require
//     their params. save_employee_list type1 refuses an existing same-day list;
//     type2 costs 50 yuanbao; the menke npc (mkzmnpc / fb301zm*) consumes one
//     沧浪帖 once per day at list-save time and records the daily open flag
//     (get_employee_list only requires card/room before that flag, add_employee
//     no longer deducts a second card). An empty save list is preserved as an
//     empty list (不再造 1 个候选). add_employee/save_employee_list accept
//     optional ver + 30s replay, and yuanbao charges share the role tx. A
//     same-day list is never regenerated after all candidates are hired.
//     delete_employee removes the person's salary affairs and allows deleting
//     the manager.
//   - Rewards: use_homebw requires mid/prId/bwid/zc_val, bwid must be one of
//     homebw1..4 (官方珍宝表), enforces one treasure reward per servant per day
//     (errcode 3), caps loyalty to the official per-role limit (管家 = 房间数×80,
//     其它默认 4000; errcode 2), consumes one owned treasure and returns
//     bwnum/trait/level_up/defaultZhongCheng.
//     get_guaike_reward requires mid for a menke reward, uses the official
//     3/2 daily limits and 25/40/60 + 30/50/75 reward table, and resets at local
//     midnight. get_shenshi_reward rejects an already-finished task (status 3)
//     and returns the official type 0/1/2/3 shapes (extra, halved pay_base,
//     pay_time, mobanSkill).
//   - get_homeland_cost sums each servant's pay_base and uses calendar-day
//     differences for the bound plot; get_manage_payment uses the same
//     calendar-day rule. get_location_max embeds the four-segment maximum
//     address marks from the official tbl_homeland_location SQL data.
//   - House store: get_house_store_list returns the default yangzhou001 deed
//     plus three weighted offers cached for the day; a refresh charges
//     50/60/…/150 yuanbao. buy_homeland checks the deed, the 户型 and the role
//     name flag, charges the deed cost in yinpiao, allocates the next address
//     mark (location = translateLocation(loc_mark) . loc_sort . "号"), applies
//     the official rebuy shift of furniture/servants, deletes affair_id 1 and
//     returns location/mid/remove_point/mark. rename_home is free on the first
//     call (isChangeName N) and charges the client's point in yuanbao
//     afterwards (isChangeName Y), returning remove_point.
//   - restore_user_map mirrors Map::restoreMap → disposeMap: rebuilds rooms and
//     built-in furniture, keeps non-initial furniture at the door and shifts
//     servants, without touching affairs, 求购 escrow or land.
//   - update_employee_data clamps chat loyalty to the daily limit (official
//     updatePerson); spent does not consume the give counter. update_employee_extra
//     accepts only fjId/stay_room_time/extra for a servant of the requested mid.
//   - Employee wages read the live pay_base (so get_shenshi_reward's halved
//     pay_base affects get_homeland_cost and salary charges), matching official
//     processPayAffairs / getHomelandCost.
//   - add_employee uses client push_data only for hid=0; list hires require the
//     server candidate of today's npc list (state=0, matching npcId). Employee
//     mutations (update/use_homebw/shenshi/guaike/delete) scope lookups by the
//     requested mid via findEmployeeIn.
//   - get_affair_list mirrors Affair::getAffairList: biz_type=3 returns the
//     mailbox (20 rows, newest first); otherwise functional rows (biz_type=1),
//     then my buy requests (affair_id=5), then display rows (biz_type=2).
//   - get_land_store_list.hasLand is "Y" for any bound or stashed (Owned) deed;
//     upload_furniture_extra requires mid ownership; process_affair accepts only
//     deal_type read/process; get_shenshi_reward requires a numeric type.
//   - readRole applies legacy migrations to the returned in-memory state so
//     read-only endpoints see synthesized on_land/merged homes immediately.
//   - Yuanbao debits and 求购 refunds share the role's SQLite transaction
//     (roledata.InTransaction + wallet.DebitInTx/CreditInTx), so a wallet
//     failure rolls the role document back and a save failure rolls the
//     wallet row back.
//
// # Remaining differences / gaps
//
//   - The server still stores homestead state in the role document instead of
//     the official tbl_map_user/tbl_map_room/tbl_room_furniture/tbl_room_person/
//     tbl_affair_list tables. Writes that also move yuanbao use one shared
//     SQLite transaction (roledata.InTransaction + wallet.*InTx); the remaining
//     pure role writes use roledata.Update.
//   - 管家忠诚上限按官方在雇佣管家/扩建房间时写 room_num*80（记在
//     _homeland.guanjia_limit）；旧档无该字段时回退官方默认 4000。
//   - get_land_store_list 仍保留已售 (state 3) 地皮供单机界面查看所有权，
//     官方列表会移除 state 3 行；其余行已按官方截止后置 state 3。
//   - There is no get_user_map generator in this repository. Room ids come
//     from houses.json keyed by Homeland.fq.fqId; upload/extra room links from
//     transform_room are not persisted, and extension_room (out of scope) has
//     no endpoint. mapAppearance/entryRoom are therefore not recomputed.
//   - get_client_data / get_ckitems_list_by_uid / upload_client_data for
//     xuanbingdong/cangyige all use economy `_economy.warehouse` (与
//     beput/outgoing/del 单账); upload_client_data imports through
//     economy.ImportWarehouseItem (idempotent per itemId) and no longer writes
//     legacy _homeland.storage.
//   - test_homeland type 7/8 resolve mid via fq/on_land (dpId fallback retained)
//     and use datime as a seconds offset from the 5-day / 15-day boundary.
//   - get_location_map returns the official-shaped empty list: official reads
//     unbound rows from tbl_map_user by address mark, a public address pool
//     this server does not model.
//   - get_location_max uses the static maximum marks from the shipped SQL;
//     official selects the max state=1 row at runtime.
//   - The 房契商店 address pool is synthetic: marks are allocated in ascending
//     order from the four-segment HomelandBase::$location name table stored in
//     _homeland.address_next, with four city letters per 地皮 itype. The
//     official tbl_homeland_location rows, their surplus count and the
//     putaway-on-failure step are not modelled.
//   - The 房屋打折活动 (homeland_npc_discount) table is not part of the shipped
//     content, so get_house_store_list never returns `discount` and buy_homeland
//     never scales the deed cost (documented in the endpoint table).
//   - rename_home cannot enforce the global name uniqueness of tbl_map_user
//     plus the Redis home-name set: it only rejects names registered in the
//     role's own _homeland.home_names. The official Name::isForbid word table
//     is not embedded here either.
//   - The game logs and the 元宝计划 bookkeeping of the official shop writes
//     (houseshop_refresh_remove_yuanbao, home_buy_house, home_rename_house)
//     are not emitted; the wallet ledger already records the yuanbao debits.
//   - buy_homeland does not model tbl_houses.isdeleted/state (only "deed not
//     found") and has no 开挂/kaigua account flag to reject. The official
//     jobLimit per room type is approximated by one servant per room, and
//     dirMark/rotateTime (getLocationRotateTime) are not stored because the
//     room layouts already come from houses.json.
//   - 求购 supports local offers on available catalog plots. The first
//     successful claim takes the plot. Losing offers can reclaim their escrow.
//     The official player-to-player sale pays the current owner and moves the
//     plot through the public address pool. Those steps require shared maps.
//   - The market reads the current role saves. Replacing a whole role save
//     through an import or upload can replace that role's market history.
//     Yuanbao moves and purchase refunds still use the separate wallet ledger.
//   - The local market uses one server process. Cross-server synchronization
//     and the official scheduled ground-tax reclamation remain outside it.
//   - Affair 13 (New Year visit) reward types, affair 14 dispatch reminders,
//     menke auto-leave and servant trouble timers are not implemented.
//   - use_homebw reads the treasure count from the role item bag instead of the
//     official `hometreasure:<bwid>` Redis hash; get_guaike_reward's limited
//     activityItems are empty because the event config is absent.
//   - settle_overdue_dream 由 dreamworld 实现 (读写同一份 _dreamworld 状态),
//     本模块不再注册该路由。
//   - Employee room-type capacity (HomelandBase jobLimit) is approximated by
//     the house layout and one-occupant-per-room assignment rather than the
//     official per-room-type limit table.
//   - The 陪练 daily counter is _homeland.daily[date].zhao instead of the Redis
//     fzjh:peilian:<uid> hash, and the update_maplist cache only holds the
//     requesting role's home row because the official fzjh:home:maplist:<fbId>
//     hash is global. Both keep the official request/response shapes and
//     midnight reset.
//   - test_add_loyal implements the Employee method its route names; the
//     shipped HomelandController has no addDailyLoyal method, so the official
//     route itself would fatal. test_inherit_affair can only move affair
//     owner/sender ids, and test_inherit_yinpiao is a no-op, because the maps,
//     lands and exchange counters of the official statements belong to other
//     domains or to the role save itself.
//   - The three test backdoors are wrapped in the official test-block guard;
//     app.go passes WithProduction(cfg.IsProduction()), so a production
//     composition root keeps the fzjhtest-only behaviour of the gm module.
package homeland
