package mapshop

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const (
	// The client hardcodes two boat runs per day (SpecialModule.lua maxTimes=2).
	// The first run is free; every run that reaches remove_equinox_point costs 100.
	equinoxCost = 100
	// Group::$fuben_refresh_key caps resets at five per day, first free.
	fubenRefreshLimit = 5
)

// fubenYuanbaoConfig is Group::$fuben_yuanbao_config.
var fubenYuanbaoConfig = map[string]int64{
	"fb41": 10, "fb42": 15, "fb43": 20, "fb44": 25, "fb45": 30,
	"fb46": 10, "fb47": 15, "fb48": 20, "fb49": 25, "fb50": 30,
}

// configActionCost is the official setMeridianYbao price table. Returned count
// is the value reported in data.num.
func configActionCost(action string, counts map[string]int64, quantity int64) (cost, next int64, err error) {
	current := counts[action]
	switch action {
	case "JingMaiChongZhu":
		if current >= 1 {
			cost = 500
		}
		return cost, current + 1, nil
	case "YinYangHuHuang":
		if current >= 1 {
			cost = current * 500
			if cost >= 3000 {
				cost = 3000
			}
		}
		return cost, current + 1, nil
	case "FishingGame":
		if current >= 1 {
			cost = 50
		}
		return cost, current + 1, nil
	case "RiverLamp":
		// Official condition excludes RiverLamp from the charge branch.
		return 0, current + 1, nil
	case "2020weekhztc1", "2020weekhztc2", "2020weekhztc3", "2020weekhztc4":
		const limit = 2
		if current >= limit {
			return 0, 0, failf(1, "已经达到兑换上限，无法继续兑换！")
		}
		return (current + 1) * 10, current + 1, nil
	case "LadderLantern":
		if quantity < 1 {
			return 0, 0, failf(1, "参数有误！")
		}
		return quantity * 10, current + quantity, nil
	default:
		return 0, 0, failf(1, "参数有误！")
	}
}

func (m *Module) handleCheckCanPlayBoat(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.CheckCanPlayBoat(r.Context(), account, user)
	m.respond(w, r, data, err)
}

// CheckCanPlayBoat follows DuanwuController::checkCanPlayBoat. The archived
// package does not contain the duanwu_conf option, so the activity-time gate is
// treated as open; the seven-day participation cap is enforced.
func (s *Service) CheckCanPlayBoat(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, st, err := s.load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	if flag := role.String("isChangeName"); flag == "N" {
		return nil, failf(1, "你还没有取名，请点击排行榜取名后，再使用此功能")
	} else if flag == "D" {
		return nil, failf(1, "少侠名号暂归无名，请点击排行榜重登名号后，再行此活动")
	}
	day := s.today()
	if st.Boat.PlayDays >= 7 && st.Boat.LastPlayDay != day {
		// DuanwuController uses fail's default errcode=1 for flag==3.
		return nil, failf(1, "你已经参加了7天，不能再玩了")
	}
	return map[string]any{}, nil
}

func (m *Module) handleEquinoxTimes(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	examType := paramString(body, "type")
	if examType == "" {
		m.fail(w, r, failf(1, "invalid param"))
		return
	}
	account, user := m.account(r)
	data, err := m.service.EquinoxTimes(r.Context(), account, user, examType)
	m.respond(w, r, data, err)
}

// EquinoxTimes mirrors DailyNewActivityController::getDailyEquinox.
func (s *Service) EquinoxTimes(ctx context.Context, accountID string, userID int64, boatType string) (map[string]any, error) {
	role, st, err := s.load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	_ = role
	boat := st.boat(s.today())
	next := boat.Counts[boatType] + 1
	if next >= 2 {
		return nil, failf(1, "一日只能进行两次赛龙舟大赛，少侠可明日再来吧。")
	}
	balance, err := s.yuanbaoBalance(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"num":     next,
		"remove":  next * equinoxCost,
		"point":   "yuanbao",
		"yuanbao": balance,
	}, nil
}

func (m *Module) handleRemoveEquinox(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	boatType := paramString(body, "type")
	if boatType == "" {
		m.fail(w, r, failf(1, "invalid param"))
		return
	}
	account, user := m.account(r)
	data, err := m.service.RemoveEquinox(r.Context(), account, user, boatType)
	m.respond(w, r, data, err)
}

// RemoveEquinox mirrors DailyNewActivityController::setDailyEquinox: the
// free run never reaches this endpoint, so the paid run costs (n+1)*100.
func (s *Service) RemoveEquinox(ctx context.Context, accountID string, userID int64, boatType string) (map[string]any, error) {
	out, err := s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) (any, error) {
		day := s.today()
		boat := st.boat(day)
		current := boat.Counts[boatType]
		if current >= 1 {
			return nil, failf(1, "一日只能进行两次赛龙舟大赛，少侠可明日再来吧。")
		}
		cost := (current + 1) * equinoxCost
		key := fmt.Sprintf("mapshop:equinox:%s:%d:%s:%s:%d", accountID, userID, day, boatType, current)
		if err := s.debitYuanbao(ctx, accountID, userID, cost, key, "equinox"); err != nil {
			return nil, err
		}
		boat.Counts[boatType] = current + 1
		// PlayDays is written by DuanwuBoard::updateBoardPoint when a new score
		// is accepted, not by Discoupon::EquSetTimes in this paid-attempt endpoint.
		balance, err := s.yuanbaoBalance(ctx, accountID, userID)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"num":     current + 1,
			"remove":  cost,
			"point":   "yuanbao",
			"yuanbao": balance,
		}, nil
	})
	if err != nil {
		return nil, err
	}
	return out.(map[string]any), nil
}

func (m *Module) handleRemoveConfigPoint(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	action := paramString(body, "com_config", "action")
	if action == "" {
		m.fail(w, r, failf(1, "参数有误！"))
		return
	}
	quantity, hasQuantity, err := paramInt(body, "quantity")
	if err != nil {
		m.fail(w, r, failf(1, "参数有误！"))
		return
	}
	if action == "LadderLantern" && (!hasQuantity || quantity < 1) {
		m.fail(w, r, failf(1, "参数有误！"))
		return
	}
	if !hasQuantity || quantity == 0 {
		quantity = 1
	}
	if quantity < 0 {
		quantity = -quantity
	}
	account, user := m.account(r)
	data, err := m.service.RemoveConfigPoint(r.Context(), account, user, action, quantity)
	m.respond(w, r, data, err)
}

// RemoveConfigPoint mirrors DailyNewActivityController::setMeridianYbao.
func (s *Service) RemoveConfigPoint(ctx context.Context, accountID string, userID int64, action string, quantity int64) (map[string]any, error) {
	out, err := s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) (any, error) {
		day := s.today()
		cfg := st.config(day)
		cost, next, err := configActionCost(action, cfg.Counts, quantity)
		if err != nil {
			return nil, err
		}
		if cost > 0 {
			key := fmt.Sprintf("mapshop:config:%s:%d:%s:%s:%d", accountID, userID, day, action, cfg.Counts[action])
			if err := s.debitYuanbao(ctx, accountID, userID, cost, key, "config point"); err != nil {
				return nil, err
			}
		}
		if action == "LadderLantern" {
			cfg.Counts[action] += quantity
		} else {
			cfg.Counts[action] = next
		}
		balance, err := s.yuanbaoBalance(ctx, accountID, userID)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"num":     next,
			"remove":  cost,
			"point":   "yuanbao",
			"yuanbao": balance,
		}, nil
	})
	if err != nil {
		return nil, err
	}
	return out.(map[string]any), nil
}

func (m *Module) handleUpdateDailyPoint(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	level, err := parsePathInt(r.PathValue("type_id"))
	if err != nil {
		m.fail(w, r, failf(1, "参数错误"))
		return
	}
	point, present, err := paramInt(body, "point")
	if err != nil || !present {
		m.fail(w, r, failf(1, "参数错误"))
		return
	}
	account, user := m.account(r)
	data, err := m.service.UpdateDailyPoint(r.Context(), account, user, level, point)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	if message, exists := data["msg"]; exists {
		// DailyPointBoard::updateQuestionPoint puts this success message at the
		// top level, not inside data.
		m.business(w, r, 0, "", map[string]any{"msg": message})
		return
	}
	m.ok(w, r, data)
}

// UpdateDailyPoint mirrors DailyActivityController::updateDailyActivityPoint.
// Type 0 keeps the daily maximum; type 1 allows 10 uploads per day, or 12 while
// the official month-card product is active.
func (s *Service) UpdateDailyPoint(ctx context.Context, accountID string, userID, level, point int64) (map[string]any, error) {
	if level == 0 && point > 240 {
		return nil, failf(1, "分数异常，无法更新")
	}
	if level == 1 && point > 10 {
		return nil, failf(1, "分数异常，无法更新")
	}
	out, err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (any, error) {
		daily := st.daily(s.today())
		switch level {
		case 0:
			if point > daily.FzMax {
				daily.FzMax = point
			}
		case 1:
			limit := int64(10)
			if monthlyCardActive(role, s.now()) {
				limit = 12
			}
			if daily.QuestionTimes >= limit {
				return map[string]any{"msg": "已达今日答题上限"}, nil
			}
			daily.QuestionPoint += point
			daily.QuestionTimes++
		default:
			return nil, failf(3, "错误的活动类型")
		}
		return map[string]any{}, nil
	})
	if err != nil {
		return nil, err
	}
	return out.(map[string]any), nil
}

// monthlyCardActive reads the same _shop.privilege.yueka_expired_time field used
// by the shop and GM modules. Game::getYueka likewise requires expired_time > now.
func monthlyCardActive(role *roledata.Role, now time.Time) bool {
	shop, ok := role.Doc["_shop"].(map[string]any)
	if !ok {
		return false
	}
	privilege, ok := shop["privilege"].(map[string]any)
	if !ok {
		return false
	}
	return numberOr(privilege["yueka_expired_time"], 0) > now.Unix()
}

func (m *Module) handleRefreshFuben(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	maps := stringList(body["map_list"])
	if len(maps) == 0 {
		m.fail(w, r, failf(1, "参数有误！"))
		return
	}
	account, user := m.account(r)
	data, err := m.service.RefreshFuben(r.Context(), account, user, maps)
	m.respond(w, r, data, err)
}

// RefreshFuben mirrors GroupController::refreshFubenByYuanbao and
// Group::removeYuanbaoByRefreshFuben: five resets/day, the first is free.
func (s *Service) RefreshFuben(ctx context.Context, accountID string, userID int64, maps []string) (map[string]any, error) {
	out, err := s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) (any, error) {
		day := s.today()
		book := st.fuben(day)
		if book.N >= fubenRefreshLimit {
			return nil, failf(1, "今日的重置副本机会已用完！")
		}
		seen := map[string]struct{}{}
		unique := make([]string, 0, len(maps))
		for _, name := range maps {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			if _, dup := seen[name]; dup {
				continue
			}
			seen[name] = struct{}{}
			unique = append(unique, name)
		}
		if len(unique) == 0 {
			return nil, failf(1, "参数有误！")
		}
		cost := int64(0)
		if book.N > 0 {
			for _, name := range unique {
				cost += fubenYuanbaoConfig[name]
			}
		}
		if cost > 0 {
			key := fmt.Sprintf("mapshop:fuben:%s:%d:%s:%d", accountID, userID, day, book.N)
			if err := s.debitYuanbao(ctx, accountID, userID, cost, key, "fuben refresh"); err != nil {
				return nil, withYuanbaoMessage(err, "元宝不足！")
			}
		}
		book.N++
		balance, err := s.yuanbaoBalance(ctx, accountID, userID)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"remove_yuanbao": cost,
			"total_yuanbao":  balance,
		}, nil
	})
	if err != nil {
		return nil, err
	}
	return out.(map[string]any), nil
}

// updatePrestige returns the wallet's prestige balance. The official controller
// also writes the Redis ranking; this build has no ranking service, so only the
// panel value (what the client reads from data.prestige) is returned.
func (s *Service) updatePrestige(ctx context.Context, accountID string, userID int64) (int64, error) {
	if s.ledger == nil {
		return 0, nil
	}
	return s.ledger.Balance(ctx, accountID, roleBucket(userID), "prestige")
}

func (m *Module) handleUpdatePrestige(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	value, err := m.service.updatePrestige(r.Context(), account, user)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"prestige": value})
}
