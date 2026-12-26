package biwu

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"maps"
	"math"
	"slices"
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

// Service 是论剑/比武的领域入口。
//
// 状态写在角色档 "_biwu", 通过 roledata.Update 串行化; 元宝走钱包账本
// (账号级), 银两与道具写角色档。写操作另加进程内互斥, 保证扣元宝与状态
// 落盘的顺序在单进程内可预测。
type Service struct {
	roles    *roledata.Service
	ledger   *wallet.Ledger
	content  *Content
	versions *dataver.Counter
	log      *slog.Logger
	now      func() time.Time
	writeMu  sync.Mutex
}

// NewService 构造领域服务; content/versions 为空时内部兜底。
func NewService(
	roles *roledata.Service,
	ledger *wallet.Ledger,
	versions *dataver.Counter,
	log *slog.Logger,
	opts ...Option,
) (*Service, error) {
	if roles == nil {
		return nil, fmt.Errorf("biwu: nil roledata service: %w", ErrConfig)
	}
	if log == nil {
		log = slog.Default()
	}
	content, err := loadContent()
	if err != nil {
		return nil, err
	}
	if versions == nil {
		versions = dataver.New(1)
	}
	o := options{now: time.Now}
	for _, opt := range opts {
		opt(&o)
	}
	return &Service{
		roles:    roles,
		ledger:   ledger,
		content:  content,
		versions: versions,
		log:      log,
		now:      o.now,
	}, nil
}

// Content 暴露只读配表, 供测试断言。
func (s *Service) Content() *Content { return s.content }

func (s *Service) nowUnix() int64 { return s.now().Unix() }

// fightClosed 对应官方 Sword::checkFightTime 的 23:00 封盘：客户端在
// 本地 23:00-23:59 关闭入口并期待 errcode=6 的每日结算提示。
func (s *Service) fightClosed() bool { return s.now().Hour() == 23 }

const closedFightMessage = "比武擂台暂时关闭，开放时间为0点-23点"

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
		s.rollState(ctx, accountID, userID, &st, s.now())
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
	s.rollState(ctx, accountID, userID, &st, s.now())
	return role, st, nil
}

// ---------------------------------------------------------------------------
// 角色档案
// ---------------------------------------------------------------------------

type profile struct {
	Name     string
	Sex      string
	Looks    int64
	Lv       int64
	UserID   int64
	FamilyID string
	Menpai   string
}

func (s *Service) roleProfile(role *roledata.Role) profile {
	name := strings.TrimSpace(role.String("name"))
	if name == "" {
		name = "无名侠客"
	}
	sex := role.String("sex")
	if sex != "男" && sex != "女" {
		sex = "男"
	}
	looks := role.Int("looks")
	if looks <= 0 {
		looks = 20
	}
	lv := role.Int("lv")
	if lv <= 0 {
		lv = 100
	}
	familyID := roleFamilyID(role)
	sect := s.content.sectByID(familyID)
	return profile{
		Name:     name,
		Sex:      sex,
		Looks:    looks,
		Lv:       lv,
		UserID:   role.UserID,
		FamilyID: sect.ID,
		Menpai:   sect.Name,
	}
}

func (s *Service) rosterProfile(index int, entry RosterEntry) profile {
	sect := s.content.Sects[index%len(s.content.Sects)]
	return profile{
		Name:     entry.Name,
		Sex:      entry.Sex,
		Looks:    entry.Looks,
		Lv:       entry.Lv,
		UserID:   900000000 + int64(hash64(entry.Name, "userid"))%99999999,
		FamilyID: sect.ID,
		Menpai:   sect.Name,
	}
}

func roleFamilyID(role *roledata.Role) string {
	if fam, ok := role.Doc["family"].(map[string]any); ok {
		if name, ok := fam["name"].(string); ok && strings.TrimSpace(name) != "" {
			return name
		}
	}
	return "youxia"
}

func hash64(parts ...string) int64 {
	h := fnv.New64a()
	for _, part := range parts {
		_, _ = h.Write([]byte(part))
		_, _ = h.Write([]byte{'|'})
	}
	return int64(h.Sum64() & 0x7fffffffffffffff)
}

func synthID(parts ...string) int64 {
	return 900000 + hash64(parts...)%99999
}

// row 用玩家自己的真实角色档当模板, 覆盖榜单字段; 客户端 HeadView 需要
// portrait/equips/skills 等完整字段, 缺字段会在渲染层 index nil。
func (s *Service) row(document map[string]any, p profile, renqi, rank int64, isMine bool, dscPrefix string) map[string]any {
	row := cloneMap(document)
	if row == nil {
		row = map[string]any{}
	}
	for key, value := range defaultRoleFields() {
		if _, ok := row[key]; !ok {
			row[key] = value
		}
	}
	row["name"] = p.Name
	row["userid"] = json.Number(strconv.FormatInt(p.UserID, 10))
	row["sex"] = p.Sex
	row["looks"] = json.Number(strconv.FormatInt(p.Looks, 10))
	row["lv"] = json.Number(strconv.FormatInt(p.Lv, 10))
	row["menpai"] = p.Menpai
	if _, ok := row["family"]; !ok {
		row["family"] = map[string]any{"name": p.FamilyID, "level": json.Number("3")}
	}
	row["dsc"] = dscPrefix + strconv.FormatInt(renqi, 10)
	row["renqi"] = json.Number(strconv.FormatInt(renqi, 10))
	row["sort"] = json.Number(strconv.FormatInt(rank, 10))
	row["grade"] = grade(rank)
	row["head"] = ""
	if isMine {
		row["is_mine"] = json.Number("1")
	} else {
		row["is_mine"] = json.Number("0")
	}
	return row
}

func defaultRoleFields() map[string]any {
	return map[string]any{
		"portrait":       map[string]any{"id": "", "lv": json.Number("1")},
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

func grade(rank int64) string {
	digits := []string{"壹", "贰", "叁", "肆", "伍", "陆", "柒", "捌", "玖", "拾"}
	if rank >= 1 && rank <= int64(len(digits)) {
		return digits[rank-1]
	}
	return strconv.FormatInt(rank, 10)
}

// opponent 以玩家角色档为模板生成一位机器人对手; 它会落在客户端战斗层
// Role:create → HeadViewPresenter 的必需字段上。
func (s *Service) opponent(role *roledata.Role, p profile) map[string]any {
	doc := cloneMap(role.Doc)
	if doc == nil {
		doc = map[string]any{}
	}
	for key, value := range defaultRoleFields() {
		if _, ok := doc[key]; !ok {
			doc[key] = value
		}
	}
	doc["userid"] = json.Number(strconv.FormatInt(p.UserID, 10))
	doc["name"] = p.Name
	doc["sex"] = p.Sex
	doc["looks"] = json.Number(strconv.FormatInt(p.Looks, 10))
	doc["lv"] = json.Number(strconv.FormatInt(p.Lv, 10))
	doc["menpai"] = p.Menpai
	doc["family"] = map[string]any{"name": p.FamilyID, "level": json.Number("3")}
	doc["dsc"] = ""
	doc["userType"] = "robot_user"
	return doc
}

// ---------------------------------------------------------------------------
// 榜单 / 战报
// ---------------------------------------------------------------------------

type boardEntry struct {
	profile profile
	role    *roledata.Role
	value   int64
}

func (s *Service) aiEntries(st *state, kind int64) []boardEntry {
	out := make([]boardEntry, 0, len(s.content.Roster))
	period := "history"
	if kind == 2 || kind == 3 {
		period = st.Week
	}
	for i, entry := range s.content.Roster {
		h := hash64(period, entry.Name, strconv.FormatInt(kind, 10), "renqi")
		value := int64(0)
		if kind == 1 {
			value = 8000 + h%120001
		} else {
			value = 1200 + h%14801
		}
		out = append(out, boardEntry{profile: s.rosterProfile(i, entry), value: value})
	}
	return out
}

func (s *Service) ranking(st *state, userID, kind int64, local []localParticipant) []boardEntry {
	var entries []boardEntry
	if len(local) == 0 {
		entries = s.aiEntries(st, kind)
	} else {
		entries = make([]boardEntry, 0, len(local))
		used := map[int64]bool{userID: true}
		reserved := make(map[int64]bool, len(local))
		for _, participant := range local {
			reserved[participant.role.UserID] = true
		}
		alias := int64(2_000_000_000)
		for _, participant := range local {
			p := s.roleProfile(participant.role)
			if used[p.UserID] {
				for used[alias] || reserved[alias] {
					alias--
				}
				p.UserID = alias
			}
			used[p.UserID] = true
			entries = append(entries, boardEntry{
				profile: p, role: participant.role, value: s.myRenqi(&participant.state, kind),
			})
		}
	}
	slices.SortStableFunc(entries, func(a, b boardEntry) int {
		return cmp.Or(cmp.Compare(b.value, a.value), cmp.Compare(a.profile.Name, b.profile.Name))
	})
	return entries
}

func rankOf(renqi int64, entries []boardEntry) int64 {
	rank := int64(1)
	for _, entry := range entries {
		if entry.value > renqi {
			rank++
		}
	}
	return rank
}

func (s *Service) myRenqi(st *state, kind int64) int64 {
	if kind == 1 {
		return st.HistoryRenqi
	}
	return st.WeekRenqi
}

func (s *Service) board(st *state, role *roledata.Role, kind int64, local []localParticipant) (rows []any, mine map[string]any, rank, people int64) {
	entries := s.ranking(st, role.UserID, kind, local)
	myRenqi := s.myRenqi(st, kind)
	rank = rankOf(myRenqi, entries)
	people = int64(len(entries) + 1)
	rows = make([]any, 0, s.content.BoardRows)
	prefix := "HIW"
	if kind == 2 {
		prefix = "人"
	}
	for i, entry := range entries[:min(s.content.BoardRows, int64(len(entries)))] {
		document := role.Doc
		placement := int64(i + 1)
		if entry.role != nil {
			document = entry.role.CombatSnapshot()
			placement = rankOf(entry.value, entries)
			if myRenqi > entry.value {
				placement++
			}
		}
		rows = append(rows, s.row(document, entry.profile, entry.value, placement, false, prefix))
	}
	my := s.roleProfile(role)
	mine = s.row(role.Doc, my, myRenqi, rank, true, prefix)
	return rows, mine, rank, people
}

// Board 实现 GET /api/v5/get_fight_board/{type}。
func (s *Service) Board(ctx context.Context, accountID string, userID int64, kind int64) (any, error) {
	if kind != 1 && kind != 2 && kind != 3 {
		return nil, failf(codeInvalidParam, ErrInvalidRequest, "invalid param")
	}
	local, err := s.localParticipants(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	out, err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (any, error) {
		rows, mine, rank, people := s.board(st, role, kind, local)
		if kind == 2 {
			st.LastSort = rank
		}
		if kind == 3 {
			// 客户端 createListViews(3) 只读 list[1]=名次, list[2]=人数。
			return []any{json.Number(strconv.FormatInt(rank, 10)), json.Number(strconv.FormatInt(people, 10))}, nil
		}
		return map[string]any{"body": map[string]any{
			"list":  rows,
			"mine":  mine,
			"renqi": s.myRenqi(st, kind),
			"sort":  rank,
		}}, nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Messages 实现 GET /api/v5/get_fight_msg2。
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
		"watch_msg":       messages,
		"watch_cnt":       count,
		"week_renqi":      st.WeekRenqi,
		"history_renqi":   st.HistoryRenqi,
		"today_max_point": st.TodayMaxPoint,
	}, nil
}

// ChallengeMessages returns today's unread reports for the defending spectator.
func (s *Service) ChallengeMessages(ctx context.Context, accountID string, userID int64) ([]string, error) {
	if _, _, err := s.load(ctx, accountID, userID); err != nil {
		return nil, err
	}
	id := roledata.Identity{AccountID: accountID, UserID: userID}
	return feed.ReadChallenges(ctx, s.roles, id, s.now())
}

// ---------------------------------------------------------------------------
// 次数 / 元宝 / 上场 / 比试
// ---------------------------------------------------------------------------

func (s *Service) leftTimes(st *state) int64 {
	left := s.content.DayTimes - st.TimesUsed
	if left < 0 {
		return 0
	}
	return left
}

func (s *Service) lastRound(st *state) int64 {
	if st.FightRound > 0 {
		return st.FightRound
	}
	if st.CurrentCnt > 1 {
		return st.CurrentCnt - 1
	}
	return 0
}

// Times 实现 GET /api/v5/get_fight_times2: 客户端把 fight_times 当"剩余上台次数"。
func (s *Service) Times(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	out, err := s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) (any, error) {
		return map[string]any{
			"fight_times": s.leftTimes(st),
			"current_cnt": s.lastRound(st),
		}, nil
	})
	if err != nil {
		return nil, err
	}
	return out.(map[string]any), nil
}

// YuanbaoCost 实现 GET /api/v5/get_fight_yuanbao/{type}: 1 上台 2 挑战。
func (s *Service) YuanbaoCost(kind int64) (map[string]any, error) {
	switch kind {
	case 1:
		return map[string]any{"yuanbao": s.content.CostUp}, nil
	case 2:
		return map[string]any{"yuanbao": s.content.CostChallenge}, nil
	default:
		return nil, failf(codeInvalidParam, ErrInvalidRequest, "invalid param")
	}
}

// spend 扣元宝; 与 fist/selfskill 一致, 流水键必须稳定可重放。
func (s *Service) spend(ctx context.Context, accountID string, userID, amount int64, key string) error {
	if amount <= 0 {
		return nil
	}
	if s.ledger == nil {
		return failf(codeInternal, ErrInsufficientCoin, "元宝账本未配置")
	}
	_, err := s.ledger.Debit(ctx, wallet.Entry{
		IdempotencyKey: key,
		AccountID:      accountID,
		RoleID:         roleBucket(userID),
		Currency:       wallet.AccountCurrency,
		Amount:         amount,
		Reference:      "biwu",
	})
	if err != nil {
		if errors.Is(err, wallet.ErrInsufficientFunds) {
			return failf(codeBusiness, ErrInsufficientCoin, "元宝不足")
		}
		if errors.Is(err, wallet.ErrIdempotencyConflict) {
			return failf(codeBusiness, ErrInsufficientCoin, "重复请求金额不一致")
		}
		return fmt.Errorf("biwu: spending yuanbao: %w", err)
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
		Reference:      "biwu:refund",
	}); err != nil {
		s.log.Error("biwu: refunding yuanbao", "account", accountID, "user", userID, "err", err)
	}
}

func roleBucket(userID int64) string { return strconv.FormatInt(userID, 10) }

// Join 实现 POST /api/v5/join_fight2 (官方 FightController2::prepareFight)。
func (s *Service) Join(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	if s.fightClosed() {
		return nil, failf(codeFightClosed, ErrInvalidRequest, closedFightMessage)
	}

	var out map[string]any
	var chargeKey string
	charge := int64(0)

	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		s.rollState(ctx, accountID, userID, &st, s.now())
		if st.OnStage {
			out = s.joinData(&st)
			return saveState(role, st)
		}
		if s.leftTimes(&st) <= 0 {
			return failf(codeBusiness, ErrTimesExhausted, "今日上台次数已用尽，明日再来")
		}

		cost := s.content.CostUp
		if cost > 0 {
			chargeKey = fmt.Sprintf("biwu:join:%s:%d:%s:%d", accountID, userID, st.Day, st.JoinSeq+1)
			if err := s.spend(ctx, accountID, userID, cost, chargeKey); err != nil {
				return err
			}
			charge = cost
		}

		st.JoinSeq++
		st.FID = 500000 + st.JoinSeq
		st.OnStage = true
		st.FightID = 0
		st.WinTimes = 0
		st.StageRenqi = 0
		st.ChallengeCnt = 0
		if st.JumpPending {
			// 金蝉脱壳: 本次上台不消耗每日次数, 并接续上次回合数。
			st.JumpPending = false
			st.CurrentCnt = st.CardPass + 1
			st.CardPass = 0
		} else {
			st.TimesUsed++
			st.CurrentCnt = 1
		}
		st.FightRound = 0
		out = s.joinData(&st)
		return saveState(role, st)
	})
	if err != nil {
		if charge > 0 {
			s.refund(ctx, accountID, userID, charge, chargeKey)
		}
		return nil, err
	}
	return out, nil
}

func (s *Service) joinData(st *state) map[string]any {
	return map[string]any{
		"renqi":           st.WeekRenqi,
		"fid":             st.FID,
		"current_cnt":     st.CurrentCnt,
		"today_max_point": st.TodayMaxPoint,
		"stage_renqi":     st.StageRenqi,
	}
}

// Fight 实现 POST /api/v5/fight2/{type}: 1 挑衅 2 邀战 3 告辞 4 挑战。
func (s *Service) Fight(ctx context.Context, accountID string, userID, kind int64, params map[string]any) (map[string]any, error) {
	if kind < 1 || kind > 4 {
		return nil, failf(codeBusiness, ErrInvalidRequest, "invalid param")
	}
	// 官方只在邀战(2)与挑战(4)前 checkFightTime；挑衅(1)/告辞(3)不拦。
	if (kind == 2 || kind == 4) && s.fightClosed() {
		return nil, failf(codeFightClosed, ErrInvalidRequest, closedFightMessage)
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	fid := intParam(params, "fid")
	var out map[string]any
	var chargeKey string
	charge := int64(0)

	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		s.rollState(ctx, accountID, userID, &st, s.now())
		if st.FID <= 0 || (fid > 0 && fid != st.FID) {
			return failf(codeBusiness, ErrInvalidRequest, "invalid param")
		}
		fid = st.FID

		if kind == 3 {
			s.settleStage(&st)
			st.OnStage = false
			st.FightID = 0
			st.FightRound = 0
			st.StageRenqi = 0
			st.ChallengeCnt = 0
			st.CurrentCnt = 0
			out = map[string]any{"week_renqi": st.WeekRenqi}
			return saveState(role, st)
		}
		if st.FightID != 0 {
			return failWithData(codePendingFight,
				map[string]any{"fid": st.FID, "id": st.FightID},
				ErrInvalidRequest, "还有未完成的比试，请提交后再发起比试。")
		}
		if !st.OnStage {
			return failf(codeBusiness, ErrNotOnStage, "当前战斗不存在，请重新上台。")
		}

		pass := st.CurrentCnt
		if pass < 1 {
			pass = 1
		}

		if kind == 4 {
			if st.ChallengeCnt+1 > s.content.ChallengeLimit {
				return failf(codeChallengeMax, ErrInvalidRequest, "你当场的上台挑战已经达到上限，请再次上台比试。")
			}
			if st.LastOpponent == "" {
				return failf(codeNoFight, ErrInvalidRequest, "当前战斗不存在，请重新上台。")
			}
			if st.ChallengeCnt > 0 && s.content.CostChallenge > 0 {
				chargeKey = fmt.Sprintf("biwu:challenge:%s:%d:%s:%d", accountID, userID, st.Day, st.ChallengeCnt+1)
				if err := s.spend(ctx, accountID, userID, s.content.CostChallenge, chargeKey); err != nil {
					return err
				}
				charge = s.content.CostChallenge
			}
			st.ChallengeCnt++
		}

		opponent, watcher, err := s.matchOpponent(ctx, &st, role, fid, kind == 4)
		if err != nil {
			return err
		}
		st.LastOpponent, _ = opponent["name"].(string)
		st.LocalOpponent = nil
		st.WatchedOpponent = watcher
		if opponent["userType"] == "match_user" {
			st.LocalOpponent = opponent
		}
		st.FightRound = pass
		st.CurrentCnt = pass + 1
		st.FightID = synthID(strconv.FormatInt(fid, 10), strconv.FormatInt(kind, 10), strconv.FormatInt(st.JoinSeq, 10), strconv.FormatInt(pass, 10))
		st.WinPoints = s.fightPoints(&st, pass)
		st.LosePoints = 0
		st.CurWinPoints = st.WinPoints
		st.CurLosePoints = st.WinPoints / 2
		st.CardID = 0
		out = map[string]any{
			"id":              st.FightID,
			"fid":             st.FID,
			"user":            opponent,
			"win_points":      st.WinPoints,
			"today_max_point": st.TodayMaxPoint,
			"current_cnt":     pass,
			"week_renqi":      st.WeekRenqi,
		}
		return saveState(role, st)
	})
	if err != nil {
		if charge > 0 {
			s.refund(ctx, accountID, userID, charge, chargeKey)
		}
		return nil, err
	}
	return out, nil
}

func (s *Service) matchOpponent(ctx context.Context, st *state, role *roledata.Role, fid int64, reuse bool) (map[string]any, *watchedOpponent, error) {
	if reuse && st.LocalOpponent != nil {
		return st.LocalOpponent, st.WatchedOpponent, nil
	}
	if reuse {
		for i, entry := range s.content.Roster {
			if entry.Name == st.LastOpponent {
				return s.opponent(role, s.rosterProfile(i, entry)), nil, nil
			}
		}
	}
	seed := hash64(strconv.FormatInt(fid, 10), strconv.FormatInt(st.JoinSeq, 10), "opp")
	if !reuse {
		local, err := s.localParticipants(ctx, role.AccountID, role.UserID)
		if err != nil {
			return nil, nil, err
		}
		now := s.nowUnix()
		candidates := make([]localParticipant, 0, len(local))
		for _, candidate := range local {
			watch := candidate.state.Watch
			if candidate.state.OnStage || (watch.Active && watch.Expired > now) {
				candidates = append(candidates, candidate)
			}
		}
		if len(candidates) > 0 {
			candidate := candidates[seed%int64(len(candidates))]
			opponent := candidate.role
			p := s.roleProfile(opponent)
			doc := defaultRoleFields()
			maps.Copy(doc, opponent.CombatSnapshot())
			if opponent.UserID == role.UserID {
				doc["userid"] = 2_000_000_000
				if role.UserID == 2_000_000_000 {
					doc["userid"] = 1_999_999_999
				}
			}
			doc["name"] = p.Name
			doc["sex"] = p.Sex
			doc["looks"] = p.Looks
			doc["lv"] = p.Lv
			doc["menpai"] = p.Menpai
			if _, ok := doc["family"]; !ok {
				doc["family"] = map[string]any{"name": p.FamilyID, "level": 1}
			}
			doc["userType"] = "match_user"
			var watcher *watchedOpponent
			if watch := candidate.state.Watch; watch.Active && watch.Expired > now {
				watcher = &watchedOpponent{AccountID: opponent.AccountID, UserID: opponent.UserID}
			}
			return doc, watcher, nil
		}
	}
	index := int(seed % int64(len(s.content.Roster)))
	return s.opponent(role, s.rosterProfile(index, s.content.Roster[index])), nil, nil
}

type localParticipant struct {
	role  *roledata.Role
	state state
}

// rollState 执行跨天/跨周结算；周切换时按上一周最终榜单价固化 last_week_sort。
func (s *Service) rollState(ctx context.Context, accountID string, userID int64, st *state, now time.Time) {
	if st.Week != "" && st.Week != gameWeek(now) {
		finalRank := int64(0)
		if local, err := s.localParticipantsRaw(ctx, accountID, userID); err == nil {
			entries := s.ranking(st, userID, 2, local)
			finalRank = rankOf(st.WeekRenqi, entries)
		}
		st.rollAt(now, finalRank)
		return
	}
	st.roll(now)
}

// localParticipantsRaw 读取本地其他角色的原始状态（不滚动），用于周切换时
// 固化上一周最终榜单名次。
func (s *Service) localParticipantsRaw(ctx context.Context, accountID string, userID int64) ([]localParticipant, error) {
	roles, err := s.roles.LocalRoles(ctx, roledata.Identity{AccountID: accountID, UserID: userID})
	if err != nil {
		return nil, err
	}
	participants := make([]localParticipant, 0, len(roles))
	for _, role := range roles {
		if role.String(stateKey) == "" {
			continue
		}
		st, err := loadState(role)
		if err != nil {
			continue
		}
		participants = append(participants, localParticipant{role: role, state: st})
	}
	return participants, nil
}

func (s *Service) localParticipants(ctx context.Context, accountID string, userID int64) ([]localParticipant, error) {
	roles, err := s.roles.LocalRoles(ctx, roledata.Identity{AccountID: accountID, UserID: userID})
	if err != nil {
		return nil, err
	}
	now := s.now()
	participants := make([]localParticipant, 0, len(roles))
	for _, role := range roles {
		if role.String(stateKey) == "" {
			continue
		}
		st, err := loadState(role)
		if err != nil {
			continue
		}
		st.roll(now)
		participants = append(participants, localParticipant{role: role, state: st})
	}
	return participants, nil
}

func (s *Service) fightPoints(st *state, pass int64) int64 {
	rate := 1.0
	if st.TimesUsed > 1 {
		rate = 1 - float64(st.TimesUsed)*0.1 + 0.1
		if rate < 0 {
			rate = 0
		}
	}
	points := int64(math.Floor((22 + 4*float64(pass)) * rate))
	if points > 166 {
		points = 166
	}
	if points <= 0 {
		points = 1
	}
	return points
}

// settleStage 对应 Sword::updateFightPoint: 只把本场超过今日最高的增量计入周榜。
func (s *Service) settleStage(st *state) {
	if st.StageRenqi > st.TodayMaxPoint {
		st.WeekRenqi += st.StageRenqi - st.TodayMaxPoint
		st.TodayMaxPoint = st.StageRenqi
	}
	if st.WeekRenqi > st.HistoryRenqi {
		st.HistoryRenqi = st.WeekRenqi
	}
}

// Report 实现 POST /api/v5/report_fight_result2。
func (s *Service) Report(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	result := strings.TrimSpace(paramString(params, "result"))
	switch result {
	case "win", "lose", "cancel", "run":
	default:
		return nil, failf(codeBusiness, ErrInvalidRequest, "invalid param")
	}
	fid := intParam(params, "fid")
	id := intParam(params, "id")
	if fid <= 0 || id <= 0 {
		return nil, failf(codeBusiness, ErrInvalidRequest, "invalid param")
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	sig := fmt.Sprintf("%d|%d|%s", fid, id, result)
	actor := roledata.Identity{AccountID: accountID, UserID: userID}
	reportedAt := s.now()
	out := map[string]any{}
	err := s.roles.InTransaction(ctx, []roledata.Identity{actor}, func(tx *roledata.Transaction) error {
		role, err := tx.Load(ctx, actor)
		if err != nil {
			return err
		}
		st, err := loadState(role)
		if err != nil {
			return err
		}
		s.rollState(ctx, accountID, userID, &st, reportedAt)
		now := reportedAt.Unix()

		if st.LastReport != nil && st.LastReport.Sig == sig && now-st.LastReport.At <= maxReportReplay {
			out = cloneMap(st.LastReport.Data)
			return nil
		}
		if st.FightID != id || st.FID != fid {
			return failf(codeBusiness, ErrInvalidRequest, "invalid param")
		}
		pass := st.FightRound
		if pass < 1 {
			pass = 1
		}
		base := s.fightPoints(&st, pass)
		renqiDelta := int64(math.Floor(floatParam(params, "renqi_delta")))

		switch result {
		case "win":
			total := base + renqiDelta
			if pass > 38 {
				total = base + (36-pass)*15
			}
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
			st.WinPoints = total
			st.LosePoints = 0
			st.WinTimes = pass
			st.StageRenqi += total
			s.settleStage(&st)
			out = map[string]any{
				"win_points":      total,
				"win_times":       pass,
				"current_cnt":     pass,
				"renqi":           st.WeekRenqi,
				"result":          "win",
				"id":              id,
				"fid":             fid,
				"stage_renqi":     st.StageRenqi,
				"today_max_point": st.TodayMaxPoint,
			}
		case "lose", "run":
			baseLose := base / 2
			total := renqiDelta
			if st.WeekRenqi > 0 && st.WeekRenqi-baseLose > 15000 {
				total -= baseLose
			}
			st.LosePoints = total
			st.WinPoints = 0
			st.StageRenqi += total
			out = map[string]any{
				"current_time":    now,
				"expired_time":    now + s.content.FightWindowSeconds,
				"lose_points":     total,
				"current_cnt":     pass,
				"renqi":           st.WeekRenqi,
				"result":          result,
				"id":              id,
				"fid":             fid,
				"stage_renqi":     st.StageRenqi,
				"today_max_point": st.TodayMaxPoint,
			}
			if result == "run" {
				s.settleStage(&st)
				st.OnStage = false
				st.StageRenqi = 0
				st.CurrentCnt = 0
			}
		case "cancel":
			s.settleStage(&st)
			st.OnStage = false
			st.StageRenqi = 0
			st.CurrentCnt = 0
			st.FightRound = 0
			out = map[string]any{}
		}
		st.FightID = 0
		st.CardID = 0
		st.LastReport = &reportRecord{Sig: sig, At: now, Data: cloneMap(out)}
		var recipient roledata.Identity
		if opponent := st.WatchedOpponent; opponent != nil && (result == "lose" || result == "run") {
			recipient = roledata.Identity{AccountID: opponent.AccountID, UserID: opponent.UserID}
		}
		if err := feed.Record(ctx, tx.SQL, feed.Result{
			Player: role.String("name"), Opponent: st.LastOpponent, Outcome: result, At: reportedAt, Recipient: recipient,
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

// OutStage 实现 GET /api/v5/get_out_fight_stage。
func (s *Service) OutStage(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	out, err := s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) (any, error) {
		s.settleStage(st)
		st.OnStage = false
		st.FightID = 0
		st.FightRound = 0
		st.CurrentCnt = 0
		st.StageRenqi = 0
		st.ChallengeCnt = 0
		return map[string]any{
			"today_max_point": st.TodayMaxPoint,
			"week_point":      st.WeekRenqi,
		}, nil
	})
	if err != nil {
		return nil, err
	}
	return out.(map[string]any), nil
}

// ---------------------------------------------------------------------------
// 观战 / 卡牌
// ---------------------------------------------------------------------------

// CanWatch 实现 GET /api/v5/can_watch_fight。
func (s *Service) CanWatch(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	out, err := s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) (any, error) {
		now := s.nowUnix()
		if st.Watch.Active && st.Watch.Expired > now {
			return nil, failWithData(codePendingFight, map[string]any{"fid": st.Watch.FID},
				ErrInvalidRequest, "already in watch fight")
		}
		if st.Watch.Seconds > s.content.DailyWatchSeconds {
			return nil, failf(codeBusiness, ErrInvalidRequest, "每天只能观战8个小时，请明日再次观战。")
		}
		// 23 点后比武擂台关闭（客户端对 errcode 6 有专用提示分支）。
		if s.fightClosed() {
			return nil, failf(codeFightClosed, ErrInvalidRequest, closedFightMessage)
		}
		return map[string]any{}, nil
	})
	if err != nil {
		return nil, err
	}
	return out.(map[string]any), nil
}

// Watch 实现 POST /api/v5/watch_fight。
func (s *Service) Watch(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	if s.fightClosed() {
		return nil, failf(codeFightClosed, ErrInvalidRequest, closedFightMessage)
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	out, err := s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) (any, error) {
		now := s.nowUnix()
		if st.Watch.Active && st.Watch.Expired > now {
			return nil, failWithData(codePendingFight, map[string]any{"fid": st.Watch.FID},
				ErrInvalidRequest, "already in watch fight")
		}
		if st.Watch.Seconds > s.content.DailyWatchSeconds {
			return nil, failf(codeChallengeMax, ErrInvalidRequest, "每天只能观战8个小时，请明日再次观战。")
		}
		if st.Watch.FID <= 0 {
			st.JoinSeq++
			st.Watch.FID = 600000 + st.JoinSeq
		}
		st.Watch.Start = now
		st.Watch.Expired = now + s.content.WatchSeconds
		st.Watch.Active = true
		return map[string]any{
			"current_time": now,
			"expired_time": st.Watch.Expired,
			"fid":          st.Watch.FID,
		}, nil
	})
	if err != nil {
		return nil, err
	}
	return out.(map[string]any), nil
}

// Unwatch 实现 POST /api/v5/unwatch_fight。
func (s *Service) Unwatch(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	fid := intParam(params, "fid")
	unwatchTime := intParam(params, "unwatch_time")

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	out, err := s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) (any, error) {
		if st.Watch.FID <= 0 || fid != st.Watch.FID {
			return nil, failf(codeBusiness, ErrInvalidRequest, "invalid param")
		}
		now := s.nowUnix()
		end := unwatchTime
		if end <= 0 {
			end = now
		}
		seconds := end - st.Watch.Start
		if seconds < 0 {
			seconds = 0
		}
		if seconds > s.content.WatchSeconds {
			seconds = s.content.WatchSeconds
		}
		st.Watch.Seconds += seconds
		st.Watch.Active = false
		st.Watch.Start = 0
		st.Watch.Expired = 0
		return map[string]any{}, nil
	})
	if err != nil {
		return nil, err
	}
	return out.(map[string]any), nil
}

// UseCard 实现 POST /api/v5/use_fight_card。
func (s *Service) UseCard(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	fid := intParam(params, "fid")
	cardID := intParam(params, "card_id")
	if cardID <= 0 || cardID > 8 {
		return nil, failf(codeBusiness, ErrInvalidRequest, "invalid param")
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	out, err := s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) (any, error) {
		if st.FID <= 0 || fid != st.FID {
			return nil, failf(codeBusiness, ErrInvalidRequest, "invalid param")
		}
		st.CardID = cardID
		st.CardUsed++
		if cardID == 8 {
			// 金蝉脱壳: 下次上台不消耗次数, 并从当前回合继续。
			st.JumpPending = true
			st.CardPass = s.lastRound(st)
		}
		return map[string]any{"card_id": cardID}, nil
	})
	if err != nil {
		return nil, err
	}
	return out.(map[string]any), nil
}

// ---------------------------------------------------------------------------
// 奖励
// ---------------------------------------------------------------------------

func (s *Service) currentRank(st *state, userID int64, local []localParticipant) int64 {
	return rankOf(st.WeekRenqi, s.ranking(st, userID, 2, local))
}

// lastPair 返回上一周的最终人气与固化名次。没有上一周记录时返回 0/0
// （不拿本周数据冒充上周）；名次缺失时按实际垫底 bottom 处理，绝不默认第 1。
func lastPair(st *state, bottom int64) (renqi, rank int64) {
	renqi = st.LastWeekRenqi
	if renqi <= 0 {
		return 0, 0
	}
	rank = st.LastWeekSort
	if rank <= 0 {
		if bottom < 1 {
			bottom = 1
		}
		rank = bottom
	}
	return renqi, rank
}

func (s *Service) rewardString(group RewardGroup, tier RewardTier) string {
	parts := make([]string, 0, len(tier.Items)+2)
	ids := make([]string, 0, len(tier.Items))
	for id, count := range tier.Items {
		if count > 0 {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		name, color := itemName(id)
		parts = append(parts, fmt.Sprintf("%s%sDWT:x%d", color, name, tier.Items[id]))
	}
	parts = append(parts,
		fmt.Sprintf("HIW碎银DWT:%d", tier.Money),
		fmt.Sprintf("HIY元宝DWT:%d", tier.Yuanbao))
	return strings.Join(parts, "，")
}

func danyaoOf(tier RewardTier) map[string]int64 {
	out := make(map[string]int64, len(tier.Items))
	for id, count := range tier.Items {
		if count > 0 {
			out[id] = count
		}
	}
	return out
}

// RewardList 实现 GET /api/v5/get_fight_reward_list。
func (s *Service) RewardList(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	local, err := s.localParticipants(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	out, err := s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) (any, error) {
		entries := s.ranking(st, userID, 2, local)
		rank := rankOf(st.WeekRenqi, entries)
		bottom := int64(len(entries) + 1)
		st.LastSort = rank
		if st.Reward.IsGet {
			return nil, failf(codeBusiness, ErrRewardClaimed, "本周奖励已经领取过了")
		}
		renqi, lastRank := lastPair(st, bottom)
		if renqi <= 0 || lastRank <= 0 {
			return nil, failf(codeBusiness, ErrNoReward, "上轮人气未达到1200，无论剑奖励可领。")
		}
		group, tier, ok := s.content.rewardRule(renqi, lastRank)
		if !ok {
			return nil, failf(codeBusiness, ErrNoReward, "上轮人气未达到1200，无论剑奖励可领。")
		}
		return map[string]any{
			"is_get":        "N",
			"last_renqi":    renqi,
			"last_sort":     lastRank,
			"reward":        s.rewardString(group, tier),
			"current_renqi": st.WeekRenqi,
			"current_sort":  rank,
			"money":         tier.Money,
			"yuanbao":       tier.Yuanbao,
			"danyao":        danyaoOf(tier),
		}, nil
	})
	if err != nil {
		return nil, err
	}
	return out.(map[string]any), nil
}

// ClaimReward 实现 POST /api/v5/get_fight_reward。trans_id 是官方交易凭证,
// 同一凭证重放返回上次结果, 不同凭证在领取后一律拒绝。
func (s *Service) ClaimReward(ctx context.Context, accountID string, userID int64, transID string) (map[string]any, error) {
	transID = strings.TrimSpace(transID)
	if transID == "" {
		return nil, failf(codeInvalidParam, ErrInvalidRequest, "invalid param")
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	_, st, err := s.load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	if st.Reward.IsGet {
		if st.Reward.TransID == transID {
			return map[string]any{
				"reward_list": st.Reward.RewardLog,
				"renqi":       st.Reward.Renqi,
				"danyao":      st.Reward.Danyao,
			}, nil
		}
		return nil, failf(codeBusiness, ErrRewardClaimed, "你没有奖励可领或已经领取。")
	}
	local, err := s.localParticipants(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	entries := s.ranking(&st, userID, 2, local)
	bottom := int64(len(entries) + 1)
	renqi, lastRank := lastPair(&st, bottom)
	if renqi <= 0 || lastRank <= 0 {
		return nil, failf(codeBusiness, ErrNoReward, "你没有奖励可领或已经领取。")
	}
	_, tier, ok := s.content.rewardRule(renqi, lastRank)
	if !ok {
		return nil, failf(codeBusiness, ErrNoReward, "你没有奖励可领或已经领取。")
	}

	lines := []string{
		fmt.Sprintf("获取银钱奖励%d", tier.Money),
		fmt.Sprintf("获取元宝奖励%d", tier.Yuanbao),
	}
	ids := make([]string, 0, len(tier.Items))
	for id, count := range tier.Items {
		if count > 0 {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		name, _ := itemName(id)
		lines = append(lines, fmt.Sprintf("获取%s x%d", name, tier.Items[id]))
	}

	chargeKey := ""
	if tier.Yuanbao > 0 {
		chargeKey = fmt.Sprintf("biwu:reward:%s:%d:%s:%s", accountID, userID, st.Week, transID)
		if _, err := s.ledger.Credit(ctx, wallet.Entry{
			IdempotencyKey: chargeKey,
			AccountID:      accountID,
			RoleID:         roleBucket(userID),
			Currency:       wallet.AccountCurrency,
			Amount:         tier.Yuanbao,
			Reference:      "biwu:reward",
		}); err != nil {
			return nil, fmt.Errorf("biwu: crediting reward yuanbao: %w", err)
		}
	}

	err = s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		s.rollState(ctx, accountID, userID, &st, s.now())
		if st.Reward.IsGet {
			return failf(codeBusiness, ErrRewardClaimed, "你没有奖励可领或已经领取。")
		}
		if tier.Money > 0 {
			if _, err := role.AddCurrency("money", tier.Money, 0); err != nil {
				return err
			}
		}
		for _, id := range ids {
			role.AddItem(id, tier.Items[id])
		}
		st.Reward = rewardState{
			IsGet:     true,
			GetTime:   s.nowUnix(),
			TransID:   transID,
			Week:      st.Week,
			Renqi:     renqi,
			Money:     tier.Money,
			Yuanbao:   tier.Yuanbao,
			Danyao:    danyaoOf(tier),
			RewardLog: lines,
		}
		return saveState(role, st)
	})
	if err != nil {
		if chargeKey != "" {
			s.refund(ctx, accountID, userID, tier.Yuanbao, chargeKey)
		}
		return nil, err
	}
	return map[string]any{
		"reward_list": lines,
		"renqi":       renqi,
		"danyao":      danyaoOf(tier),
	}, nil
}

// RewardNotice 实现 GET /api/v5/get_fight_reward_notice。
func (s *Service) RewardNotice() map[string]any {
	return map[string]any{"notice": s.content.Notice}
}

// AddRecord 实现 GET /api/v5/add_record/{type} (每日论剑统计)。
func (s *Service) AddRecord(ctx context.Context, accountID string, userID int64, key string) (map[string]any, error) {
	key = strings.TrimSpace(key)
	out, err := s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) (any, error) {
		if key == "" {
			return map[string]any{}, nil
		}
		if len(key) > maxRecordKeyChars {
			key = key[:maxRecordKeyChars]
		}
		st.Records[key]++
		return map[string]any{}, nil
	})
	if err != nil {
		return nil, err
	}
	return out.(map[string]any), nil
}
