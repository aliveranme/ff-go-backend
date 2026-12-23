package fight

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/fight/feed"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
)

// options 汇总可替换依赖。
type options struct {
	now func() time.Time
}

// Option 用于替换时钟 (测试与重放)。
type Option func(*options)

// WithClock 注入时间源; nil 时使用 time.Now。
func WithClock(fn func() time.Time) Option {
	return func(o *options) {
		if fn != nil {
			o.now = fn
		}
	}
}

// Service 是旧版论剑/比武 (FightController) 的领域入口。
//
// 状态写在角色档 "_fight", 通过 roledata.Update 串行化; 挑战费用走
// wallet.Ledger (账号级元宝)。写操作另加进程内互斥, 保证扣元宝与状态
// 落盘的顺序在单进程内可预测。
type Service struct {
	roles    *roledata.Service
	ledger   *wallet.Ledger
	versions *dataver.Counter
	log      *slog.Logger
	now      func() time.Time
	writeMu  sync.Mutex
}

// NewService 构造领域服务; versions 为空时内部兜底。
func NewService(
	roles *roledata.Service,
	ledger *wallet.Ledger,
	versions *dataver.Counter,
	log *slog.Logger,
	opts ...Option,
) (*Service, error) {
	if roles == nil {
		return nil, errors.New("fight: roledata service is required")
	}
	if log == nil {
		log = slog.Default()
	}
	if versions == nil {
		versions = dataver.New(0)
	}
	cfg := options{now: time.Now}
	for _, opt := range opts {
		opt(&cfg)
	}
	return &Service{
		roles:    roles,
		ledger:   ledger,
		versions: versions,
		log:      log,
		now:      cfg.now,
	}, nil
}

func (s *Service) nowUnix() int64 { return s.now().Unix() }

// update 在一次 roledata.Update 中加载、结算并保存状态。
func (s *Service) update(
	ctx context.Context,
	accountID string,
	userID int64,
	fn func(*roledata.Role, *state) (any, error),
) (any, error) {
	var out any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		st.roll(s.now())
		result, err := fn(role, &st)
		if err != nil {
			return err
		}
		if err := saveState(role, st); err != nil {
			return err
		}
		out = result
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// load 只读加载并结算状态, 不落盘。
func (s *Service) load(ctx context.Context, accountID string, userID int64) (*roledata.Role, state, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		if errors.Is(err, roledata.ErrNotFound) {
			return nil, state{}, failf(codeBusiness, roledata.ErrNotFound, "角色存档不存在")
		}
		return nil, state{}, err
	}
	st, err := loadState(role)
	if err != nil {
		return nil, state{}, err
	}
	st.roll(s.now())
	return role, st, nil
}

// ---------------------------------------------------------------------------
// 角色 / 对手展示
// ---------------------------------------------------------------------------

func roleName(role *roledata.Role) string {
	name := strings.TrimSpace(role.String("name"))
	if name == "" {
		return "无名侠客"
	}
	return name
}

func roleFamily(role *roledata.Role) (string, string) {
	if fam, ok := role.Doc["family"].(map[string]any); ok {
		if name, ok := fam["name"].(string); ok && strings.TrimSpace(name) != "" {
			name = strings.TrimSpace(name)
			for _, item := range opponentFamilies {
				if item.ID == name {
					return item.ID, item.Menpai
				}
			}
			return name, name
		}
	}
	return "youxia", "游侠"
}

func defaultRoleFields() map[string]any {
	return map[string]any{
		"portrait":       map[string]any{"id": "", "lv": json.Number("1")},
		"sex":            "男",
		"looks":          20,
		"lv":             100,
		"family":         map[string]any{"name": "youxia", "level": 1},
		"dsc":            "",
		"equips":         map[string]any{},
		"items":          []any{},
		"skills":         map[string]any{},
		"activeZhaos":    map[string]any{},
		"polymorph":      map[string]any{},
		"borderVer":      json.Number("1"),
		"borderShowList": []any{},
		"basicTitleData": map[string]any{"titleList": []any{}, "titleId": ""},
		"titles":         map[string]any{"extraTitle": []any{}},
		"hangUpTasks":    map[string]any{"__ver": json.Number("0"), "__currHangUpTaskId": "", "__tasks": map[string]any{}},
		"skillPrepare":   []any{},
		"neili":          json.Number("3000"),
		"neiliMax":       json.Number("3000"),
		"qi":             json.Number("3000"),
		"qiMax":          json.Number("3000"),
		"jiaLi":          json.Number("0"),
		"exp":            json.Number("500000"),
	}
}

// pickOpponent prefers saved roles participating in the same local mode.
func (s *Service) pickOpponent(ctx context.Context, role *roledata.Role, fid, round, kind int64) (opponent, error) {
	roles, err := s.roles.LocalRoles(ctx, roledata.Identity{AccountID: role.AccountID, UserID: role.UserID})
	if err != nil {
		return opponent{}, err
	}
	now := s.now()
	participants := make([]*roledata.Role, 0, len(roles))
	for _, candidate := range roles {
		st, err := loadState(candidate)
		if err != nil {
			continue
		}
		st.roll(now)
		if st.OnStage && !st.Canceled {
			participants = append(participants, candidate)
		}
	}
	if len(participants) == 0 {
		return aiOpponent(role, fid, round, kind), nil
	}
	seed := hash64(strconv.FormatInt(fid, 10), strconv.FormatInt(round, 10), strconv.FormatInt(kind, 10))
	picked := participants[seed%int64(len(participants))]
	snapshot := picked.CombatSnapshot()
	uid := picked.UserID
	if uid == role.UserID {
		uid = 2_000_000_000
		if uid == role.UserID {
			uid--
		}
	}
	return opponent{UserID: uid, Name: roleName(picked), Snapshot: snapshot}, nil
}

// aiOpponent generates the same deterministic opponent for a lone player.
func aiOpponent(role *roledata.Role, fid, round, kind int64) opponent {
	seed := hash64(strconv.FormatInt(fid, 10), strconv.FormatInt(round, 10), strconv.FormatInt(kind, 10))
	baseLv := role.Int("lv")
	if baseLv <= 0 {
		baseLv = 100
	}
	delta := seed%7 - 3
	lv := baseLv + delta
	if lv < 1 {
		lv = 1
	}
	looks := 15 + seed%30
	family, menpai := roleFamily(role)
	if seed%3 == 0 {
		item := opponentFamilies[int(seed/7)%len(opponentFamilies)]
		family, menpai = item.ID, item.Menpai
	}
	return opponent{
		UserID: 900000000 + seed%99999999,
		Name:   pickName(seed / 3),
		Sex:    opponentSexes[seed%int64(len(opponentSexes))],
		Looks:  looks,
		Lv:     lv,
		Family: family,
		Menpai: menpai,
	}
}

// opponentDoc adds the client defaults missing from the match snapshot.
func (s *Service) opponentDoc(role *roledata.Role, spec opponent) map[string]any {
	if spec.Snapshot != nil {
		doc := defaultRoleFields()
		maps.Copy(doc, spec.Snapshot)
		doc["userid"] = spec.UserID
		doc["name"] = spec.Name
		doc["userType"] = "match_user"
		return doc
	}
	doc := cloneMap(role.Doc)
	if doc == nil {
		doc = map[string]any{}
	}
	for key, value := range defaultRoleFields() {
		if _, ok := doc[key]; !ok {
			doc[key] = value
		}
	}
	name := strings.TrimSpace(spec.Name)
	if name == "" {
		name = pickName(int64(spec.UserID))
	}
	sex := spec.Sex
	if sex != "男" && sex != "女" {
		sex = "男"
	}
	doc["userid"] = json.Number(strconv.FormatInt(spec.UserID, 10))
	doc["name"] = name
	doc["sex"] = sex
	doc["looks"] = json.Number(strconv.FormatInt(spec.Looks, 10))
	doc["lv"] = json.Number(strconv.FormatInt(spec.Lv, 10))
	doc["family"] = map[string]any{"name": spec.Family, "level": json.Number("3")}
	doc["menpai"] = spec.Menpai
	doc["dsc"] = ""
	doc["userType"] = "robot_user"
	return doc
}

// ---------------------------------------------------------------------------
// 读接口
// ---------------------------------------------------------------------------

// Messages 实现 GET /api/v5/get_fight_msg (FightController::getFightMessage)。
func (s *Service) Messages(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, st, err := s.load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	messages, err := feed.Messages(ctx, s.roles)
	if err != nil {
		return nil, err
	}
	count, err := feed.ActiveWatchers(ctx, s.roles, role, s.now())
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"week_renqi":    st.WeekRenqi,
		"history_renqi": st.HistoryRenqi,
		"watch_cnt":     count,
		"watch_msg":     messages,
	}, nil
}

// Times 实现 GET /api/v5/get_fight_times (FightController::getFightTimes)。
//
// 官方返回当日已上台次数 (tbl_fight_record, fight_type=0, is_cancel='N'),
// 客户端把它当"剩余上台次数"展示; 本模块沿用官方语义返回已用次数。
func (s *Service) Times(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	_, st, err := s.load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"fight_times": st.StageTimes}, nil
}

// ---------------------------------------------------------------------------
// 上台 / 匹配 / 汇报
// ---------------------------------------------------------------------------

// Join 实现 POST /api/v5/join_fight (FightController::prepareFight)。
//
// 已在台上时幂等回放当前 fid; 金蝉脱壳 (card_id=8) 带出的 pass_cnt 让本次
// 上台不增加次数, 并从上次的回合数继续。
func (s *Service) Join(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	var out map[string]any
	_, err := s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) (any, error) {
		if st.OnStage && st.FID > 0 {
			out = joinData(st)
			return out, nil
		}
		st.JoinSeq++
		st.FID = 700000 + st.JoinSeq
		st.OnStage = true
		st.Canceled = false
		st.PassCount = 0
		st.ChallengeCnt = 0
		st.FightID = 0
		st.FightRound = 0
		st.Pending = nil
		st.LastOpponent = nil
		st.LosePoints = 0
		if st.JumpPending {
			st.JumpPending = false
			st.Canceled = true
			st.CurrentCnt = st.CardPass
			if st.CurrentCnt < 1 {
				st.CurrentCnt = 1
			}
			st.CardPass = 0
		} else {
			st.StageTimes++
			st.CurrentCnt = 1
		}
		out = joinData(st)
		return out, nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func joinData(st *state) map[string]any {
	return map[string]any{
		"fid":         st.FID,
		"renqi":       st.WeekRenqi,
		"current_cnt": st.CurrentCnt,
	}
}

// Fight 实现 POST /api/v5/fight (官方路由为 POST /api/v5/fight/{type})。
//
// type: 1 挑衅 (废弃, 按匹配处理) / 2 邀战 / 3 告辞 / 4 挑战。
func (s *Service) Fight(
	ctx context.Context,
	accountID string,
	userID int64,
	kind int64,
	params map[string]any,
) (map[string]any, error) {
	if kind < 1 || kind > 4 {
		return nil, failf(codeInvalidParam, ErrInvalidRequest, "invalid param")
	}
	fid := intParam(params, "fid")
	if fid <= 0 {
		return nil, failf(codeInvalidParam, ErrInvalidRequest, "invalid param")
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	var out map[string]any
	var charge int64
	var chargeKey string

	_, err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (any, error) {
		if st.FID <= 0 || st.FID != fid {
			return nil, failf(codeInvalidParam, ErrInvalidRequest, "invalid param")
		}

		if kind == 3 {
			if st.Canceled || !st.OnStage {
				out = map[string]any{}
				return out, nil
			}
			st.Canceled = true
			st.OnStage = false
			st.Pending = nil
			st.FightID = 0
			st.FightRound = 0
			st.CurrentCnt = 0
			out = map[string]any{}
			return out, nil
		}

		// 同一场战斗重复请求: 官方回放 fzjh:fight:<userid> 缓存。
		if st.Pending != nil {
			out = s.battleData(role, *st.Pending)
			return out, nil
		}
		if st.FightID != 0 {
			return nil, failWithData(codePendingFight,
				map[string]any{"fid": st.FID, "id": st.FightID},
				ErrInvalidRequest, "还有未完成的比试，请提交后再发起比试。")
		}
		if !st.OnStage {
			return nil, failf(codeBusiness, ErrNotOnStage, "当前战斗不存在，请重新上台。")
		}

		var round int64
		var spec opponent
		if kind == 4 {
			if st.ChallengeCnt+1 > challengeLimit {
				return nil, failf(codeChallengeLimit, ErrChallengeLimit, "你当场的上台挑战已经达到上限，请再次上台比试。")
			}
			if st.LastOpponent == nil || st.LastOpponent.FID != st.FID {
				return nil, failf(codeNoOpponent, ErrNoOpponent, "当前战斗不存在，请重新上台。")
			}
			if now := s.nowUnix(); now-st.LastOpponent.At > challengeWindowSeconds {
				return nil, failf(codeChallengeLate, ErrChallengeLate, "本次挑战已超时。")
			}
			if st.ChallengeCnt > 0 && challengeCost > 0 {
				chargeKey = fmt.Sprintf("fight:challenge:%s:%d:%s:%d:%d",
					accountID, userID, st.Day, st.FID, st.ChallengeCnt+1)
				if err := s.spend(ctx, accountID, userID, challengeCost, chargeKey); err != nil {
					return nil, err
				}
				charge = challengeCost
			}
			st.ChallengeCnt++
			round = st.PassCount + 1
			spec = *st.LastOpponent
			spec.At = 0
		} else {
			round = st.PassCount + 1
			st.PassCount = round
			var err error
			spec, err = s.pickOpponent(ctx, role, st.FID, round, kind)
			if err != nil {
				return nil, err
			}
		}

		st.BattleSeq++
		st.FightRound = round
		st.CurrentCnt = round
		st.WinPoints = fightPoints(st.StageTimes, round)
		st.FightID = 700000000 + hash64(
			strconv.FormatInt(st.FID, 10),
			strconv.FormatInt(round, 10),
			strconv.FormatInt(kind, 10),
			strconv.FormatInt(st.BattleSeq, 10),
		)%99999999
		st.Pending = &pendingFight{
			ID:        st.FightID,
			FID:       st.FID,
			Round:     round,
			Kind:      kind,
			WinPoints: st.WinPoints,
			Opponent:  spec,
		}
		out = s.battleData(role, *st.Pending)
		return out, nil
	})
	if err != nil {
		if charge > 0 {
			s.refund(ctx, accountID, userID, charge, chargeKey)
		}
		return nil, err
	}
	return out, nil
}

func (s *Service) battleData(role *roledata.Role, p pendingFight) map[string]any {
	return map[string]any{
		"id":          p.ID,
		"fid":         p.FID,
		"user":        s.opponentDoc(role, p.Opponent),
		"win_points":  p.WinPoints,
		"current_cnt": p.Round,
	}
}

// fightPoints 复刻官方 (22+4n)*rate, 按当日第 n 次上台每次递减 10%,
// 下限 1, 上限 166。
func fightPoints(times, pass int64) int64 {
	rate := 1.0
	if times > 1 {
		rate = 1 - float64(times)*0.1 + 0.1
		if rate < 0 {
			rate = 0
		}
	}
	points := int64(math.Floor((22 + 4*float64(pass)) * rate))
	if points > maxFightPoints {
		points = maxFightPoints
	}
	if points <= 0 {
		points = 1
	}
	return points
}

// Report 实现 POST /api/v5/report_fight_result (FightController::reportFightResult)。
//
// result: win / lose / cancel / run。同一 fid+id+result 重放返回首次应答,
// 不重复加人气; 失败/逃跑会把对手缓存 600 秒供 type=4 继续挑战。
func (s *Service) Report(
	ctx context.Context,
	accountID string,
	userID int64,
	params map[string]any,
) (map[string]any, error) {
	result := strings.TrimSpace(paramString(params, "result"))
	switch result {
	case "win", "lose", "cancel", "run":
	default:
		return nil, failf(codeInvalidParam, ErrInvalidRequest, "invalid param")
	}
	fid := intParam(params, "fid")
	id := intParam(params, "id")
	if fid <= 0 || id <= 0 {
		return nil, failf(codeInvalidParam, ErrInvalidRequest, "invalid param")
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	sig := fmt.Sprintf("%d|%d|%s", fid, id, result)
	actor := roledata.Identity{AccountID: accountID, UserID: userID}
	now := s.now()
	var out map[string]any
	err := s.roles.InTransaction(ctx, []roledata.Identity{actor}, func(tx *roledata.Transaction) error {
		role, err := tx.Load(ctx, actor)
		if err != nil {
			return err
		}
		st, err := loadState(role)
		if err != nil {
			return err
		}
		st.roll(now)
		if st.LastReport != nil && st.LastReport.Sig == sig {
			out = cloneMap(st.LastReport.Data)
			return nil
		}
		if st.Pending == nil || st.Pending.ID != id || st.FID != fid {
			return failf(codeInvalidParam, ErrInvalidRequest, "invalid param")
		}

		p := *st.Pending
		pass := st.PassCount
		if pass < 1 {
			pass = p.Round
		}
		renqiDelta := int64(math.Floor(floatParam(params, "renqi_delta")))
		cardID := intParam(params, "card_id")

		switch result {
		case "win":
			total := int64(0)
			if cardID == 3 || cardID == 4 || cardID == 8 {
				// 金蝉脱壳: 本场不加人气, 记录接续回合数。
				if cardID == 8 {
					st.JumpPending = true
					st.CardPass = pass
				}
			} else {
				total = p.WinPoints + renqiDelta
				for _, bonus := range []struct {
					field  string
					points int64
				}{
					{"notUsedSkill", 2},
					{"winAndBloodLessTen", 7},
					{"threeWin", 7},
					{"oneWin", 17},
					{"noHurtWin", 17},
				} {
					if intParam(params, bonus.field) == 1 {
						total += bonus.points
					}
				}
				if total < 0 {
					total = 0
				}
				st.WeekRenqi += total
				st.HistoryRenqi += total
				st.StageRenqi += total
			}
			st.WinPoints = total
			st.LosePoints = 0
			st.CardID = cardID
			out = map[string]any{
				"win_points":  total,
				"win_times":   pass,
				"current_cnt": pass,
				"renqi":       st.WeekRenqi,
				"result":      "win",
				"id":          id,
				"fid":         fid,
			}
		case "lose", "run":
			baseLose := p.WinPoints / 2
			total := renqiDelta
			if st.WeekRenqi > 0 && st.WeekRenqi-baseLose > 15000 {
				total -= baseLose
			}
			st.WeekRenqi += total
			if st.WeekRenqi < 0 {
				st.WeekRenqi = 0
			}
			st.StageRenqi += total
			st.WinPoints = 0
			st.LosePoints = total
			cached := p.Opponent
			cached.FID = fid
			cached.At = now.Unix()
			st.LastOpponent = &cached
			if result == "lose" {
				out = map[string]any{
					"current_time": now.Unix(),
					"expired_time": now.Unix() + challengeWindowSeconds,
					"lose_points":  total,
					"current_cnt":  pass,
					"renqi":        st.WeekRenqi,
					"result":       "lose",
					"id":           id,
					"fid":          fid,
				}
			} else {
				out = map[string]any{}
			}
		case "cancel":
			out = map[string]any{}
		}

		st.FightID = 0
		st.FightRound = 0
		st.Pending = nil
		st.LastReport = &reportRecord{Sig: sig, At: now.Unix(), Data: cloneMap(out)}
		if err := feed.Record(ctx, tx.SQL, feed.Result{
			Player: roleName(role), Opponent: p.Opponent.Name, Outcome: result, At: now,
		}); err != nil {
			return err
		}
		if err := saveState(role, st); err != nil {
			return err
		}
		return tx.Save(ctx, role)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// 元宝
// ---------------------------------------------------------------------------

func (s *Service) spend(ctx context.Context, accountID string, userID, amount int64, key string) error {
	if amount <= 0 {
		return nil
	}
	if s.ledger == nil {
		return failf(codeBusiness, ErrInsufficient, "元宝不足")
	}
	_, err := s.ledger.Debit(ctx, wallet.Entry{
		IdempotencyKey: key,
		AccountID:      accountID,
		RoleID:         roleBucket(userID),
		Currency:       wallet.AccountCurrency,
		Amount:         amount,
		Reference:      "fight",
	})
	if err != nil {
		if errors.Is(err, wallet.ErrInsufficientFunds) {
			return failf(codeBusiness, ErrInsufficient, "元宝不足")
		}
		if errors.Is(err, wallet.ErrIdempotencyConflict) {
			return failf(codeBusiness, ErrInsufficient, "重复请求金额不一致")
		}
		return fmt.Errorf("fight: spending yuanbao: %w", err)
	}
	return nil
}

func (s *Service) refund(ctx context.Context, accountID string, userID, amount int64, key string) {
	if amount <= 0 || s.ledger == nil {
		return
	}
	if _, err := s.ledger.Credit(ctx, wallet.Entry{
		IdempotencyKey: "refund:" + key,
		AccountID:      accountID,
		RoleID:         roleBucket(userID),
		Currency:       wallet.AccountCurrency,
		Amount:         amount,
		Reference:      "fight:refund",
	}); err != nil {
		s.log.Error("fight: refunding yuanbao", "account", accountID, "user", userID, "err", err)
	}
}

func roleBucket(userID int64) string { return strconv.FormatInt(userID, 10) }
