package festival

import (
	"context"
	"math/rand/v2"
	"net/http"
	"sort"
	"strings"
)

// jhsyDailyLimit 是官方 routes.php 的每日投票上限 (Redis hGet >= 20)。
const jhsyDailyLimit = 20

// jhsyNPCs 照抄 ActivityController::$jhsy_list (2026-08-13 版)。
var jhsyNPCs = []string{
	"npc48", "npc49", "npc50", "npc51", "npc52",
	"npc53", "npc54", "npc029", "npc34",
}

func jhsyNPCSet() map[string]struct{} {
	out := make(map[string]struct{}, len(jhsyNPCs))
	for _, id := range jhsyNPCs {
		out[id] = struct{}{}
	}
	return out
}

// jhsyDay 是官方 date('Y-m-d') 的日键 (投票按服务器自然日重置, 不走 05:00 分界)。
func (s *Service) jhsyDay() string { return s.now().Format("2006-01-02") }

type jhsyRow struct {
	id string
	rq int64
	tp int64
}

// jhsyRows 复现官方 getJHSanyouList 的数组: 全量 NPC, 按 rq DESC, tp DESC 排序。
func (s *Service) jhsyRows(st *state) []map[string]any {
	rows := make([]jhsyRow, 0, len(jhsyNPCs))
	for _, id := range jhsyNPCs {
		rows = append(rows, jhsyRow{id: id, rq: st.JHSY.RQ.get(id), tp: st.JHSY.TP.get(id)})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].rq != rows[j].rq {
			return rows[i].rq > rows[j].rq
		}
		return rows[i].tp > rows[j].tp
	})
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{"id": row.id, "rq": row.rq, "tp": row.tp})
	}
	return out
}

func (s *Service) jhsyVotesLeft(st *state) int64 {
	votes := st.JHSY.Votes
	if st.JHSY.Day != s.jhsyDay() {
		votes = 0
	}
	left := int64(jhsyDailyLimit) - votes
	if left < 0 {
		return 0
	}
	return left
}

// ------------------------------------------------------------------ handlers

func (m *Module) handleJHSanyouList(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.jhsanyouList(r.Context(), c)
	})
}

func (m *Module) handleJHSanyouVote(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.jhsanyouVote(r.Context(), c)
	})
}

// handleDelActivityCache 复现 routes.php 的测试块守卫: 生产环境只有 uuid 含
// "fzjhtest" 的请求可达, 其余按未注册路由返回 404。
func (m *Module) handleDelActivityCache(w http.ResponseWriter, r *http.Request) {
	if m.production && !strings.Contains(r.Header.Get("uuid"), "fzjhtest") {
		http.NotFound(w, r)
		return
	}
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.delActivityCache(r.Context(), c)
	})
}

// ------------------------------------------------------------------ service

// jhsanyouList 复现 ActivityController::getJHSanyouList。
func (s *Service) jhsanyouList(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	canVote := int64(1)
	if s.jhsyVotesLeft(&st) <= 0 {
		canVote = 0
	}
	return map[string]any{"list": s.jhsyRows(&st), "canVote": canVote}, nil
}

// jhsanyouVote 复现 ActivityController::voteToJHSanyou:
// itype=1 给 1~3 点人气, itype=2 给 1 点; 每次 tp+1, 每日 20 票。
func (s *Service) jhsanyouVote(ctx context.Context, c *call) (any, error) {
	itype := c.integer("itype", 0)
	npcID := strings.TrimSpace(c.text("npcId", ""))
	if itype != 1 && itype != 2 {
		return nil, fail("参数错误")
	}
	if _, ok := jhsyNPCSet()[npcID]; !ok {
		return nil, fail("参数错误")
	}

	unlock := s.lock(c.account, c.userID)
	defer unlock()

	var result map[string]any
	err := s.mutate(ctx, c.account, c.userID, func(st *state) error {
		day := s.jhsyDay()
		if st.JHSY.Day != day {
			st.JHSY.Day = day
			st.JHSY.Votes = 0
		}
		if st.JHSY.Votes >= jhsyDailyLimit {
			return failCode(2, "少侠，你的今日投票次数已用尽，改日再来！")
		}
		rq := int64(1)
		if itype == 1 {
			rq = int64(rand.IntN(3) + 1)
		}
		tp := st.JHSY.TP.add(npcID, 1)
		rqTotal := st.JHSY.RQ.add(npcID, rq)
		st.JHSY.Votes++
		result = map[string]any{
			"dataVer":   s.dataVer(),
			"npcId":     npcID,
			"itype":     itype,
			"rq":        rqTotal,
			"tp":        tp,
			"votesLeft": int64(jhsyDailyLimit) - st.JHSY.Votes,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// delActivityCache 清纯缓存字段: DIY 商品列表由配表重新生成, 清空不丢进度。
func (s *Service) delActivityCache(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	cleared := 0
	if err := s.mutate(ctx, c.account, c.userID, func(st *state) error {
		if len(st.DIY.List) > 0 {
			st.DIY.List = nil
			cleared++
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return map[string]any{"cache_cleared": cleared}, nil
}
