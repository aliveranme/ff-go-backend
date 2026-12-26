// Package worldmap implements the nine MapController endpoints that back the
// client's user map, house/land info, 公共副本 list, 家园开关 and 房屋升级 flows:
//
//	POST /api/v5/get_all_rooms
//	POST /api/v5/get_common_fuben
//	POST /api/v5/get_home_switch
//	POST /api/v5/get_house_info
//	POST /api/v5/get_land_info
//	POST /api/v5/get_user_map
//	POST /api/v5/query_home_switch
//	POST /api/v5/test_remove_jiaju   (routes.php test block)
//	POST /api/v5/upgrande_user_map
//
// Methods and paths are copied from docs/compat/official-routes.json and
// routes.php. Behaviour is calibrated against
// ARCHIVE/unpacked/game-server-109/fzjh.android.app.production/src/controller/
// MapController.class.php and modules/Homeland/{Map, Room, Person, Furniture,
// Affair, HomelandBase} plus System/{SystemFuben, SystemHouse, SystemHuxing}.
//
// # Endpoint table
//
//	| endpoint | official method | rule | test | gap |
//	| --- | --- | --- | --- | --- |
//	| POST /api/v5/get_all_rooms | MapController::getAllRoomsByType → Room::getAllRoomsByType | mid + room_type required (else "invalid param"); returns the role home's rooms of that roomType as a top-level array with dataVer; deleted/transformed rooms and the layout links come from the same client tables get_user_map uses | TestAllRooms | only the role's own mid is modelled (official selects tbl_map_room by mid without an ownership check); rid is reported as 0 because there is no room table |
//	| POST /api/v5/get_common_fuben | MapController::getCommonFuben → SystemFuben::verifyFuben + Map::{getMapList,getMapListByFbId} | fbId required; must exist in tbl_fuben (57 ids, else "副本不存在"); returns {usermap:[{mid,uid,name,desc,entryRoom,dpRoomId,dpId}]} for isbind=Y homes; the Redis `fzjh:homeland:mapList:<fbId>` cache is represented by _map.map_list | TestUserMapBoundCacheAndCommonFuben | only the current role's bound home can be listed (no server-wide role scan); the cache has no TTL/update_maplist invalidation; dpRoomId is empty because the per-plot 房屋地皮 row is not embedded |
//	| POST /api/v5/get_home_switch | MapController::getHomeSwitch → Map::{getHomeTch,addHomeTch} | first call creates the options row (switchs=1) and adds the 1250 yinpiao 家园开启福利; a repeat call fails with "不允许重复开启家园" | TestHomeSwitch | tbl_homeland_options lives in the role document (_map.home_switch), not SQL; game log add_yinpiao_openHomeland is not written |
//	| POST /api/v5/get_house_info | MapController::getHouseInfo → Map::getHouseUserMap + HomelandBase::convertMark | requires an owned home (else "您还没有房子"); data = mid,fbId,location,fqId,dpId,name,loc_mark(numbers),loc_sort,person; person is true when a guanjia001 employee is assigned | TestUserMapAndHouseInfo, TestHouseAndLandInfo | fbId is derived from the dpId city prefix (fb10/fb15/fb20/fb25); person checks `_homeland.employees` instead of tbl_room_person |
//	| POST /api/v5/get_land_info | MapController::getLandsInfo → Map::getLandUserMap | lists owned-but-unbound plots whose purchase is within 3*86400s, each {dpId,create_time,now_time}; no rows returns [] | TestHouseAndLandInfo | create_time is the homeland auction claim_time (no tbl_user_land row); a plot owned without a claimed bid record is filtered out because its purchase time is unknown |
//	| POST /api/v5/get_user_map | MapController::getUserMap, Map::{getUserMap,verifyMap,getUser,hasBindMapLand,isHasMapListCache,addMapListCache}, Room/Person/Furniture getters, Affair::getBuyBusinessAffairPrice | userid+mid numeric (else "参数错误"); own map only (else "用户副本异常！"); unknown mid/deed/build failure → complete minimal valid map (屋外+卧室, empty furniture/persons) and warn log (G2-155); roomfurniture/roomperson filter fjId to the emitted room set (G1-66/G7-407); data = owner,usermap,maproom,roomfurniture,roomperson,ver,affair_count; usermap drops isdeleted/state and converts loc_mark; a bound home fills _map.map_list | TestUserMapAndHouseInfo, TestUserMapRoomFilteringDropsDanglingFurnitureAndPersons, TestUserMapBoundCacheAndCommonFuben, TestUpgradeUserMap | cross-account visits (same cid) are impossible in this single-role build; no kaigua flag; HomelandVersion furniture rollback is absent (ver is only echoed); employee timers and expiry cleanup are not run; BGM/mapAppearance/mapAppearanceIndex stay empty unless already stored on Homeland.fq |
//	| POST /api/v5/query_home_switch | MapController::setHomeSwitch → Map::setHomeTch | istch must be present (else "参数错误"); the options row must exist (else "家园未开启，不允许家园开关操作"); stores the trimmed istch and replies errcode 0 + errmsg "操作成功" | TestHomeSwitch | the official controller does not validate 1/2 either; update_time is kept in _map.home_switch |
//	| POST /api/v5/test_remove_jiaju | MapController::testRomoveJiaju | routes.php test gate: allowed when !is_production() or the uuid header contains "fzjhtest", otherwise plain 404; action must be upSurplus/remove; upSurplus records fzjh:homeland:surplus[dpId]=time and returns errcode 0; remove mirrors the empty PHP branch and fails with "something wrong" | TestTestRemoveJiajuGate | the Redis surplus hash is represented by _map.surplus; the `remove` action is unimplemented upstream and intentionally fails |
//	| POST /api/v5/upgrande_user_map | MapController::upgradeUserHome → Map::{upgradeMap,disposeMap,generateShiftMapUpdateSql,generateShiftFurnUpdateSql,generateFurnitureInsertSql} | mid/new_fqId and yinpiao_num>0 required; home must belong to the role ("少侠，此副本异常"); new_fqId must be in the old deed's levelid and yinpiao_num >= levelcost (else "房屋无法升级，请联系客服！"); deed and 户型 must exist; balance must cover yinpiao_num (else "少侠，请攒足银票再来吧！"); charges yinpiao, replaces rooms with the new layout, deletes old initial furniture, re-seeds the new initial furniture, moves player furniture and servants to the new door, resets room overrides, updates Homeland.fq.fqId and bumps _homeland.ver; data = {remove_point} | TestUpgradeUserMap, TestUpgradeRejections | no HomelandVersion rollback entry; dirMark rotation (land/getLocationRotateTime) is not applied to the new layout; levelloyal is not checked; the map-list cache row is refreshed only for plots already present |
//
// # State
//
// The map itself is not duplicated. get_user_map/get_all_rooms/get_house_info
// render from the role's Homeland.fq and the homeland module's `_homeland`
// object; upgrade mutates those same objects in place (rooms/furniture/
// furn_builtin/furn_paid/builtin_removed and `ver`) so furniture ids, money
// and servants keep a single source of truth. This package owns only `_map`:
//
//	{
//	  "home_switch": {"switchs": "1", "create_time": 0, "update_time": 0},
//	  "surplus": {"<dpId>": 0},
//	  "map_list": {"<fbId>": {"<dpId>": {
//	      "mid": "1", "uid": 42, "name": "普通房屋", "desc": "...",
//	      "entryRoom": "fb319_01", "dpRoomId": "", "dpId": "yangzhou057"}}}
//	}
//
// Unknown `_map` keys are preserved when the typed state is written back.
// yinpiao is a roledata currency: the open gift and the upgrade charge happen
// inside the same roledata.Update as the state change. No new money, item or
// furniture table is introduced; every mutating response carries a fresh
// dataVer from the injected dataver.Counter.
//
// # Content
//
// assets/*.json are derived from the client's own Lua tables (familylist.lua,
// familytype.lua, 房契模板, 房屋地皮) and are deliberately smaller than the
// homeland bundle:
//
//	houses.json    the 11 distinct 户型 layouts (hxId → rooms/links). All 152
//	               fqIds share one of them, so layouts are keyed by hxId.
//	rooms.json     68 普通房间/特殊房屋 rows: name/desc/limit/neizhiitem.
//	furniture.json 462 家具 names/itypes/special flags.
//	deeds.json     152 房契模板 rows: hxId, levelcost, levelid, typedsc, name.
//	jobs.json      10 人物类型 → roomtyPe assignments for the servant shift.
//	fuben.json     the 57 fbId values of tbl_fuben.
//
// 房屋地皮 is represented by the four city prefixes of that table
// (yangzhou→fb10, suzhou→fb15, xiangyang→fb20, changan→fb25); per-plot
// dirMark/dpRoomId are not embedded and are reported as zero/empty.
//
// # Known gaps
//
//   - There is no tbl_map_user/tbl_map_room/tbl_room_furniture/tbl_room_person
//     SQL model; the role document is the only store. Consequently a
//     get_common_fuben list can only contain this role's home, and my/same-cid
//     visits to another account's home are rejected with the official
//     "用户副本异常！".
//   - Map::getMapList's Redis cache and Map::addMapListCache are represented
//     by _map.map_list. There is no update_maplist endpoint in this ticket, so
//     the cache is refreshed only by the flows implemented here (a later
//     upgrade rewrites an existing row).
//   - get_user_map does not run Affair::deleteFuncExpiredAffair (ground
//     reclamation, salary removal, expired 求购 refusal) nor
//     Employee::{menkeAutoLeave,addDailyLoyal,checkPersonNaoshi}; those timers
//     remain in the homeland module's process/affair endpoints.
//   - Reading UserMap never writes the role document on the fallback path;
//     dangling furniture/persons are skipped in the response, not relocated.
//   - HomelandVersion::rollBack is not ported: the client's `ver` argument is
//     accepted but not compared/rolled back; data.ver is the integer
//     `_homeland.ver` the other homeland endpoints already use.
//   - RedisCache::checkUserIsKaigua has no equivalent flag, so banned-account
//     messages are not reproduced.
//   - The 房屋升级 dirMark rotation, levelloyal requirement and the
//     add_game_log('home_dispose_map_1') audit line are not implemented.
//   - get_land_info cannot see a re-bought plot whose auction bid record was
//     deleted before the claim; only claimed bids carry a purchase timestamp.
package worldmap
