package groupfight

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
)

// Service 是分组对抗的领域入口。
//
// 官方把玩家对战数据放在 Redis hash Module:GroupFight:Users:<uid>, 房间、
// 段位集合、排行榜、奖励缓存与酒令放在其它 Redis key, 循环结算写 admin 库
// 的 tbl_group_room_info/tbl_group_user_info/tbl_reward_*。本服:
//   - 玩家本轮数据落在角色档 _groupfight;
//   - 房间/排行/段位/奖励缓存是进程内状态, 结算时整体清空;
//   - 结算奖励通过 economy 直接发到角色物品栏 (官方写奖励表等领奖流程);
//   - 元宝扣费走 economy (钱包 + 角色档投影), 不伪造货币。
type Service struct {
	roles    *roledata.Service
	economy  *economy.Service
	ledger   *wallet.Ledger
	versions *dataver.Counter
	content  *Content
	log      *slog.Logger
	now      func() time.Time
	random   func(int) int

	mu              sync.Mutex
	rooms           map[string]*roomState
	current         map[int64]string
	roomSeq         int64
	roomCount       map[int64]int64
	segBuffs        map[int64]*segmentBuff
	segRewards      map[int64]map[string]*cachedReward
	lastJiulingSlot string
}

// Option 配置服务。
type Option func(*Service)

// WithClock 注入时钟, 测试用于跨日/跨结算周期。
func WithClock(now func() time.Time) Option {
	return func(s *Service) {
		if now != nil {
			s.now = now
		}
	}
}

// WithRand 注入随机源 (返回 [0,n) 的值), 测试用于固定酒令/奖励/概率分支。
func WithRand(random func(int) int) Option {
	return func(s *Service) {
		if random != nil {
			s.random = random
		}
	}
}

// NewService 构造领域服务; roles/economy/content/versions 必须非空。
func NewService(
	roles *roledata.Service,
	eco *economy.Service,
	ledger *wallet.Ledger,
	versions *dataver.Counter,
	content *Content,
	log *slog.Logger,
	opts ...Option,
) (*Service, error) {
	switch {
	case roles == nil:
		return nil, errors.New("groupfight: roledata service is required")
	case eco == nil:
		return nil, errors.New("groupfight: economy service is required")
	case versions == nil:
		return nil, errors.New("groupfight: dataver counter is required")
	case content == nil:
		return nil, errors.New("groupfight: content is required")
	}
	if log == nil {
		log = slog.Default()
	}
	service := &Service{
		roles:      roles,
		economy:    eco,
		ledger:     ledger,
		versions:   versions,
		content:    content,
		log:        log,
		now:        time.Now,
		random:     defaultRandom,
		rooms:      map[string]*roomState{},
		current:    map[int64]string{},
		roomCount:  map[int64]int64{},
		segBuffs:   map[int64]*segmentBuff{},
		segRewards: map[int64]map[string]*cachedReward{},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(service)
		}
	}
	return service, nil
}

var defaultRandom = func(n int) int {
	if n <= 0 {
		return 0
	}
	return int(time.Now().UnixNano() % int64(n))
}

// JoinRoom 实现 GET /api/v5/join_room (GroupFightController::joinRoom)。
func (s *Service) JoinRoom(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	var out map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		st.prepare(now)
		if !st.Joined {
			applyProfile(&st, role, userID, now)
			st.Joined = true
		}
		st.pruneBuffs(now)
		room := s.joinRoomLocked(&st, accountID, now)
		out = s.joinPayloadLocked(&st, room, now)
		return saveState(role, st)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Board 实现 GET /api/v5/get_roomsort (GroupFightController::getFightBoard)。
//
// 官方先刷新本房间排行再读取; 本服排行榜按玩家当前积分/酒筹即时计算,
// 因此读取即最新。没有房间时返回官方空结构 {room:[], userlist:[]}。
func (s *Service) Board(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	_, st, err := s.loadRawState(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	st.prepare(now)
	room := s.roomOfLocked(st.RoomID)
	if room == nil || len(room.Members) == 0 {
		return map[string]any{"room": []any{}, "userlist": []any{}}, nil
	}
	entries := s.boardEntriesLocked(ctx, room)
	userlist := make([]any, 0, min(len(entries), boardLimit))
	for index, entry := range entries {
		if index >= boardLimit {
			break
		}
		member := defaultState()
		if _, loaded, err := s.loadRawState(ctx, entry.Member.Account, entry.Member.UserID); err == nil {
			member = loaded
		}
		payload := member.userPayload()
		payload["sort"] = index + 1
		payload["buffer"] = member.bufferPayload(now)
		if role, err := s.roles.Load(ctx, entry.Member.Account, entry.Member.UserID); err == nil {
			if name := role.String("name"); name != "" {
				payload["name"] = name
			}
			if role.Int("lv") > 0 {
				payload["lv"] = role.Int("lv")
			}
			if sex := role.String("sex"); sex != "" {
				payload["sex"] = sex
			}
		}
		userlist = append(userlist, payload)
	}
	return map[string]any{
		"room":       s.roomInfoLocked(room, now),
		"userlist":   userlist,
		"count_time": sessionCycle(now).End.Format("2006-01-02 15:04:05"),
	}, nil
}

// FightProcess 实现 POST /api/v5/fight_process。
func (s *Service) FightProcess(ctx context.Context, accountID string, userID int64, req fightRequest) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	_, home, err := s.loadRawState(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	home.prepare(now)
	if req.Opponent == userID {
		// 官方没有显式拦截自我挑战, 但那会让同一角色档被读成两个副本并互相
		// 覆盖; 本服按"对手不存在"拒绝。
		return nil, failf(nil, "对手不存在")
	}

	switch req.Action {
	case actionStartFight:
		return s.startFightLocked(ctx, accountID, userID, home, req, now)
	case actionUploadFight:
		return s.uploadFightLocked(ctx, accountID, userID, home, req, now)
	default:
		return nil, failf(nil, "went wrong")
	}
}

func (s *Service) startFightLocked(
	ctx context.Context,
	accountID string,
	userID int64,
	home state,
	req fightRequest,
	now time.Time,
) (map[string]any, error) {
	if home.HasFirstPromotion == 1 {
		return nil, failf(nil, "你已经晋级了，无法向其它玩家发起挑战")
	}
	_, opponent, err := s.loadRawState(ctx, accountID, req.Opponent)
	if err != nil {
		return nil, failf(err, "对手不存在")
	}
	opponent.prepare(now)
	if opponent.HasFirstPromotion == 1 {
		return nil, failf(nil, "对方已经成功晋级，无法向它进行挑战")
	}
	if isStopFightingTime(now) {
		return nil, failf(nil, "现在是休战时间，不能开战")
	}
	if !opponent.Joined {
		return nil, failf(nil, "对手不存在")
	}
	if home.LastFightUID == req.Opponent && now.Unix()-home.LastFightTime < intervalMinutes*60 {
		return nil, failf(nil, "不能频繁挑战同一个对手，请三分钟之后再来")
	}
	if !req.OffLine {
		return map[string]any{}, nil
	}
	room := s.roomOfLocked(home.RoomID)
	if !s.roomHasMember(room, accountID, req.Opponent) {
		return nil, failf(nil, "获取玩家信息失败")
	}
	return s.staticUserDataLocked(ctx, accountID, req.Opponent, now)
}

func (s *Service) uploadFightLocked(
	ctx context.Context,
	accountID string,
	userID int64,
	home state,
	req fightRequest,
	now time.Time,
) (map[string]any, error) {
	if req.Ret != resultWin && req.Ret != resultLose {
		return nil, failf(nil, "wrong result type")
	}
	_, opponent, err := s.loadRawState(ctx, accountID, req.Opponent)
	if err != nil {
		return nil, failf(err, "上传失败")
	}
	opponent.prepare(now)
	if !opponent.Joined {
		return nil, failf(nil, "上传失败")
	}

	sig := strconv.FormatInt(req.Opponent, 10) + "|" + req.Ret
	if report := home.LastReport; report != nil && report.Sig == sig && now.Unix()-report.At < 60 {
		return reportPayload(report), nil
	}

	buffs := s.segmentBuffsLocked(home.SID, now)
	room := s.roomOfLocked(home.RoomID)
	home.consumeWineItem02(now)
	opponent.consumeWineItem02(now)

	var (
		point   int64
		jiuchou int64
		win     bool
	)
	if req.Ret == resultWin {
		win = true
		point, jiuchou = s.applyWin(&home, &opponent, buffs, room, now)
	} else {
		point, jiuchou = s.applyLose(&home, &opponent, buffs, now)
	}

	home.LastReport = &reportState{
		Sig:       sig,
		At:        now.Unix(),
		Win:       win,
		Point:     point,
		Jiuchou:   jiuchou,
		WinsTimes: boolInt(win),
		OppName:   opponent.UserName,
	}

	if err := s.storeState(ctx, accountID, userID, home); err != nil {
		return nil, err
	}
	if err := s.storeState(ctx, accountID, req.Opponent, opponent); err != nil {
		return nil, err
	}
	return reportPayload(home.LastReport), nil
}

func reportPayload(report *reportState) map[string]any {
	return map[string]any{
		"win":        report.Win,
		"point":      report.Point,
		"jiuchou":    report.Jiuchou,
		"wins_times": report.WinsTimes,
		"opp_name":   report.OppName,
	}
}

// applyWin 复现 User::win + getWinJiuChou + 连胜奖励 + 黄金时间。
func (s *Service) applyWin(home *state, opponent *state, buffs []string, room *roomState, now time.Time) (int64, int64) {
	extraPoint, extraJiuchou := s.battleJiuling(home, buffs, 1, true)
	steal := s.stealJiuchou(opponent, buffs, now)
	point := s.basePoints(100, now) + extraPoint
	jiuchou := steal + extraJiuchou

	home.addPoints(point, now)
	home.Jiuchou += jiuchou
	home.HomeFightTimes++
	home.HomeWinTimes++
	home.LastFightUID = memberID(opponent)
	home.LastFightTime = now.Unix()

	home.addContinueWin(memberID(opponent))
	home.Wins = append(home.Wins, memberID(opponent))

	previous := home.ContinueWinTimes
	unique := home.continuedWins()
	home.ContinueWinTill6 = unique
	if previous < winSixTimes {
		home.ContinueWinTimes = unique
	}
	if previous > home.MaxContinueWin {
		home.MaxContinueWin = previous
	}
	if home.ContinueWinTill6 >= winThreeTimes && home.RewardThreeFlag != 1 {
		home.RewardThreeFlag = 1
		home.WinThreeTimes++
		home.Jiuchou += winThreeJiuchou
	}
	if home.ContinueWinTill6 >= winSixTimes {
		home.Jiuchou += winSixJiuchou
		home.WinSixTimes++
		home.RewardThreeFlag = 0
		home.ContinueWinTill6 = 0
		home.ContinueWins = nil
	}
	// 官方 checkContinueWinTimes 用更新前的 continue_win 判定六连胜, 导致该
	// 晋级资格永远拿不到; 这里用更新后的场数 (修正官方 bug, 见 doc.go)。
	if home.HomeFightTimes == winSixTimes &&
		home.ContinueWinTimes >= winSixTimes &&
		s.winsAllOthers(*home, room) &&
		(room == nil || !room.HasFirstWinner) {
		home.grantPromotion(now)
	}

	goldPoint, goldJiuchou := s.goldBattle(home, now)
	point += goldPoint
	jiuchou += goldJiuchou
	return point, jiuchou
}

// applyLose 复现 User::lose: 主场得 5 分, 对手得 10 分, 连胜清零。
func (s *Service) applyLose(home *state, opponent *state, buffs []string, now time.Time) (int64, int64) {
	point, _ := s.battleJiuling(home, buffs, 0, true)
	point += s.basePoints(5, now)
	home.addPoints(point, now)
	home.HomeFightTimes++
	home.LastFightUID = memberID(opponent)
	home.LastFightTime = now.Unix()
	home.resetContinueWin()
	home.Lose = append(home.Lose, memberID(opponent))

	opponent.addPoints(s.basePoints(10, now), now)

	_, goldJiuchou := s.goldBattle(home, now)
	return point, goldJiuchou
}

// stealJiuchou 复现 User::getWinJiuChou: 对手没有酒筹时不扣; 兽首尊/酒令
// 可能让对手保住酒筹。
func (s *Service) stealJiuchou(opponent *state, buffs []string, now time.Time) int64 {
	if opponent.Jiuchou <= 0 {
		return 0
	}
	// jiuling30: 官府玩家战败有几率不掉酒筹。官方实现是 rand(1,100) >= 10,
	// 实际约 91%, 与注释的 10% 相反; 这里保持官方代码行为。
	if buffsContain(buffs, "jiuling30") && opponent.Menpai == "guanfu" && s.rand100() >= 10 {
		return 0
	}
	if def, ok := s.content.Buff("wine_item01"); ok && opponent.hasBuff("wine_item01", now) && s.rand100() >= def.JiuchouPercent {
		return 0
	}
	opponent.Jiuchou--
	return 1
}

// battleJiuling 复现 Jiuling::addJiulingEffect 里与主动战斗相关的酒令。
func (s *Service) battleJiuling(user *state, buffs []string, ret int64, isHome bool) (int64, int64) {
	var point, jiuchou int64
	for _, id := range buffs {
		switch id {
		case "jiuling17", "jiuling18", "jiuling19":
			if ret == 1 && isHome && menpaiInGroup(user.Menpai, id) {
				point += 20
			}
		case "jiuling24":
			if ret == 1 && isHome {
				point += 10
			}
		case "jiuling21":
			if ret == 1 && isHome && containsString(user.Meridian, "fulingyin") && s.rand100() >= 10 {
				jiuchou++
			}
		case "jiuling26":
			if ret == 1 && isHome && s.rand100() >= 10 {
				jiuchou++
			}
		}
	}
	return point, jiuchou
}

func menpaiInGroup(menpai, buff string) bool {
	switch buff {
	case "jiuling17":
		return containsString(justiceMenpai, menpai)
	case "jiuling18":
		return containsString(evilMenpai, menpai)
	case "jiuling19":
		return containsString(neutralMenpai, menpai)
	}
	return false
}

var (
	justiceMenpai = []string{"shaolin", "quanzhen", "emei", "wudang", "kunlun", "kongtong", "riyueshenjiao"}
	neutralMenpai = []string{"guanfu", "dali", "gaibang", "mingjiao", "tangmen", "taohuadao", "gumu", "haijing", "tianshan"}
	evilMenpai    = []string{"wudu", "tiezhang", "xingxiu", "baituoshan", "mizong", "youming"}
)

func (s *Service) basePoints(base int64, now time.Time) int64 {
	if isGoldTime(now) {
		return base * 3 / 2
	}
	return base
}

// goldBattle 复现 GoldTime::joinBattle: 20:00-21:30 每 10 场额外 1 酒筹,
// 每晚最多 3 次; 胜负都计数。
func (s *Service) goldBattle(home *state, now time.Time) (int64, int64) {
	if !isGoldTime(now) {
		return 0, 0
	}
	day := now.Format("20060102")
	if home.GoldDay != day {
		home.GoldDay = day
		home.GoldHistory = 0
		home.GoldGrants = 0
	}
	home.GoldHistory++
	if home.GoldHistory >= 10 && home.GoldGrants < 3 {
		home.GoldHistory = 0
		home.GoldGrants++
		home.Jiuchou++
		return 0, 1
	}
	return 0, 0
}

func (s *Service) winsAllOthers(home state, room *roomState) bool {
	if room == nil {
		return false
	}
	beaten := make([]int64, 0, len(home.Wins))
	beaten = append(beaten, home.Wins...)
	others := make([]int64, 0, len(room.Members))
	for _, member := range room.Members {
		if member.UserID != memberID(&home) {
			others = append(others, member.UserID)
		}
	}
	sort.Slice(beaten, func(i, j int) bool { return beaten[i] < beaten[j] })
	sort.Slice(others, func(i, j int) bool { return others[i] < others[j] })
	if len(beaten) != len(others) {
		return false
	}
	for i := range beaten {
		if beaten[i] != others[i] {
			return false
		}
	}
	return true
}

func (s *Service) staticUserDataLocked(ctx context.Context, accountID string, opponent int64, now time.Time) (map[string]any, error) {
	role, opponentState, err := s.loadRawState(ctx, accountID, opponent)
	if err != nil {
		return nil, failf(err, "获取对手失败，请重试")
	}
	out := map[string]any{}
	for _, key := range staticUserFields {
		if value, ok := role.Doc[key]; ok {
			out[key] = value
		}
	}
	out["buffer"] = opponentState.bufferPayload(now)
	return out, nil
}

// staticUserFields 是官方 Fight::getStaticUserData 缓存的属性白名单。
var staticUserFields = []string{
	"userid", "int", "con", "dex", "str", "looks", "fuyuan", "lv", "sex",
	"name", "age", "exp", "equips", "items", "skillPrepare", "skills",
	"secInt", "secDex", "secStr", "family", "neiliMax", "neili", "qi",
	"qiMax", "jiaLi", "shenBingweapon",
}

// BuyBuff 实现 POST /api/v5/buy_buff (GroupFightController::buyBuff)。
func (s *Service) BuyBuff(ctx context.Context, accountID string, userID int64, buffID string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if strings.TrimSpace(buffID) == "" {
		return nil, failf(nil, "valid param")
	}
	now := s.now()
	_, st, err := s.loadRawState(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	st.prepare(now)
	if st.HasFirstPromotion == 1 {
		return nil, failf(nil, "你已经晋级了，无法购买特殊效果")
	}
	if st.hasBuff(buffID, now) {
		return nil, failf(nil, "你当前已经有此特殊效果，无法购买")
	}
	def, ok := s.content.Buff(buffID)
	if !ok {
		return nil, failf(nil, "购买出错")
	}
	if err := s.spendYuanbao(ctx, accountID, userID, def.Price); err != nil {
		return nil, err
	}
	_, err = s.updateState(ctx, accountID, userID, func(_ *roledata.Role, fresh *state) error {
		if fresh.HasFirstPromotion == 1 {
			return failf(nil, "你已经晋级了，无法购买特殊效果")
		}
		if fresh.hasBuff(buffID, now) {
			return failf(nil, "你当前已经有此特殊效果，无法购买")
		}
		fresh.addBuff(def, now)
		return nil
	})
	if err != nil {
		return nil, failf(err, "购买效果失败")
	}
	return map[string]any{}, nil
}

func (s *Service) spendYuanbao(ctx context.Context, accountID string, userID, amount int64) error {
	if amount <= 0 {
		return nil
	}
	if s.ledger != nil {
		balance, err := s.ledger.Balance(ctx, accountID, roleBucket(userID), wallet.AccountCurrency)
		if err != nil {
			return fmt.Errorf("groupfight: reading yuanbao balance: %w", err)
		}
		if balance < amount {
			return failf(nil, "元宝不足")
		}
	}
	_, err := s.economy.UpdateCurrencies(ctx, accountID, userID, "remove",
		[]economy.CurrencyDelta{{Currency: wallet.AccountCurrency, Amount: amount}}, "")
	if err != nil {
		if errors.Is(err, wallet.ErrInsufficientFunds) || errors.Is(err, roledata.ErrInsufficientCurrency) {
			return failf(err, "元宝不足")
		}
		return fmt.Errorf("groupfight: spending %d yuanbao: %w", amount, err)
	}
	return nil
}

// PointExchange 实现 POST /api/v5/point_exchange。
func (s *Service) PointExchange(ctx context.Context, accountID string, userID int64, itemID string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		return nil, failf(nil, "valid param")
	}
	now := s.now()
	def, ok := s.content.Exchange(itemID)
	if !ok {
		return nil, failf(nil, "valid param")
	}
	var out map[string]any
	_, err := s.updateState(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		if st.Exchange[itemID] >= def.Limit {
			return failf(nil, "已达今日兑换上限")
		}
		if st.Points-def.Point < 0 {
			return failf(nil, "您的积分不足")
		}
		st.addPoints(-def.Point, now)
		st.Exchange[itemID] = st.Exchange[itemID] + 1
		out = map[string]any{
			"spend_point": def.Point,
			"curr_point":  st.Points,
			"left_times":  s.exchangeLimitsLocked(st),
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ExchangeInfo 实现 GET /api/v5/get_exshop_info。
func (s *Service) ExchangeInfo(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	_, st, err := s.loadRawState(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	st.prepare(now)
	return map[string]any{
		"my_points": st.Points,
		"goods":     s.exchangeLimitsLocked(&st),
	}, nil
}

func (s *Service) exchangeLimitsLocked(st *state) map[string]any {
	out := make(map[string]any, len(s.content.exchanges))
	for _, id := range s.content.ExchangeOrder() {
		def := s.content.exchanges[id]
		out[id] = map[string]any{
			"times": def.Limit - st.Exchange[id],
			"point": def.Point,
		}
	}
	return out
}

// RewardList 实现 GET /api/v5/get_group_reward_list (GroupFightController::getRewardList)。
func (s *Service) RewardList(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	_, st, err := s.loadRawState(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	st.prepare(now)
	return s.rewardListLocked(&st, now), nil
}

// rewardListLocked 复现 Reward::getRewardList: 静态段位直接给配置,
// 动态段位优先玩家刷新过的选择, 否则用段位缓存。
func (s *Service) rewardListLocked(st *state, now time.Time) map[string]any {
	def, ok := s.content.Segment(st.SID)
	if !ok {
		return map[string]any{
			"is_static":  int64(1),
			"norReward":  map[string]any{"equipId": nil},
			"headReward": map[string]any{"equipId": nil},
		}
	}
	if def.Static {
		return map[string]any{
			"is_static":  int64(1),
			"norReward":  map[string]any{"equipId": def.NorRewards[0]},
			"headReward": map[string]any{"equipId": def.HeadRewards[0]},
		}
	}
	out := map[string]any{"is_static": int64(0)}
	for _, kind := range []string{"norReward", "headReward"} {
		if pick, ok := st.Rewards[kind]; ok {
			out[kind] = map[string]any{
				"equipId":   pick.EquipID,
				"left_time": nil,
				"is_lock":   int64(1),
			}
			continue
		}
		equip, ttl := s.rewardCacheLocked(st.SID, kind, now)
		out[kind] = map[string]any{
			"equipId":   equip,
			"left_time": ttl,
			"is_lock":   int64(0),
		}
	}
	return out
}

// RefreshReward 实现 POST /api/v5/refresh_group_reward。
func (s *Service) RefreshReward(ctx context.Context, accountID string, userID int64, kind string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	kind = strings.TrimSpace(kind)
	if kind == "" {
		return nil, failf(nil, "valid param")
	}
	cost, known := s.content.RefreshCost(kind)
	if !known {
		return nil, failf(nil, "valid param")
	}
	now := s.now()
	_, st, err := s.loadRawState(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	st.prepare(now)
	def, ok := s.content.Segment(st.SID)
	if !ok {
		return nil, failf(nil, "当前奖励不可刷新")
	}
	if def.Static {
		return nil, failf(nil, "当前奖励不可刷新")
	}
	if st.HasFirstPromotion == 1 {
		return nil, failf(nil, "你已经晋级了，无法刷新奖励")
	}
	if err := s.spendYuanbao(ctx, accountID, userID, cost); err != nil {
		return nil, err
	}
	pool := def.NorRewards
	if kind == "headReward" {
		pool = def.HeadRewards
	}
	equip := ""
	if len(pool) > 0 {
		equip = pool[s.random(len(pool))%len(pool)]
	}
	if _, err := s.updateState(ctx, accountID, userID, func(_ *roledata.Role, fresh *state) error {
		fresh.Rewards[kind] = rewardPick{EquipID: equip, At: now.Unix()}
		return nil
	}); err != nil {
		return nil, failf(err, "刷新失败")
	}
	return map[string]any{
		kind: map[string]any{
			"equipId":   equip,
			"left_time": "null",
			"is_lock":   int64(1),
		},
		"is_static": int64(0),
	}, nil
}

// ChoosePromotion 实现 GET /api/v5/choose_promotion。
func (s *Service) ChoosePromotion(ctx context.Context, accountID string, userID int64) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	_, st, err := s.loadRawState(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	st.prepare(now)
	if !st.hasPromotionTicket(now) {
		return nil, failf(nil, "您没有直接晋级的机会")
	}
	room := s.roomOfLocked(st.RoomID)
	if room != nil && room.HasFirstWinner {
		return nil, failf(nil, "该房间已经有直接晋级的玩家，您无法选择晋级")
	}
	if _, err := s.updateState(ctx, accountID, userID, func(_ *roledata.Role, fresh *state) error {
		fresh.HasFirstPromotion = 1
		fresh.PromotionExpiresAt = 0
		return nil
	}); err != nil {
		return nil, err
	}
	if room != nil {
		room.HasFirstWinner = true
		room.WinnerUID = userID
		room.UpdatedAt = now.Unix()
	}
	// 官方 get_success_info('晋级成功') 的 data 是字符串, 原样返回。
	return "晋级成功", nil
}

// CronJiuling 实现 GET /api/v5/cron_add_jiubuff (GroupFightController::addJiulingEffect)。
//
// 官方 cron 只判断"是否在开战时间"后遍历段位集合触发酒令, 没有幂等保护。
// 本服把触发限制为每个周期每 2 小时一次, 重复调用不重复发奖。
func (s *Service) CronJiuling(ctx context.Context) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	current := sessionCycle(now)
	if !current.Contains(now) {
		return map[string]any{}, nil
	}
	slot := current.Key + ":" + strconv.FormatInt(now.Unix()/7200, 10)
	if s.lastJiulingSlot == slot {
		return map[string]any{}, nil
	}

	roomIDs := make([]string, 0, len(s.rooms))
	for id := range s.rooms {
		roomIDs = append(roomIDs, id)
	}
	sort.Strings(roomIDs)

	seen := map[string]struct{}{}
	for _, roomID := range roomIDs {
		room := s.rooms[roomID]
		if room == nil {
			continue
		}
		buffs := s.segmentBuffsLocked(room.SID, now)
		entries := s.boardEntriesLocked(ctx, room)
		for index, entry := range entries {
			key := entry.Member.Account + ":" + strconv.FormatInt(entry.Member.UserID, 10)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			rank := int64(index + 1)
			if _, err := s.updateState(ctx, entry.Member.Account, entry.Member.UserID, func(_ *roledata.Role, st *state) error {
				applyCrontabJiuling(st, buffs, rank, now)
				return nil
			}); err != nil {
				return nil, err
			}
		}
	}
	s.lastJiulingSlot = slot
	return map[string]any{}, nil
}

// applyCrontabJiuling 复现 CrontabJiuling 的 20/22/23/25/27 号酒令。
func applyCrontabJiuling(st *state, buffs []string, rank int64, now time.Time) {
	for _, id := range buffs {
		switch id {
		case "jiuling20":
			if st.Guanzhi == "Y" {
				st.Jiuchou++
			}
		case "jiuling22":
			st.Jiuchou++
		case "jiuling23":
			st.addPoints(100, now)
		case "jiuling25":
			if rank >= 4 && rank <= 7 {
				st.addPoints(200, now)
				st.Jiuchou++
			}
		case "jiuling27":
			if st.Looks > 30 {
				st.Jiuchou++
			}
		}
	}
}

// CronSettlement 实现 GET /api/v5/cron_gen_group_reward
// (GroupFightController::countGroupFightReward → CountFight::run)。
//
// 官方按房间排名发晋级/参与奖并清空全部房间; 本服把奖励直接落到角色物品栏,
// 每个角色每个周期只判定一次。重复调用在房间清空后返回"没有房间信息",
// 与官方结算后的行为一致。
func (s *Service) CronSettlement(ctx context.Context) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.rooms) == 0 {
		return nil, failf(nil, "没有房间信息")
	}
	now := s.now()
	current := sessionCycle(now)

	roomIDs := make([]string, 0, len(s.rooms))
	for id := range s.rooms {
		roomIDs = append(roomIDs, id)
	}
	sort.Strings(roomIDs)

	for _, roomID := range roomIDs {
		room := s.rooms[roomID]
		if room == nil {
			continue
		}
		successNum := int64(3)
		if room.HasFirstWinner {
			successNum = 2
		}
		entries := s.boardEntriesLocked(ctx, room)
		for index, entry := range entries {
			rank := int64(index + 1)
			if err := s.settleMember(ctx, room, entry, rank, successNum, current, now); err != nil {
				return nil, err
			}
		}
	}

	s.rooms = map[string]*roomState{}
	s.current = map[int64]string{}
	s.roomCount = map[int64]int64{}
	s.segRewards = map[int64]map[string]*cachedReward{}
	return map[string]any{}, nil
}

func (s *Service) settleMember(
	ctx context.Context,
	room *roomState,
	entry boardEntry,
	rank, successNum int64,
	current cycle,
	now time.Time,
) error {
	_, st, err := s.loadRawState(ctx, entry.Member.Account, entry.Member.UserID)
	if err != nil {
		return err
	}
	if st.Settlement != nil && st.Settlement.Cycle == current.Key && st.Settlement.Applied {
		return nil
	}

	rewardIDs := []string(nil)
	levelUp := false
	if st.Settlement != nil && st.Settlement.Cycle == current.Key && !st.Settlement.Applied {
		rewardIDs = st.Settlement.RewardIDs
		levelUp = st.Settlement.LevelUp
	} else {
		levelUp = (st.HomeWinTimes >= winNum && rank <= successNum && room.WinnerUID != entry.Member.UserID) ||
			room.WinnerUID == entry.Member.UserID
		if levelUp {
			rewardIDs = s.settlementRewardsLocked(&st, rank, now)
			if st.SID < s.content.SegmentCount() {
				st.SID++
			}
		} else {
			rewardIDs = []string{"canyujiang"}
		}
		st.Settlement = &settlementState{
			Cycle:     current.Key,
			LevelUp:   levelUp,
			RewardIDs: rewardIDs,
		}
		if err := s.storeState(ctx, entry.Member.Account, entry.Member.UserID, st); err != nil {
			return err
		}
	}

	for _, rewardID := range rewardIDs {
		if strings.TrimSpace(rewardID) == "" {
			continue
		}
		if _, err := s.economy.AddItem(ctx, entry.Member.Account, entry.Member.UserID, rewardID, 1); err != nil {
			return fmt.Errorf("groupfight: granting settlement reward %q: %w", rewardID, err)
		}
	}

	st.roll(current.Key, now)
	st.Settlement.Applied = true
	st.Settlement.RewardIDs = rewardIDs
	return s.storeState(ctx, entry.Member.Account, entry.Member.UserID, st)
}

// settlementRewardsLocked 复现 CountFight::dealReward 的奖励选择。
func (s *Service) settlementRewardsLocked(st *state, rank int64, now time.Time) []string {
	def, ok := s.content.Segment(st.SID)
	if !ok {
		return nil
	}
	nor := def.NorRewards[0]
	head := def.HeadRewards[0]
	if !def.Static {
		if pick, ok := st.Rewards["norReward"]; ok {
			nor = pick.EquipID
		} else {
			nor, _ = s.rewardCacheLocked(st.SID, "norReward", now)
		}
		if pick, ok := st.Rewards["headReward"]; ok {
			head = pick.EquipID
		} else {
			head, _ = s.rewardCacheLocked(st.SID, "headReward", now)
		}
	}
	if st.HasFirstPromotion == 1 || rank > 1 {
		return []string{nor}
	}
	return []string{nor, head}
}

func (s *Service) loadRawState(ctx context.Context, accountID string, userID int64) (*roledata.Role, state, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, state{}, err
	}
	st, err := loadState(role)
	if err != nil {
		return nil, state{}, err
	}
	return role, st, nil
}

func (s *Service) updateState(
	ctx context.Context,
	accountID string,
	userID int64,
	fn func(*roledata.Role, *state) error,
) (state, error) {
	var out state
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		st.prepare(s.now())
		st.pruneBuffs(s.now())
		if err := fn(role, &st); err != nil {
			return err
		}
		out = st
		return saveState(role, st)
	})
	if err != nil {
		return state{}, err
	}
	return out, nil
}

func (s *Service) storeState(ctx context.Context, accountID string, userID int64, st state) error {
	return s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		return saveState(role, st)
	})
}

func (s *Service) rand100() int64 { return int64(s.random(100)) + 1 }

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

// roleBucket 与 economy/wallet 的角色桶命名一致。
func roleBucket(userID int64) string { return strconv.FormatInt(userID, 10) }

// isStopFightingTime 复现 Fight::isStopFightingTime: 00:00-09:00 休战。
func isStopFightingTime(now time.Time) bool {
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	end := start.Add(9 * time.Hour)
	return now.After(start) && !now.After(end)
}

// isGoldTime 复现 GoldTime::isGoldTime: 20:00-21:30。
func isGoldTime(now time.Time) bool {
	begin := time.Date(now.Year(), now.Month(), now.Day(), 20, 0, 0, 0, now.Location())
	end := time.Date(now.Year(), now.Month(), now.Day(), 21, 30, 0, 0, now.Location())
	return now.After(begin) && !now.After(end)
}
