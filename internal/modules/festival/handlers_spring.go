package festival

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

// springForeverRemain 照抄官方 Activity::getActivityList 对常驻活动的固定剩余秒数。
const springForeverRemain int64 = 1859169599

// perpetualActivities 是官方 Activity::$perpetual_activity: 不按时间窗过滤。
var perpetualActivities = map[string]struct{}{
	"weilibao": {}, "digongguji": {}, "dailytask": {}, "shouchong": {},
	"xianshilibaojiangli": {}, "paymaskgift": {},
}

// activityStamp 解析官方活动表里的 "YYYY-MM-DD HH:MM:SS" 时间。
func activityStamp(label string) int64 {
	label = strings.TrimSpace(label)
	if label == "" {
		return 0
	}
	for _, layout := range []string{
		"2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02", "20060102",
	} {
		if value, err := time.ParseInLocation(layout, label, time.Local); err == nil {
			return value.Unix()
		}
	}
	return 0
}

// activityAvailability 复现 Activity::_isAvailable/_calculatorDateDiff:
// 0 未开始, 1 进行中, 2 已结束。
func activityAvailability(now, start, end int64) (int64, int64, int64, int64) {
	if start == 0 || now < start {
		return 0, 0, 0, 0
	}
	if now <= end {
		left := end - now
		days := left / 86400
		hours := left % 86400 / 3600
		mins := left % 3600 / 60
		return 1, days, hours, mins
	}
	return 2, 0, 0, 0
}

// activityRow 把活动配表的一行转成官方应答字段。
func (s *Service) activityRow(entry activityEntry) map[string]any {
	row := map[string]any{
		"id":          entry.ID,
		"activity_id": entry.ActivityID,
		"name":        entry.Name,
		"desc":        entry.Desc,
		"gift":        entry.Gift,
		"start":       entry.Start,
		"end":         entry.End,
		"status":      entry.Status,
		"is_open":     entry.IsOpen,
		"is_show":     entry.IsShow,
		"create_time": entry.CreateTime,
		"update_time": entry.UpdateTime,
	}
	if entry.DetailDesc != nil {
		row["detail_desc"] = entry.DetailDesc
	}
	if entry.RuleDesc != nil {
		row["rule_desc"] = entry.RuleDesc
	}
	if len(entry.Sort) > 0 {
		row["sort"] = entry.Sort
	}
	return row
}

// springFestivalList 复现 SpringFestivalController::getSpringFestivalList
// (Activity::getActivityList): 过滤未上架/已结束活动, 常驻与签到特判, 按
// "3 天内到期优先 + end 升序" 排序。
func (s *Service) springFestivalList() []map[string]any {
	now := s.now().Unix()
	list := make([]map[string]any, 0, len(s.content.activities))
	for _, entry := range s.content.activities {
		if entry.IsOpen == 0 || entry.IsShow == 0 {
			continue
		}
		start := activityStamp(entry.Start)
		end := activityStamp(entry.End)
		row := s.activityRow(entry)
		row["remain_time"] = end - now
		switch {
		case entry.ID == 14: // Activity::ACTIVITY_SIGN
			row["time"] = "每日"
		case hasKey(perpetualActivities, entry.ActivityID):
			row["time"] = "永久"
			row["remain_time"] = springForeverRemain
		default:
			status, days, hours, mins := activityAvailability(now, start, end)
			if status != 1 {
				continue
			}
			row["time"] = fmt.Sprintf("还剩%d天%d小时%d分结束", days, hours, mins)
		}
		list = append(list, row)
	}
	return sortActivityRows(list)
}

// sortActivityRows 复现 Activity::arrSort: 3 天内到期的行在前, 按 end 升序;
// 常驻活动与其余行保持配表顺序。
func sortActivityRows(list []map[string]any) []map[string]any {
	residue := make([]map[string]any, 0, len(list))
	original := make([]map[string]any, 0, len(list))
	for _, row := range list {
		remain, _ := toInt64(row["remain_time"])
		label, _ := row["time"].(string)
		if remain/86400 < 3 && label != "永久" {
			residue = append(residue, row)
			continue
		}
		original = append(original, row)
	}
	sort.SliceStable(residue, func(i, j int) bool {
		left, _ := residue[i]["end"].(string)
		right, _ := residue[j]["end"].(string)
		return left < right
	})
	return append(residue, original...)
}

// springFestivalStatus 复现 SpringFestivalController::getSprintFestivalActivityStatus:
// 按 id 回查活动, 返回 start/end 的 Unix 秒与实时 status。
func (s *Service) springFestivalStatus(id int64) (any, error) {
	for _, entry := range s.content.activities {
		if int64(entry.ID) != id {
			continue
		}
		row := s.activityRow(entry)
		start := activityStamp(entry.Start)
		end := activityStamp(entry.End)
		status, _, _, _ := activityAvailability(s.now().Unix(), start, end)
		row["start"] = start
		row["end"] = end
		row["status"] = status
		return row, nil
	}
	return nil, fail("活动不存在")
}

// xianshiLegacy 复现已弃用的 getXianshilibaoGiftList: 四条固定商品 + 积分总额。
// 这里只回面板, 不兑换也不发奖。
func (s *Service) xianshiLegacy(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"total": st.Calendar.Point,
		"list": []map[string]any{
			{"item_id": "xianshilibaoleiji1", "points": 2},
			{"item_id": "xianshilibaoleiji2", "points": 3},
			{"item_id": "xianshilibaoleiji3", "points": 5},
			{"item_id": "xianshilibaoleiji4", "points": 10},
		},
	}, nil
}

// deleteDuanwuPoint 复现 DuanwuController::testDeleteTodayPoint:
// 删除角色今日龙舟积分记录; 不存在时返回 false (官方 errcode 1)。
func (s *Service) deleteDuanwuPoint(ctx context.Context, c *call) (bool, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	today := s.now().Format("2006-01-02")
	deleted := false
	if err := s.mutate(ctx, c.account, c.userID, func(st *state) error {
		if st.Duanwu.Day != today {
			return nil
		}
		st.Duanwu = duanwuState{}
		deleted = true
		return nil
	}); err != nil {
		return false, err
	}
	return deleted, nil
}

func (m *Module) handleSpringFestivalList(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.springFestivalList(), nil
	})
}

func (m *Module) handleSpringFestivalStatus(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.springFestivalStatus(c.integer("id", 0))
	})
}

func (m *Module) handleXianshiLegacy(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.xianshiLegacy(r.Context(), c)
	})
}

// handleTestDeleteMyPoint / handleTestGenAllPoint 复现 routes.php 测试块守卫:
// 生产环境只有 uuid 含 "fzjhtest" 的请求可达, 其余按未注册路由返回 404。
func (m *Module) handleTestDeleteMyPoint(w http.ResponseWriter, r *http.Request) {
	if !m.testBackdoorAllowed(r) {
		http.NotFound(w, r)
		return
	}
	c, err := m.newCall(r)
	if err != nil {
		code, message := reason(err)
		m.resp.Error(w, r, code, message)
		return
	}
	deleted, err := m.service.deleteDuanwuPoint(r.Context(), c)
	if err != nil {
		code, message := reason(err)
		m.resp.Error(w, r, code, message)
		return
	}
	code := 0
	if !deleted {
		code = 1
	}
	// 官方 withJson(['errcode' => ...]) 不带 data 字段。
	m.resp.Business(w, r, map[string]any{"errcode": code})
}

func (m *Module) handleTestGenAllPoint(w http.ResponseWriter, r *http.Request) {
	if !m.testBackdoorAllowed(r) {
		http.NotFound(w, r)
		return
	}
	if _, err := m.newCall(r); err != nil {
		code, message := reason(err)
		m.resp.Error(w, r, code, message)
		return
	}
	// 官方按账号库为所有角色重算龙舟榜单 (依赖 iOS/FZJH 两份 DB + Redis)。
	// Go 侧没有跨账号榜单, 这里只保留官方 success 空数组形状; 不刷分也不发奖。
	m.resp.Business(w, r, map[string]any{"errcode": 0, "data": []any{}})
}

// testBackdoorAllowed 是 routes.php 测试块的生产门禁: 非生产环境全部可达,
// 生产环境只放行 uuid 含 "fzjhtest" 的请求。
func (m *Module) testBackdoorAllowed(r *http.Request) bool {
	return !m.production || strings.Contains(r.Header.Get("uuid"), "fzjhtest")
}

func hasKey[V any](set map[string]V, key string) bool {
	_, ok := set[key]
	return ok
}
