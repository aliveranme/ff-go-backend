package homeland

import (
	"context"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// peilianLevel is one row of res/script/others/trainServant.lua["Sheet1"]:
// {levelId, number, maxTimes, unlock}. The PHP server reads the same numbers
// from the admin option peilian_config; the client table is the shipped copy.
type peilianLevel struct {
	Level    int64
	Number   int64
	MaxTimes int64
	Unlock   int64
}

var peilianLevels = []peilianLevel{
	{1, 6, 2, 0},
	{2, 8, 2, 0},
	{3, 10, 3, 0},
	{4, 12, 4, 1},
	{5, 14, 5, 1},
	{6, 16, 6, 1},
	{7, 18, 7, 1},
}

// forgetZhaoCost is homeServant.lua["Sheet1"].deleteCostYuanbao.content: the
// official option forget_zhao_cost charges the same 2300 yuanbao per forget.
const forgetZhaoCost int64 = 2300

// peilianConfigFor mirrors Employee::getPeiLianConfig: the fidelity level of
// defaultZhongCheng selects the row (HomelandRoleUtil:getFidelityLv).
func peilianConfigFor(zhongCheng int64) (peilianLevel, bool) {
	level := fidelityLevel(float64(zhongCheng))
	for _, row := range peilianLevels {
		if row.Level == level {
			return row, true
		}
	}
	return peilianLevel{}, false
}

// isPeilian mirrors the official strpos($personInfo['job'], "peilian") check.
func isPeilian(employee map[string]any) bool {
	return strings.Contains(empString(employee, "jobType", "job"), "peilian")
}

// peilianEmployee mirrors Person::getPersonById($mid, $npcId): the client's
// npcId is the room person's rwId inside the requested home.
func peilianEmployee(st *state, mid, npcID string) map[string]any {
	npcID = strings.TrimSpace(npcID)
	if npcID == "" {
		return nil
	}
	for _, employee := range st.employeesForMid(mid) {
		if empString(employee, "rwId") == npcID {
			return employee
		}
	}
	return nil
}

func zhaoIDs(employee map[string]any) []string {
	extra, _ := employee["extra"].(map[string]any)
	if extra == nil {
		return nil
	}
	switch typed := extra["zhaoIdList"].(type) {
	case []string:
		return append([]string(nil), typed...)
	case []any:
		out := make([]string, 0, len(typed))
		for _, value := range typed {
			if text := valueString(value); text != "" {
				out = append(out, text)
			}
		}
		return out
	}
	return nil
}

func containsZhao(ids []string, zhaoID string) bool {
	for _, id := range ids {
		if id == zhaoID {
			return true
		}
	}
	return false
}

func setZhaoIDs(employee map[string]any, ids []string) {
	extra, _ := employee["extra"].(map[string]any)
	if extra == nil {
		extra = map[string]any{}
		employee["extra"] = extra
	}
	list := make([]any, 0, len(ids))
	for _, id := range ids {
		list = append(list, id)
	}
	extra["zhaoIdList"] = list
}

// zhaoLearnNum returns extra.zhaoLearnNum, initialising it to the current list
// length when absent or invalid, exactly like giftZhaoPage does before append.
func zhaoLearnNum(employee map[string]any, ids []string) int64 {
	extra, _ := employee["extra"].(map[string]any)
	if extra == nil {
		extra = map[string]any{}
		employee["extra"] = extra
	}
	raw, ok := toInt64(extra["zhaoLearnNum"])
	if !ok || raw < 0 {
		raw = int64(len(ids))
	}
	extra["zhaoLearnNum"] = raw
	return raw
}

func setZhaoLearnNum(employee map[string]any, value int64) {
	extra, _ := employee["extra"].(map[string]any)
	if extra == nil {
		extra = map[string]any{}
		employee["extra"] = extra
	}
	extra["zhaoLearnNum"] = value
}

func employeeKey(employee map[string]any, fallback string) string {
	if key := empString(employee, "rwId"); key != "" {
		return key
	}
	return fallback
}

// practiceTimes is Employee::getPeiLianTimes: today's count for one person.
func (s *Service) practiceTimes(st *state, id string) int64 {
	day := st.Daily[s.today()]
	if day == nil {
		return 0
	}
	use := day[id]
	if use == nil {
		return 0
	}
	return use.Zhao
}

// addPracticeTimes is Employee::addPeiLianTimes: increase today's count and
// return the new value. The entry expires with the Daily date bucket, the same
// way the official Redis key expires at the end of the local day.
func (s *Service) addPracticeTimes(st *state, id string) int64 {
	today := s.today()
	day := st.Daily[today]
	if day == nil {
		day = map[string]*dailyUse{}
		st.Daily[today] = day
	}
	use := day[id]
	if use == nil {
		use = &dailyUse{}
		day[id] = use
	}
	use.Zhao++
	return use.Zhao
}

// GetZhaoPracticeInfo implements get_zhao_practiceInfo.
func (s *Service) GetZhaoPracticeInfo(ctx context.Context, accountID string, userID int64, npcID, mid string, currencyVersion int64) (map[string]any, error) {
	if npcID == "" || !numericText(mid) || currencyVersion <= 0 {
		return nil, failf(1, "参数异常")
	}
	role, err := s.readRole(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	employee := peilianEmployee(st, mid, npcID)
	if employee == nil {
		return nil, failf(1, "仆人不存在")
	}
	if !isPeilian(employee) {
		return nil, failf(1, "参数异常")
	}
	config, ok := peilianConfigFor(empInt(employee, "defaultZhongCheng"))
	if !ok {
		return nil, failf(1, "配置异常")
	}
	jing, jingMax := zhaoJing(role)
	return map[string]any{
		"practice_day_num": s.practiceTimes(st, employeeKey(employee, npcID)),
		"practice_max_num": config.MaxTimes,
		"curr_num":         role.Currency("ningshendan"),
		"max_num":          zhaoCurrencyMax,
		"jing":             jing,
		"jing_max":         jingMax,
	}, nil
}

// zhaoCurrencyMax 是 get_zhao_practiceInfo / zhao_practice 的凝神丹上限
// (官方 GetZhaoPracticeInfo 固定给 9999)。
const zhaoCurrencyMax int64 = 9999

// zhaoJing 返回角色当前精力与精力上限。zhao_practice 与 get_zhao_practiceInfo
// 的 curr_num/max_num 必须是凝神丹 (G7-326), 精力另用字段返回。
func zhaoJing(role *roledata.Role) (int64, int64) {
	jing := int64(100)
	if _, exists := role.Doc["jing"]; exists {
		jing = role.Int("jing")
	}
	jingMax := int64(100)
	if value := role.Int("jingMax"); value > 0 {
		jingMax = value
	}
	return jing, jingMax
}

// ZhaoPractice implements zhao_practice. type 1 trains normally; type 2 is
// the accelerated practice that needs an unlocked fidelity level and spends
// `price` 凝神丹.
func (s *Service) ZhaoPractice(ctx context.Context, accountID string, userID int64, npcID, mid, zhaoID string, typ, price, currencyVersion int64) (map[string]any, error) {
	if npcID == "" || !numericText(mid) || zhaoID == "" || (typ != 1 && typ != 2) || price < 0 || currencyVersion <= 0 {
		return nil, failf(1, "参数异常")
	}
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		employee := peilianEmployee(st, mid, npcID)
		if employee == nil {
			return failf(1, "仆人不存在")
		}
		if !isPeilian(employee) {
			return failf(1, "参数异常")
		}
		ids := zhaoIDs(employee)
		if !containsZhao(ids, zhaoID) {
			return failf(1, "该特殊招式你还未习得！")
		}
		config, ok := peilianConfigFor(empInt(employee, "defaultZhongCheng"))
		if !ok {
			return failf(1, "配置异常")
		}
		key := employeeKey(employee, npcID)
		times := s.practiceTimes(st, key)
		if times >= config.MaxTimes {
			return failf(1, "今日就到此为止，让陪练歇息歇息吧！")
		}
		ning := role.Currency("ningshendan")
		jing, jingMax := zhaoJing(role)
		result = map[string]any{
			"max_num":  zhaoCurrencyMax,
			"jing":     jing,
			"jing_max": jingMax,
		}
		if typ == 2 {
			if config.Unlock == 0 {
				return failf(1, "忠诚度等级不足，该陪练无法陪练加速")
			}
			if price > 0 {
				if ning < price {
					return failf(1, "凝神丹数量不足，无法练习")
				}
				if _, err := role.AddCurrency("ningshendan", -price, 0); err != nil {
					return failf(1, "凝神丹扣除失败，请重试")
				}
				ning -= price
				version := role.Int("currencyVersion")
				if version <= 0 {
					version = 1
				}
				version++
				role.SetInt("currencyVersion", version)
				result["currencyVersion"] = version
			}
		}
		result["curr_num"] = ning
		result["practice_day_num"] = s.addPracticeTimes(st, key)
		st.bumpVer()
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// GiftZhaoPage implements gift_zhao_page. Like the official controller it
// only appends the zhaoId to the person's extra; the page item accounting is
// client-side.
func (s *Service) GiftZhaoPage(ctx context.Context, accountID string, userID int64, npcID, zhaoID, mid string) (map[string]any, error) {
	if npcID == "" || zhaoID == "" || !numericText(mid) {
		return nil, failf(1, "参数异常")
	}
	err := s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		employee := peilianEmployee(st, mid, npcID)
		if employee == nil {
			return failf(1, "仆人不存在")
		}
		if !isPeilian(employee) {
			return failf(1, "参数异常")
		}
		ids := zhaoIDs(employee)
		if containsZhao(ids, zhaoID) {
			return failf(1, "该招式陪练已经学习过了")
		}
		config, ok := peilianConfigFor(empInt(employee, "defaultZhongCheng"))
		if !ok {
			return failf(1, "配置异常")
		}
		if int64(len(ids)) >= config.Number {
			return failf(1, "该陪练目前的忠诚度有限，不足以学习更多招式！")
		}
		learned := zhaoLearnNum(employee, ids)
		ids = append(ids, zhaoID)
		setZhaoIDs(employee, ids)
		setZhaoLearnNum(employee, learned+1)
		st.bumpVer()
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{}, nil
}

// ForgetZhaoPage implements forget_zhao_page: charge 2300 yuanbao, then drop
// the zhaoId from extra.zhaoIdList and decrease zhaoLearnNum.
func (s *Service) ForgetZhaoPage(ctx context.Context, accountID string, userID int64, npcID, zhaoID, mid string) (map[string]any, error) {
	if npcID == "" || zhaoID == "" || !numericText(mid) {
		return nil, failf(1, "参数异常")
	}
	role, err := s.readRole(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	if err := checkForgetZhao(st, mid, npcID, zhaoID); err != nil {
		return nil, err
	}
	balance, err := s.yuanbaoBalance(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	if balance < forgetZhaoCost {
		return nil, failf(1, "元宝不足")
	}
	err = s.updateWithCost(ctx, accountID, userID, "yuanbao", forgetZhaoCost, func(_ *roledata.Role, st *state) error {
		if err := checkForgetZhao(st, mid, npcID, zhaoID); err != nil {
			return err
		}
		employee := peilianEmployee(st, mid, npcID)
		ids := zhaoIDs(employee)
		kept := make([]string, 0, len(ids))
		for _, id := range ids {
			if id != zhaoID {
				kept = append(kept, id)
			}
		}
		setZhaoIDs(employee, kept)
		setZhaoLearnNum(employee, int64(len(kept)))
		st.bumpVer()
		return nil
	})
	if err != nil {
		return nil, err
	}
	left, err := s.yuanbaoBalance(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"yuanbao_num": left}, nil
}

// numericText mirrors PHP's is_numeric on the request's mid field.
func numericText(text string) bool {
	_, ok := toInt64(text)
	return ok
}

func checkForgetZhao(st *state, mid, npcID, zhaoID string) error {
	employee := peilianEmployee(st, mid, npcID)
	if employee == nil {
		return failf(1, "仆人不存在")
	}
	if !isPeilian(employee) {
		return failf(1, "参数异常")
	}
	if !containsZhao(zhaoIDs(employee), zhaoID) {
		return failf(1, "你的陪练没有学习该招式")
	}
	if _, ok := peilianConfigFor(empInt(employee, "defaultZhongCheng")); !ok {
		return failf(1, "配置异常")
	}
	return nil
}
