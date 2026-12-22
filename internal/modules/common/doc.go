// Package common implements the CommonController endpoints that do not belong
// to a single activity panel: the new lucky box (天缘奇盒) purchase/claim pair,
// the generic reward mailbox (deal_reward), the dungeon-open switch, the
// recharge-plan read model and two internal maintenance routes.
//
// # Official sources
//
//   - src/controller/CommonController.class.php (all seven actions)
//   - src/routes.php /api/v5/{deal_reward,get_config_fuben,buy_luck_box_good,
//     get_luck_box_good,get_spend_info/{action}}
//   - src/service_routes.php /api/service/redis_mysql_cache
//   - src/cron_routes.php /api/process/updatePlanUserData
//   - src/modules/Wishs/LuckBox.php (shelf, purchase, claim)
//   - src/modules/Common/Reward.php (info/receive/rollback)
//   - src/modules/Wishs/SpendPlan.php (getSpendInfo) and
//     src/modules/Wishs/ProcessSpendPlan.php (updatePlanUserData)
//   - fz_api/action_festival.py, activities.py, map_shop.py, fuben_data.py,
//     shop_store.py and misc_extra.py where a Python compatibility contract
//     exists.
//
// # Routes
//
//	| Method | Path | Official action | Go handler | Behaviour |
//	| ------ | ---- | --------------- | ---------- | --------- |
//	| POST | /api/v5/buy_luck_box_good | CommonController::buyLuckBoxGood | Service.BuyLuckBox | Buys one shelf row with the official `rid`; reads `activity_id`, `dataVer`, `currencyVersion`; costs `dis_cost` in `buy_currency` (official config only uses yuanbao); `state` 0→1; buy limit from `maxLimit`; an optional `buy_id`/`trans_id` replays the previous answer instead of charging twice |
//	| POST | /api/v5/deal_reward | CommonController::reward (Reward.php) | Service.DealReward | `action_type` `info`/`receive`/`rollback`; `reward_type` scopes the receipt; validates `reward_data{rid,currency,item}`; grants currencies through the wallet ledger (yuanbao) or the role document, items through the role document; keyed by `reward_type:rid` (or `trans_id`) so receive and rollback replay exactly once |
//	| POST | /api/v5/get_config_fuben | CommonController::getConfigFuben | Service.ConfigFuben | `fbId` required; unknown ids default `status=1` like the official `Options::getOptionValue('config_fuben_open')` fallback; the eight legacy maps that `map.lua` no longer contains (`fb311`..`fb318`) return `status=0` so the client cannot enter a missing map and crash |
//	| POST | /api/v5/get_luck_box_good | CommonController::getLuckBoxGood | Service.GetLuckBox | Claims a purchased row (`state` 1→2); grants `number` of the official `goodsId` into the role bag in the same role-document write as the state change; missing/未购买/已领取 follow the official messages; optional `trans_id` replays |
//	| GET | /api/v5/get_spend_info/{action} | CommonController::getSpendInfo | Service.SpendInfo | `action` must be one of the explicit recharge-plan keys in `assets/spend.json`; returns the official hash shape (`spend_yuanbao`, numeric tier keys, `is_update_to_20000`) with `dataVer` added by the responder |
//	| GET | /api/service/redis_mysql_cache | CommonController::redisMysqlCache | Module.handleRedisCache | Internal route: answers only when internal routes are explicitly enabled; read-only acknowledgement, it never flushes or rewrites a cache |
//	| POST | /api/process/updatePlanUserData | CommonController::updatePlanUserData | Service.UpdatePlanUserData | Internal route with the official plain-JSON body (`userid`, `cid`, `spend_val`, `channel`, optional `act_key`); adds to `spend_yuanbao` and advances reached tiers to state 1; optional `trans_id` makes retries idempotent |
//
// The official `get_luck_box_list` stays in the activity module. Lucky-box
// receipts, idempotency keys and purchase counters live in `_common`; when the
// activity shelf already exists under `_activity.luckbox.activities`, the
// purchase/claim state is mirrored back so `get_luck_box_list` renders the same
// rows. When no shelf exists yet (for example a module-only test, or a client
// that skipped the list call), a deterministic shelf is rolled from a small
// embedded official-contract sample (two activities, a handful of real prize
// rows) so the two purchase endpoints have a defined local contract without
// copying the full 670-row prize table. An activity or rid outside that sample
// fails exactly like the official server ("活动不存在或配置错误" / "参数错误");
// the activity module's shelf remains authoritative whenever it exists.
//
// # State
//
// Everything is stored as a JSON string in the role document under `_common`
// (see state.go). No table or migration is added:
//
//	_common {
//	  version,
//	  luckbox{activityID{rows[],discount,buy_times,refresh_times,day,
//	                   buys{buyID:payload},claims{transID:payload}}},
//	  rewards{receiptKey{payload,entries,rolledBack,at}},
//	  spend{action{spend_yuanbao,claims{tier:state}}},
//	  spendSeen{transID:action}
//	}
//
// Role-document writes go through roledata.Update, so a purchase debit and the
// row state change cannot interleave with another writer. Yuanbao lives in the
// wallet ledger; all other currencies and items live in the role document, so
// a claim and its state transition are committed by the same save. A ledger
// debit followed by a failed role save is refunded with a bounded error log.
//
// # Internal routes
//
// `/api/service/redis_mysql_cache` and `/api/process/updatePlanUserData` are
// server-to-server routes in the official code. They are disabled by default:
// with internal routes off both answer a plain 404, exactly like a route that
// the official production server does not expose. They are enabled only by the
// composition root through WithInternalRoutes/EnableInternal (or the explicit
// FF_COMMON_INTERNAL=1 local/test environment variable); when enabled they do
// not read `uuid`/`userid` identity headers or an encrypted client body.
// redis_mysql_cache is a read-only acknowledgement and can never delete or
// flush a cache.
//
// # Known gaps
//
//   - DealReward has no Python handler in fz_api; the contract follows
//     Reward.php and the official action_type values. Rewards are granted
//     directly to the role document (and the wallet for yuanbao) instead of
//     going through the admin/channel reward tables, because this service has
//     no reward tables and must not add SQL.
//   - Lucky-box claims ignore the official "bag cap → mail" branch: the item
//     is added to the role bag without a cap, so no mail fallback is needed.
//   - updatePlanUserData updates one action (default totalPay1, override with
//     act_key) rather than every open pay activity in pay_activity_conf, since
//     that admin option table is not part of this repository.
//
// # Logging
//
// Failures log the route and a truncated error only; request payloads,
// currencies and account ids are never written to the log.
package common
