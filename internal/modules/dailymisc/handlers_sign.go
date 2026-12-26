package dailymisc

import (
	"encoding/json"
	"math/rand/v2"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// 签到赛季没有后台 tbl_sign 表可读, 用官方实测赛季做锚点:
// 2026-10-21 起 49 天一季, seasonId 75 起单调递增。
const (
	signSeasonAnchor  = "2026-10-21"
	signSeasonBaseID  = int64(75)
	signSeasonDays    = 49
	signPreviousPrice = int64(20)
	// 官方 addYinpiao: 25 + rand(10,30) => 35..55。
	signYinpiaoBase   = int64(35)
	signYinpiaoSpread = 20
)

// signRewardItems 是官方 SignController::$reward 的 49 个日期奖励 item_id
// (7 组 × 7 天)。index 是 signDate 相对 beginDate 的天数。
var signRewardItems = []string{
	"qiandao1", "qiandao2y", "qiandao1", "qiandao4", "qiandao1", "qiandao1", "qiandao7",
	"qiandao8", "qiandao9y", "qiandao8", "qiandao11", "qiandao8", "qiandao8", "qiandao14",
	"qiandao15", "qiandao16y", "qiandao15", "qiandao18", "qiandao15", "qiandao15", "qiandao21",
	"qiandao22", "qiandao23y", "qiandao22", "qiandao25", "qiandao22", "qiandao22", "qiandao28",
	"qiandao29", "qiandao30y", "qiandao29", "qiandao32", "qiandao29", "qiandao29", "qiandao35",
	"qiandao36", "qiandao37y", "qiandao36", "qiandao39", "qiandao36", "qiandao36", "qiandao42",
	"qiandao43", "qiandao44y", "qiandao43", "qiandao46", "qiandao43", "qiandao43", "qiandao49",
}

// signYuanbao 是官方 SignController::$config: 签到 item_id → 元宝数。
var signYuanbao = map[string]int64{
	"qiandao2y":  30,
	"qiandao9y":  35,
	"qiandao16y": 40,
	"qiandao23y": 45,
	"qiandao30y": 50,
	"qiandao37y": 60,
	"qiandao44y": 70,
}

// signSeasonAt 返回当前签到赛季 (seasonId/beginDate/endDate/begin)。
func signSeasonAt(now time.Time) (int64, string, string, time.Time) {
	anchor, err := time.ParseInLocation("2006-01-02", signSeasonAnchor, now.Location())
	if err != nil {
		anchor = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	days := int(today.Sub(anchor).Hours() / 24)
	if days < 0 {
		days = 0
	}
	offset := days / signSeasonDays
	begin := anchor.AddDate(0, 0, offset*signSeasonDays)
	end := begin.AddDate(0, 0, signSeasonDays-1)
	return signSeasonBaseID + int64(offset), begin.Format("20060102"), end.Format("20060102"), begin
}

// parseSignDate 严格校验官方 8 位日期。
func parseSignDate(raw string, loc *time.Location) (time.Time, bool) {
	if len(raw) != 8 {
		return time.Time{}, false
	}
	for _, ch := range raw {
		if ch < '0' || ch > '9' {
			return time.Time{}, false
		}
	}
	parsed, err := time.ParseInLocation("20060102", raw, loc)
	if err != nil {
		return time.Time{}, false
	}
	return parsed, true
}

// signDayOffset 返回 date 相对赛季开始的天数。
func signDayOffset(begin, date time.Time) int64 {
	return int64(date.Sub(begin).Hours() / 24)
}

// signPrizeID 复现官方 getRewardPrizeId: 15 天或 30 的整数倍。
func signPrizeID(total int64) int64 {
	if total <= 0 {
		return 0
	}
	if total <= 15 && total%15 == 0 {
		return total
	}
	if total%30 == 0 {
		return total
	}
	return 0
}

// addSignExtraPrize 在累计天数命中档位时补一条待领奖励。
func (st *state) addSignExtraPrize(total int64, at int64) {
	prize := signPrizeID(total)
	if prize <= 0 {
		return
	}
	for _, row := range st.Sign.Extra {
		if row.PrizeID == prize {
			return
		}
	}
	st.Sign.Extra = append(st.Sign.Extra, signExtraPrize{PrizeID: prize, At: at})
}

// signPrizeList 复现官方 getHistoryPrizeList:
// 有未领档位时按创建顺序全给, prizeId 取第一个; 否则 prizeId 为下一档。
func (st *state) signPrizeList() ([]int64, int64) {
	list := make([]int64, 0, len(st.Sign.Extra))
	for _, row := range st.Sign.Extra {
		if !row.IsGet {
			list = append(list, row.PrizeID)
		}
	}
	if len(list) > 0 {
		return list, list[0]
	}
	var last int64
	for _, row := range st.Sign.Extra {
		if row.IsGet && row.PrizeID > last {
			last = row.PrizeID
		}
	}
	switch {
	case last == 0:
		return list, 15
	case last == 15:
		return list, 30
	default:
		return list, last + 30
	}
}

// signedDates 返回本赛季已签日期 (升序, 官方按 sign_date ASC)。
func (st *state) signedDates(season int64) []string {
	out := make([]string, 0, len(st.Sign.Signed))
	for _, row := range st.Sign.Signed {
		if row.Season == season {
			out = append(out, row.Date)
		}
	}
	sort.Strings(out)
	return out
}

func signKey(season int64, date string) string {
	return strconv.FormatInt(season, 10) + ":" + date
}

// decodeSignPayload 解出 trans_id 回放的应答。
func decodeSignPayload(raw string) map[string]any {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return nil
	}
	return payload
}

func encodeSignPayload(payload map[string]any) string {
	raw, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	return string(raw)
}

// handleSignList 实现 GET /api/v5/get_sign_list
// (SignController::getSignList)。data 就是客户端 SignInLayer 的 __markData。
func (m *Module) handleSignList(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.view(c, func(role *roledata.Role, st *state) (any, error) {
			seasonID, beginDate, endDate, _ := signSeasonAt(m.now())
			prizeList, prizeID := st.signPrizeList()
			list := make([]any, 0, len(prizeList))
			for _, id := range prizeList {
				list = append(list, id)
			}
			return map[string]any{
				"beginDate":        beginDate,
				"endDate":          endDate,
				"seasonId":         seasonID,
				"signedList":       st.signedDates(seasonID),
				"historySignCount": int64(len(st.Sign.Signed)),
				"prizeList":        list,
				"prizeId":          prizeID,
				"yuanbao":          signPreviousPrice,
				"createDate":       roleCreateDate(role),
				"dataVer":          m.nextDataVer(),
			}, nil
		})
	})
}

// handleSignPrize 实现 POST /api/v5/get_sign_prize
// (SignController::getSignPrize)。date 早于今天时按补签扣 20 元宝;
// 同一 trans_id 重试原样回放, 不重复签到/发奖。
func (m *Module) handleSignPrize(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		transID := strings.TrimSpace(c.text("trans_id", ""))
		date := strings.TrimSpace(c.text("date", ""))
		itemID := strings.TrimSpace(c.text("item_id", ""))
		isHomeland := strings.TrimSpace(c.text("is_homeland", ""))
		if transID == "" || date == "" || itemID == "" {
			return nil, fail("invalid date or trans_id param")
		}
		now := m.now()
		signDate, ok := parseSignDate(date, now.Location())
		if !ok {
			return nil, fail("invalid date or trans_id param")
		}
		seasonID, beginDate, endDate, begin := signSeasonAt(now)
		today := now.Format("20060102")
		result, err := m.mutate(c, func(role *roledata.Role, st *state) (any, error) {
			if claim, exists := st.Sign.Claims[transID]; exists {
				if payload := decodeSignPayload(claim.Payload); payload != nil {
					return payload, nil
				}
			}
			key := signKey(seasonID, date)
			if _, signed := st.Sign.Signed[key]; signed {
				return nil, newFail(3, "每天只能签到一次，"+date+" 已经签过到.")
			}
			if date < beginDate || date > endDate {
				return nil, newFail(5, "不在签到周期以内,无法签到")
			}
			if date > today {
				return nil, newFail(4, "签到还未开始")
			}
			offset := signDayOffset(begin, signDate)
			if offset < 0 || offset >= int64(len(signRewardItems)) || signRewardItems[offset] != itemID {
				return nil, newFail(6, "当前签到奖励异常")
			}
			yuanbao := int64(0)
			if date < today {
				balance, err := m.walletBalance(c.ctx, c.account, c.userID)
				if err != nil {
					return nil, err
				}
				if balance < signPreviousPrice || m.ledger == nil {
					return nil, newFail(5, "补签需缴纳20元宝,请充值后再补签。")
				}
				if _, err := m.ledger.Debit(c.ctx, walletEntry(c, "dailymisc:sign:resign:"+
					roleBucket(c.userID)+":"+date, signPreviousPrice, "签到补签")); err != nil {
					return nil, newFail(5, "补签需缴纳20元宝,请充值后再补签。")
				}
			}
			signType := int64(1)
			if date < today {
				signType = 2
			}
			st.Sign.Signed[key] = signEntry{
				Season: seasonID,
				Date:   date,
				Type:   signType,
				Item:   itemID,
				Trans:  transID,
				At:     m.unix(),
			}
			st.addSignExtraPrize(int64(len(st.Sign.Signed)), m.unix())
			if amount := signYuanbao[itemID]; amount > 0 {
				if _, err := m.creditYuanbao(c.ctx, c.account, c.userID, amount,
					"dailymisc:sign:yuanbao:"+roleBucket(c.userID)+":"+date, "签到奖励"); err != nil {
					return nil, err
				}
				yuanbao = amount
			}
			yinpiao := int64(0)
			// 官方: isopen_home=='1' && 玩家确有家园 && 签到日不早于家园/角色创建日。
			if isHomeland == "1" && hasHomeland(role) && signDateAllowed(role, date) {
				yinpiao = signYinpiaoBase + rand.Int64N(signYinpiaoSpread+1)
				if _, err := role.AddCurrency("yinpiao", yinpiao, 0); err != nil {
					return nil, err
				}
			}
			payload := map[string]any{
				"yinpiao":     yinpiao,
				"yuanbao":     yuanbao,
				"daily_point": int64(0),
			}
			st.Sign.Claims[transID] = signClaim{
				Season:  seasonID,
				Date:    date,
				Item:    itemID,
				Payload: encodeSignPayload(payload),
				At:      m.unix(),
			}
			return payload, nil
		})
		if err != nil {
			return nil, err
		}
		return withDataVer(result, m.nextDataVer()), nil
	})
}

// handleSignHistoryPrize 实现 POST /api/v5/get_sign_history_prize
// (SignController::getSignHistoryPrize)。官方只把 tbl_sign_extra_prize
// 对应行置 is_get=Y, 奖励内容由客户端按 prize_id 展示。
func (m *Module) handleSignHistoryPrize(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		transID := strings.TrimSpace(c.text("trans_id", ""))
		prizeID := c.integer("prize_id", 0)
		if transID == "" || prizeID <= 0 {
			return nil, newFail(3, "invalid prizeid or transid")
		}
		result, err := m.mutate(c, func(_ *roledata.Role, st *state) (any, error) {
			if claim, exists := st.Sign.Claims[transID]; exists {
				if payload := decodeSignPayload(claim.Payload); payload != nil {
					return payload, nil
				}
				return map[string]any{}, nil
			}
			for index := range st.Sign.Extra {
				row := &st.Sign.Extra[index]
				if row.PrizeID != prizeID || row.IsGet {
					continue
				}
				row.IsGet = true
				row.Trans = transID
				row.TryCount++
				row.At = m.unix()
				payload := map[string]any{}
				st.Sign.Claims[transID] = signClaim{
					Item:    "prize:" + strconv.FormatInt(prizeID, 10),
					Payload: encodeSignPayload(payload),
					At:      m.unix(),
				}
				return payload, nil
			}
			return nil, fail("你没有额外签到奖励记录")
		})
		if err != nil {
			return nil, err
		}
		return withDataVer(result, m.nextDataVer()), nil
	})
}

// withDataVer 把进程级单调 dataVer 补进实体对象应答。
func withDataVer(result any, version int64) map[string]any {
	data, ok := result.(map[string]any)
	if !ok {
		data = map[string]any{}
	}
	data["dataVer"] = version
	return data
}

// roleCreateDate 复现官方 data.createDate (YYYYMMDD 账户创建日)。
func roleCreateDate(role *roledata.Role) string {
	for _, key := range []string{"create_time", "createTime", "createdAt", "reg_time"} {
		raw := strings.TrimSpace(role.String(key))
		if raw == "" {
			continue
		}
		for _, layout := range []string{"20060102", "2006-01-02 15:04:05", "2006-01-02"} {
			if parsed, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
				return parsed.Format("20060102")
			}
		}
	}
	return "19700101"
}

// hasHomeland 判断角色是否真的拥有/入住家园 (官方 Map::getHomeTch 的离线等价物)。
// 不信任客户端 is_homeland, 读取 homeland 模块写入的 _homeland 状态。
func hasHomeland(role *roledata.Role) bool {
	if role == nil {
		return false
	}
	raw, ok := role.Doc["_homeland"].(map[string]any)
	if !ok || raw == nil {
		return false
	}
	if homes, ok := raw["homes"].(map[string]any); ok && len(homes) > 0 {
		return true
	}
	if owned, ok := raw["owned"].([]any); ok && len(owned) > 0 {
		return true
	}
	if owned, ok := raw["owned"].([]string); ok && len(owned) > 0 {
		return true
	}
	if onLand, ok := raw["on_land"].(map[string]any); ok && len(onLand) > 0 {
		return true
	}
	return false
}

// homelandCreatedDate 取家园开通/入住日期 (YYYYMMDD), 优先读 _homeland 的
// create_time / options.create_time, 回落 on_land.moved_at。
func homelandCreatedDate(role *roledata.Role) (string, bool) {
	raw, _ := role.Doc["_homeland"].(map[string]any)
	if raw == nil {
		return "", false
	}
	candidates := []any{raw["create_time"], raw["createTime"]}
	if options, ok := raw["options"].(map[string]any); ok {
		candidates = append(candidates, options["create_time"])
	}
	for _, value := range candidates {
		if date := homeDateValue(value); date != "" {
			return date, true
		}
	}
	if onLand, ok := raw["on_land"].(map[string]any); ok {
		if date := homeDateValue(onLand["moved_at"]); date != "" {
			return date, true
		}
	}
	return "", false
}

func homeDateValue(value any) string {
	switch typed := value.(type) {
	case string:
		text := strings.TrimSpace(typed)
		if len(text) >= 8 {
			digits := strings.NewReplacer("-", "", "/", "", ":", "", " ", "").Replace(text)
			if len(digits) >= 8 && digits[:8] >= "19700101" && digits[:8] <= "29991231" {
				return digits[:8]
			}
		}
	case float64:
		return time.Unix(int64(typed), 0).Format("20060102")
	case int64:
		return time.Unix(typed, 0).Format("20060102")
	case int:
		return time.Unix(int64(typed), 0).Format("20060102")
	case interface{ Int64() (int64, error) }:
		if n, err := typed.Int64(); err == nil {
			return time.Unix(n, 0).Format("20060102")
		}
	}
	return ""
}

// signDateAllowed: 签到日不得早于家园开通日期 (官方 Map::getHomeTch.create_time);
// 旧档无家园日期时回落角色创建日。
func signDateAllowed(role *roledata.Role, signDate string) bool {
	if homeDate, ok := homelandCreatedDate(role); ok {
		return signDate >= homeDate
	}
	created := roleCreateDate(role)
	return created == "19700101" || signDate >= created
}
