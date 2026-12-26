// Package meridian implements the hidden-meridian (经脉) and insight (顿悟)
// domains of the official client.
//
// # Endpoints
//
// Hidden meridian (HiddenMeridianController / HiddenMeridianEvent):
//
//	GET  /api/v5/get_hidden_meridian_info
//	POST /api/v5/unlock_hidden_meridian_gems
//	POST /api/v5/start_thoroughfare_vessel
//	POST /api/v5/finish_thoroughfare_vessel
//	POST /api/v5/cancel_thoroughfare_vessel
//	POST /api/v5/accelerate_thoroughfare_vessel
//	POST /api/v5/start_break_through_realm
//	POST /api/v5/finish_break_through_realm
//	POST /api/v5/cancel_break_through_realm
//	POST /api/v5/accelerate_break_through_realm
//	POST /api/v5/execute_sectGuidance
//	POST /api/v5/get_sectGuidance_info
//
// Practice (XiuLianController / LianGongController):
//
//	POST /api/v5/xiuLianStart, xiuLianFinish, xiuLianUseXingGongSan
//	POST /api/v5/lianGongStart, lianGongFinish, lianGongUseXingGongSan
//	POST /api/v5/getXiuLianState, getXiuLianData
//	POST /api/v5/getLianGongState, getLianGongData
//
// Insight (InsightSystemController):
//
//	POST /api/v5/get_insight_data
//	POST /api/v5/start_insight
//	POST /api/v5/cancel_insight
//	POST /api/v5/complete_insight
//	POST /api/v5/execute_fuse
//	POST /api/v5/advance_insight_realm
//
// Methods and paths come verbatim from docs/compat/official-routes.json.
//
// # State
//
// Everything lives in the role document (roledata.Update), so it travels with
// the character:
//
//	_meridian               server state for the hidden-meridian domain (JSON string)
//	_insight                server state for the insight domain (JSON string)
//	hiddenMeridianData      client-shaped mirror of _meridian, rewritten on every
//	                        mutation so a relog/relogin sees the same progress
//	                        (client HiddenMeridianSystem:initSysData reads it)
//
// When _meridian is missing but the client mirror carries progress (a save
// imported from the Python server or an older build), the mirror seeds the
// server state once; _meridian wins afterwards.
//
// Resource items and currencies are not mirrored: 养真丹 (ygpill) is spent and
// read through economy.Service as an item, and table resources
// (dmartial/amartial/bmartial/cmartial) and 尘世感悟 (meditateenergy) go through
// economy.Service as role currencies. Nothing is charged without the balance to
// pay for it, and no chart/acupoint/link/realm operation succeeds for an id the
// embedded tables do not know.
//
// # Content
//
// The module embeds the versioned meridian.json and insight.json tables in
// its assets directory. Builds and tests consume these repository files.
//
// # Deliberate gaps and caveats
//
//   - Meridian imprintings (client talent pages, m_meridianImprintings) have no
//     server endpoint: the client opens pages and places imprints itself and
//     only the save upload carries the result. The package still ships the
//     normalization/score/reconcile helpers (imprintings.go) so the save path
//     can repair legacy shapes and reject rollback of a newer snapshot.
//     Opening a page/slot is therefore a client operation; the server validates
//     and preserves the resulting page list.
//   - Sect guidance counts (2 per week, 3600 s each) are not configured in the
//     client tables; the constants follow the Python server and the client
//     default. The request's familyId is accepted but unused: this backend has
//     no family module and the official count is per role, not per family.
//   - Practice (修炼/练功) experience is settled from the client's actionData,
//     exactly like the official XiuLianSystem: the server records the session,
//     replays the last result for a repeated requestId and reports effective
//     time, but does not recompute the client's experience formula.
//   - Paying happens before the state update (economy and roledata are separate
//     transactions). A failed update refunds the item/currency; a crash between
//     the two can lose the payment but never grants unpaid progress.
//   - Repeating start_thoroughfare_vessel / start_break_through_realm for the
//     event that is already running is treated as a lost-response retry and
//     does not charge again.
//   - Repeating finish_thoroughfare_vessel / finish_break_through_realm after
//     a lost response is accepted only when the same target is already
//     completed (vessel retries are scoped to the current chart); the response
//     reports the current version without charging or bumping it again.
//   - accelerate_* with cost 0 is an honest no-op; a cost above the remaining
//     time or pill balance is capped and only the used amount is charged.
//   - The client's `version` field is treated as an opaque replay token, not an
//     optimistic lock: role writes are already serialized and every mutation
//     returns the authoritative version. A stale version therefore cannot
//     overwrite newer progress, but it is not rejected outright.
//   - A client save upload replaces the whole role document, so it must keep
//     the server-owned _meridian / _insight keys (same caveat as other modules
//     that store state in the role document). Without them, hidden-meridian
//     progress is re-seeded from the client's hiddenMeridianData mirror and
//     insight realm/weekly counters restart from their defaults.
//   - start_insight / cancel_insight replay the last successful response within
//     60s for the same signature (zhaoId+costs, zhaoId), complete_insight keeps
//     a 60s tombstone to replay addZhaoExp, execute_fuse replays the same
//     fuseCost signature for 10s and advance_insight_realm replays for 10s;
//     advance pre-checks every upgradeCost and UpdateCurrencies applies all
//     deltas atomically (no partial multi-currency deduction).
//
// # 审计修复补充 (G2-148 / G7-328 / G7-359 / G7-445)
//
//   - 天赋印记镜像改存 server-owned 的 _meridian.imprintMirror（保留读取旧
//     _meridianImprintMirror 兼容）；hidden 状态读取/写入与 get_hidden_meridian_info
//     会自动按镜像修复被上传抹掉的 m_meridianImprintings 并落盘；SyncImprintings
//     仍是显式 authoritative 入口。saves 上传/登录投影的接线仍待对应域。
//   - 修炼/练功开始前校验心神/笃志并经注入的 fist.Service 扣减，结束按发起时
//     消耗封顶返还；requestId 重放不重复返还；开始失败回滚已扣笃志。
//   - 境界晋升指定武学匹配按逗号/#拆分 wxclassify token，总数排除基本功/自创，
//     分组只统计普通武学（排除门派/知识类），修复快意剑法/一刀流等复合分类。
//   - finish_thoroughfare_vessel / finish_break_through_realm 校验当前时间到达
//     FinishTime（2 秒容差）；start/finish 破境要求当前玄脉图窍关全通且非最高层。
package meridian
