// Package homeland implements the 45 client-facing homeland endpoints: 42
// ported from fz_api/homeland_furniture.py (15), homeland_land.py (14),
// homeland_life.py (1) and homeland_person.py (12), plus the three 房契商店
// endpoints of the PHP HomeStoreController (get_house_store_list,
// buy_homeland, rename_home).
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
// Land / bidding / locations / dreams (14):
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
//	POST /api/v5/settle_overdue_dream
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
//     hasMapTheUser and the integer version (errcode -1 + data.ver on drift),
//     return furn_info/ver or ver, and never touch the item bag (official
//     leaves furniture accounting to the client).
//   - transform_room requires attr/fjId/mid/point (point > 0), charges point
//     in yinpiao, removes only isInit furniture, regenerates the room's
//     built-in furniture and returns remove_point + specialFurn.
//   - upload_map_extra requires attr/mid/point (>= 0), charges point and
//     merges attr; upload_furniture_extra merges (not replaces) extra;
//     revamp_room_attr accepts only desc; update_home_attr requires mid,
//     validates rooms and charges cost.value in yinpiao; restore_user_map
//     charges Map::getRestoreHomePoint (10000) and returns remove_point.
//   - Land: get_land_store_list/bidding_land/get_bidding_land/
//     get_bidding_return_point/move_home_land/recycle_land use the official
//     parameter checks and messages. Auctions are one active bid per user,
//     need a house and no pending 求购, use a 86400s window (extended by 3600s
//     in the last hour), charge only the price difference and return
//     remove_point/surplusTime. Claiming needs the auction to be over and the
//     user to be the high bidder. move_home_land charges the old plot's
//     unpaid yuanbao tax and returns add_yinpiao/remove_yuanbao.
//   - Affairs: push_affair requires affair_id/userid/affair_val/biz_type and
//     the 求购 guards (mid, from_id == uid, no active bid, hired manager).
//     process_affair read/process/other deal_type follows the official switch:
//     affair 2 charges yuanbao tax, affairs 3/4 charge salary and add loyalty,
//     affair 5 handles buy requests, other affairs are deleted. processPayAffairs
//     charges yinpiao/yuanbao, adds loyalty, clears naoshi and returns
//     {cost_yinpiao, cost_yuanbao}. Land tax is pay_unit=yuanbao and is pushed
//     after 5 unpaid days; salary affairs are pushed after 7 days.
//   - Employees: add_employee requires hid/objId/mid/npcId (hid=0 also needs
//     push_data), rejects a menke before a manager, rejects duplicate 身世 and
//     duplicate non-manager objId, charges price/price_unit and stores
//     pay_base={unit, val: price/14}. get_employee_data/get_all_persons require
//     their params. save_employee_list type1 refuses an existing same-day list;
//     type2 costs 50 yuanbao; the menke npc (mkzmnpc) consumes one 沧浪帖.
//     delete_employee removes the person's salary affairs and (like the
//     official server, which trusts the client UI) allows deleting the manager.
//   - Rewards: use_homebw requires mid/prId/bwid/zc_val, enforces one treasure
//     reward per servant per day (errcode 3), caps loyalty (errcode 2), consumes
//     one owned treasure and returns bwnum/trait/level_up/defaultZhongCheng.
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
//
// # Remaining differences / gaps
//
//   - The server still stores homestead state in the role document instead of
//     the official tbl_map_user/tbl_map_room/tbl_room_furniture/tbl_room_person/
//     tbl_affair_list tables. All writes are atomic per role through
//     roledata.Update; yuanbao wallet debits are the one cross-store step,
//     because the wallet ledger cannot share the role transaction (the economy
//     module has the same constraint).
//   - There is no get_user_map generator in this repository. Room ids come
//     from houses.json keyed by Homeland.fq.fqId; upload/extra room links from
//     transform_room are not persisted, and extension_room (out of scope) has
//     no endpoint. mapAppearance/entryRoom are therefore not recomputed.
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
//   - 求购 settlement is simplified to claim/refund state transitions; the
//     official admitBusiness also pays the owner's outstanding land tax and
//     moves the plot through the public address pool.
//   - Affair 13 (New Year visit) reward types, affair 14 dispatch reminders,
//     menke auto-leave and servant trouble timers are not implemented.
//   - use_homebw reads the treasure count from the role item bag instead of the
//     official `hometreasure:<bwid>` Redis hash; get_guaike_reward's limited
//     activityItems are empty because the event config is absent.
//   - settle_overdue_dream has no dream-layer store: an empty body returns
//     errcode 1, and without a stored dream it returns errcode 2 with the
//     official "没有未结算的过期梦境" message.
//   - Employee room-type capacity (HomelandBase jobLimit) is approximated by
//     the house layout and one-occupant-per-room assignment rather than the
//     official per-room-type limit table.
package homeland
