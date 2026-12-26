package selfskill

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/shenbing"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

const (
	qualityRandom = "random"
	qualityTop    = "top"

	// 成功率公式的官方口径 (SelfCreatedwx::setSelfcreativeRates):
	//   rate = 等级成功率 + 招式成功率 + 道具成功率, 不低于基础成功系数。
	// 后台 config_selfwx_base 的数值不在源码包内, 这里取与 fz_api 实机调参
	// 一致的等价系数, doc.go 记录为已知差异。
	rateBaseFloor      = 0.05
	rateRoleLvStandard = 1000.0
	rateRoleLvBase     = 0.25
	rateZhaoBase       = 0.95
	rateZhaoAdjust     = 21.111111

	createCooldown = 5 * time.Second

	unlockColors  = "color"
	unlockSeries  = "series"
	unlockAffixes = "affix"
)

// Service 是自创武学的领域入口。
//
// 账务边界与官方一致:
//   - 书籍/招式/颜料/词缀/描述系列状态在角色档 _selfskill;
//   - 颜料/词缀/描述系列解锁扣账号级元宝 (官方 CurrencyFactory('yuanbao')),
//     同时把余额镜像写回角色档 yuanbao;
//   - 创作/改良卷轴的选中状态由 inherit_skin 的 _inheritskin.propActive 维护,
//     本模块只读取加成并在一次创作后清除。
type Service struct {
	roles      *roledata.Service
	ledger     *wallet.Ledger
	content    *Catalog
	log        *slog.Logger
	now        func() time.Time
	random     Random
	production bool
}

// Option 配置领域服务 (测试用时钟/随机源)。
type Option func(*Service)

// WithClock 替换时钟 (每日创作上限、5 秒创作锁)。
func WithClock(now func() time.Time) Option {
	return func(s *Service) {
		if now != nil {
			s.now = now
		}
	}
}

// WithProduction 设置生产环境; 测试路由只对 uuid 含 fzjhtest 的账号开放。
func WithProduction(production bool) Option {
	return func(s *Service) { s.production = production }
}

// WithRandom 替换随机源。
func WithRandom(random Random) Option {
	return func(s *Service) {
		if random != nil {
			s.random = random
		}
	}
}

// NewService 构造领域服务。
func NewService(roles *roledata.Service, ledger *wallet.Ledger, log *slog.Logger, opts ...Option) (*Service, error) {
	if roles == nil {
		return nil, fmt.Errorf("selfskill: roledata service is required: %w", ErrClosed)
	}
	if log == nil {
		log = slog.Default()
	}
	catalog, err := loadCatalog()
	if err != nil {
		return nil, err
	}
	service := &Service{
		roles:   roles,
		ledger:  ledger,
		content: catalog,
		log:     log,
		now:     time.Now,
		random:  stdRandom{},
	}
	for _, opt := range opts {
		opt(service)
	}
	return service, nil
}

// Content 暴露只读配表, 供测试断言。
func (s *Service) Content() *Catalog { return s.content }

// Books 实现 GET /api/v5/get_books。
func (s *Service) Books(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, err := s.loadRole(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"createdBooks": s.bookList(st.books()),
		"creatingBook": s.creatingPayload(role, st),
	}, nil
}

// CreateZhao 实现 POST /api/v5/create_zhao (官方 getSelfCreativeInfo)。
func (s *Service) CreateZhao(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	methods := intParam(params, "methods")
	if methods <= 0 {
		return nil, fail("参数错误")
	}
	lv := intParam(params, "lv")
	if lv <= 0 {
		lv = 1
	}
	key, fingerprint := replayInfo("create_zhao", params)

	var out map[string]any
	var businessErr error
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if replay, done, err := s.replay(st, key, fingerprint); err != nil {
			return err
		} else if done {
			out = replay
			return nil
		}
		if len(st.books()) >= bookCap {
			businessErr = failf(11, "创作书籍已达上限")
			return nil
		}
		today := s.today()
		if st.dailyBookDay() == today {
			businessErr = failf(10, "今日创作书籍已达上限")
			return nil
		}
		now := s.now()
		if remaining := st.createLockAt() - now.UnixMilli(); remaining > 0 {
			times := int64(math.Ceil(float64(remaining) / 1000))
			businessErr = failData(9, "", map[string]any{"times": times})
			return nil
		}
		// 官方在通过每日/上限检查后立刻落 5 秒创作锁; 之后即使类型错误、
		// 招式已满或掷骰失败也不会提前释放。
		st.setCreateLockAt(now.Add(createCooldown).UnixMilli())
		saveAndFail := func(failure error) error {
			if err := st.save(role); err != nil {
				return err
			}
			businessErr = failure
			return nil
		}

		creating := st.creating()
		var zhaos []any
		if creating != nil {
			if value, _ := toInt64(creating["methods"]); value != methods {
				return saveAndFail(fail("武学类型错误"))
			}
			zhaos = anyList(creating["zhaos"])
			if int64(len(zhaos)) >= s.content.ZhaoMax(methods) {
				return saveAndFail(fail("你的招式已经足够多了。"))
			}
		}
		skill, ok := s.content.SkillByThird(methods)
		if !ok {
			return saveAndFail(failf(2, "自创武学失败6"))
		}
		// 旧档/旧客户端残留的 creating 可能带着失效的 templateId；按本次
		// 上行 methods 对应的官方模板回填，避免客户端 SkillCreator 查不到模板。
		if creating != nil && intValue(creating["templateId"]) != skill.ID {
			creating["templateId"] = skill.ID
		}

		propID := activePropID(role)
		rate := s.successRate(len(zhaos), lv, s.content.PropSuccessRate(propID))
		if s.random.Float64() >= rate {
			// 一次创作只吃一条卷轴, 失败也消耗 (官方 deleteSelfPropKey)。
			clearActiveProp(role)
			out = map[string]any{
				"result":   false,
				"zhaoData": []any{},
				"point":    map[string]any{"liquan": int64(0)},
			}
			st.remember(key, fingerprint, cloneAny(out))
			if err := st.save(role); err != nil {
				return err
			}
			return nil
		}

		quality := s.content.rollQuality(s.random, st.qualityMode())
		zhao, genErr := s.content.newZhao(s.random, methods, lv, quality, int64(len(zhaos))+1)
		if genErr != nil {
			clearActiveProp(role)
			return saveAndFail(genErr)
		}
		if creating == nil {
			creating = map[string]any{
				"id":         strconv.FormatInt(st.newBookID(), 10),
				"templateId": skill.ID,
				"methods":    methods,
				"name":       "无名武学",
				"colorId":    int64(1),
				"outputType": int64(1),
				"createDay":  today,
				"zhaos":      []any{},
				"unlocks":    []any{},
			}
			st.setCreating(creating)
		}
		zhaos = append(zhaos, zhao)
		creating["zhaos"] = zhaos
		clearActiveProp(role)

		out = map[string]any{
			"result": true,
			"zhaoData": map[string]any{
				"id":         payloadID(creating),
				"templateId": intValue(creating["templateId"]),
				"typeId":     methods,
				"outputType": intValueDefault(creating["outputType"], 1),
				"zhaos":      zhao,
			},
			"point": map[string]any{"liquan": int64(0)},
		}
		st.remember(key, fingerprint, cloneAny(out))
		return st.save(role)
	})
	if err != nil {
		return nil, fmt.Errorf("selfskill: creating zhao: %w", err)
	}
	if businessErr != nil {
		return nil, businessErr
	}
	return out, nil
}

// CompleteBook 实现 POST /api/v5/complete_book (官方 getSelfCreatedComplete)。
func (s *Service) CompleteBook(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	name := strings.TrimSpace(strParam(params, "skillName"))
	if name == "" {
		return nil, fail("参数错误")
	}
	if _, hit := shenbing.BlockedWordIn(name); hit {
		return nil, fail(name + "是非法词汇，请更换后再试")
	}
	key, fingerprint := replayInfo("complete_book", params)
	var out map[string]any
	var businessErr error
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if replay, done, err := s.replay(st, key, fingerprint); err != nil {
			return err
		} else if done {
			out = replay
			return nil
		}
		books := st.books()
		if len(books) >= bookCap {
			businessErr = failf(11, "创作书籍已达上限")
			return nil
		}
		today := s.today()
		if st.dailyBookDay() == today {
			businessErr = failf(10, "今日创作书籍已达上限")
			return nil
		}
		for _, book := range books {
			if strings.TrimSpace(toString(book["name"])) == name {
				businessErr = failf(6, "该名称已存在！")
				return nil
			}
		}
		creating := st.creating()
		if creating == nil {
			businessErr = fail("当前没有正在创作的武学")
			return nil
		}
		zhaos := anyList(creating["zhaos"])
		if int64(len(zhaos)) < s.content.Params.CompleteAllNum {
			businessErr = fail(fmt.Sprintf("武学招式未达【%d】招, 无法完成武学创作", s.content.Params.CompleteAllNum))
			return nil
		}
		passive := 0
		for _, entry := range zhaos {
			zhao, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			if intValue(zhao["useType"]) != 1 {
				passive++
			}
		}
		if int64(passive) < s.content.Params.CompleteGeneralNum {
			businessErr = fail(fmt.Sprintf("武学被动招式未达【%d】招, 无法完成武学创作", s.content.Params.CompleteGeneralNum))
			return nil
		}

		creating["name"] = name
		creating["state"] = int64(2)
		st.setCreating(nil)
		books = append(books, creating)
		st.setBooks(books)
		// 官方只在「创作当天完成」时落当天的每日上限缓存。
		if toString(creating["createDay"]) == today {
			st.setDailyBookDay(today)
		}
		clearActiveProp(role)

		book := s.bookPayload(creating)
		out = map[string]any{
			"createdBooks": []any{book},
			"creatingBook": []any{},
		}
		st.remember(key, fingerprint, cloneAny(out))
		return st.save(role)
	})
	if err != nil {
		return nil, fmt.Errorf("selfskill: completing book: %w", err)
	}
	if businessErr != nil {
		return nil, businessErr
	}
	return out, nil
}

// LearnBook 实现 POST /api/v5/learn_book (官方 setSelfLearnBook)。
func (s *Service) LearnBook(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	skillID := strings.TrimSpace(strParam(params, "skillId"))
	if skillID == "" {
		return nil, fail("参数错误")
	}
	key, fingerprint := replayInfo("learn_book", params)
	var out map[string]any
	var businessErr error
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if replay, done, err := s.replay(st, key, fingerprint); err != nil {
			return err
		} else if done {
			out = replay
			return nil
		}
		if creating := st.creating(); creating != nil && matchesSkillID(creating, skillID) {
			businessErr = failf(5, "该书籍尚未完成，无法学习")
			return nil
		}
		book := st.findBook(skillID)
		if book == nil {
			businessErr = fail("参数错误")
			return nil
		}
		bookID := strconv.FormatInt(st.bookID(book), 10)
		if st.hasString("learned", bookID) || truthy(book["learned"]) {
			businessErr = failData(6, "该武学已学习过", map[string]any{
				"createdBooks": []any{s.bookPayload(book)},
				"creatingBook": []any{},
			})
			return nil
		}
		st.addString("learned", bookID)
		book["learned"] = true
		out = map[string]any{
			"createdBooks": []any{s.bookPayload(book)},
			"creatingBook": []any{},
		}
		st.remember(key, fingerprint, cloneAny(out))
		return st.save(role)
	})
	if err != nil {
		return nil, fmt.Errorf("selfskill: learning book: %w", err)
	}
	if businessErr != nil {
		return nil, businessErr
	}
	return out, nil
}

// DeleteBook 实现 POST /api/v5/delete_book (官方 SelfDeleteSkillBook)。
func (s *Service) DeleteBook(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	skillID := strings.TrimSpace(strParam(params, "skillId"))
	if skillID == "" {
		return nil, fail("参数错误")
	}
	key, fingerprint := replayInfo("delete_book", params)
	var out map[string]any
	var businessErr error
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if replay, done, err := s.replay(st, key, fingerprint); err != nil {
			return err
		} else if done {
			out = replay
			return nil
		}
		if creating := st.creating(); creating != nil && matchesSkillID(creating, skillID) {
			businessErr = fail("没有创作完成的书籍不允许删除")
			return nil
		}
		book := st.findBook(skillID)
		if book == nil {
			businessErr = failf(2, "未找到该书籍")
			return nil
		}
		bookID := st.bookID(book)
		remaining := make([]map[string]any, 0, len(st.books()))
		for _, candidate := range st.books() {
			if st.bookID(candidate) == bookID {
				continue
			}
			remaining = append(remaining, candidate)
		}
		st.setBooks(remaining)
		st.removeString("learned", strconv.FormatInt(bookID, 10))
		out = map[string]any{"skillId": skillID}
		st.remember(key, fingerprint, cloneAny(out))
		return st.save(role)
	})
	if err != nil {
		return nil, fmt.Errorf("selfskill: deleting book: %w", err)
	}
	if businessErr != nil {
		return nil, businessErr
	}
	return out, nil
}

// SetZhaoAttr 实现 POST /api/v5/set_zhao_attr (官方 setSelfzhaoAttr)。
func (s *Service) SetZhaoAttr(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	skillID := strings.TrimSpace(strParam(params, "skillId"))
	index := intParam(params, "zhaoIndex")
	if skillID == "" || index <= 0 {
		return nil, fail("参数错误")
	}
	name := strings.TrimSpace(strParam(params, "name"))
	if name != "" {
		if _, hit := shenbing.BlockedWordIn(name); hit {
			return nil, fail(name + "是非法词汇，请更换后再试")
		}
	}
	colorID := intParam(params, "colorId")
	dscID := intParam(params, "dscId")
	key, fingerprint := replayInfo("set_zhao_attr", params)

	var out = map[string]any{}
	var businessErr error
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if replay, done, err := s.replay(st, key, fingerprint); err != nil {
			return err
		} else if done {
			out = replay
			return nil
		}
		creating := st.creating()
		if creating == nil {
			businessErr = fail("当前没有正在创作的武学")
			return nil
		}
		if !matchesSkillID(creating, skillID) {
			businessErr = fail("参数错误1")
			return nil
		}
		zhaos := anyList(creating["zhaos"])
		if index > int64(len(zhaos)) {
			businessErr = fail("参数错误1")
			return nil
		}
		zhao := findZhao(zhaos, index)
		if zhao == nil {
			businessErr = fail("参数错误1")
			return nil
		}
		if name != "" {
			zhao["name"] = name
		}
		if colorID != 0 {
			entry := findListEntry(s.colorList(st), colorID)
			if entry == nil || intValue(entry["state"]) != 1 {
				businessErr = fail("请先解锁该颜色")
				return nil
			}
			zhao["colorId"] = colorID
		}
		if dscID != 0 {
			methods := intValue(creating["methods"])
			entry := findListEntry(s.dscList(st, methods), dscID)
			if entry == nil || intValue(entry["state"]) != 1 {
				businessErr = fail("请先解锁该招式描述")
				return nil
			}
			zhao["dscId"] = dscID
		}
		st.remember(key, fingerprint, cloneAny(out))
		return st.save(role)
	})
	if err != nil {
		return nil, fmt.Errorf("selfskill: setting zhao attr: %w", err)
	}
	if businessErr != nil {
		return nil, businessErr
	}
	return out, nil
}

// SuccessRate 实现 POST /api/v5/get_successRate (官方 getSuccessRates)。
func (s *Service) SuccessRate(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	// 官方 getSuccessRates: lv 为空直接回 errcode 1; 客户端总是带 lv。
	if value, ok := params["lv"]; !ok || value == nil || toString(value) == "" {
		return nil, fail("参数错误")
	}
	lv := intParam(params, "lv")
	role, err := s.loadRole(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	moves := 0
	if creating := st.creating(); creating != nil {
		moves = len(anyList(creating["zhaos"]))
		if methods := intValue(creating["methods"]); methods > 0 {
			if int64(moves) >= s.content.ZhaoMax(methods) {
				return map[string]any{"successRate": float64(0)}, nil
			}
		}
	}
	rate := s.successRate(moves, lv, s.content.PropSuccessRate(activePropID(role)))
	return map[string]any{"successRate": rate}, nil
}

// ZhaoColors 实现 GET /api/v5/get_zhaoColors。
func (s *Service) ZhaoColors(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, err := s.loadRole(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	balance, err := s.yuanbao(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"lists": s.colorList(st), "yuanbao": balance}, nil
}

// UnlockZhaoColor 实现 POST /api/v5/unlock_zhaoColor (官方 setSelfUnlockColor)。
func (s *Service) UnlockZhaoColor(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	colorID := intParam(params, "colorId")
	if colorID <= 0 {
		return nil, fail("参数错误")
	}
	return s.unlock(ctx, accountID, userID, "unlock_zhaoColor", params, unlockColors,
		func(st *state) (int64, int64, error) {
			color, ok := s.content.Color(colorID)
			if !ok {
				return 0, 0, fail("参数错误2")
			}
			return colorID, color.Price, nil
		},
		func(st *state) bool { return st.hasString("colors", strconv.FormatInt(colorID, 10)) },
		func(st *state) { st.addString("colors", strconv.FormatInt(colorID, 10)) },
		func(st *state) any { return s.colorList(st) },
		"解锁失败, 请重试",
	)
}

// SkillNameAffixs 实现 GET /api/v5/get_skillName_affixs。
func (s *Service) SkillNameAffixs(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, err := s.loadRole(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	methods, err := s.creatingMethods(st)
	if err != nil {
		return nil, err
	}
	balance, err := s.yuanbao(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"lists": s.affixList(st, methods), "yuanbao": balance}, nil
}

// UnlockSkillNameAffix 实现 POST /api/v5/unlock_skillName_affixs。
func (s *Service) UnlockSkillNameAffix(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	affixID := intParam(params, "affixsId")
	if affixID <= 0 {
		return nil, fail("参数错误")
	}
	return s.unlock(ctx, accountID, userID, "unlock_skillName_affixs", params, unlockAffixes,
		func(st *state) (int64, int64, error) {
			methods, err := s.creatingMethods(st)
			if err != nil {
				return 0, 0, err
			}
			affix, ok := s.content.Affix(affixID)
			if !ok || affix.Type != methods {
				return 0, 0, fail("参数错误2")
			}
			return affixID, affix.Price, nil
		},
		func(st *state) bool { return st.hasString("affixs", strconv.FormatInt(affixID, 10)) },
		func(st *state) { st.addString("affixs", strconv.FormatInt(affixID, 10)) },
		func(st *state) any {
			methods := intValue(st.creating()["methods"])
			return s.affixList(st, methods)
		},
		"解锁失败, 请重试",
	)
}

// ZhaoDscs 实现 POST /api/v5/get_zhaoDscs。
func (s *Service) ZhaoDscs(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	role, err := s.loadRole(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	if _, err := s.creatingMethods(st); err != nil {
		return nil, err
	}
	// 官方 getSelfZhaoDscs: templateId 为空是控制器参数错误, 查不到才是参数错误1。
	if intParam(params, "templateId") <= 0 && intParam(params, "zhaoTemplateId") <= 0 {
		return nil, fail("参数错误")
	}
	if _, err := s.templateForDscs(params); err != nil {
		return nil, err
	}
	methods := intValue(st.creating()["methods"])
	balance, err := s.yuanbao(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"lists": s.dscList(st, methods), "yuanbao": balance}, nil
}

// UnlockZhaoSeries 实现 POST /api/v5/unlock_zhaoDsc_xiLie (官方 setSelfunlockDscXL)。
func (s *Service) UnlockZhaoSeries(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	seriesID := intParam(params, "xiLieId")
	if seriesID <= 0 {
		return nil, fail("参数错误")
	}
	return s.unlock(ctx, accountID, userID, "unlock_zhaoDsc_xiLie", params, unlockSeries,
		func(st *state) (int64, int64, error) {
			methods, err := s.creatingMethods(st)
			if err != nil {
				return 0, 0, err
			}
			if _, err := s.templateForDscs(params); err != nil {
				return 0, 0, err
			}
			series, ok := s.content.SeriesByID(seriesID)
			if !ok || series.WxType != methods {
				return 0, 0, fail("参数错误2")
			}
			return seriesID, series.Price, nil
		},
		func(st *state) bool { return st.hasString("dscXiLie", strconv.FormatInt(seriesID, 10)) },
		func(st *state) { st.addString("dscXiLie", strconv.FormatInt(seriesID, 10)) },
		func(st *state) any {
			methods := intValue(st.creating()["methods"])
			return s.dscList(st, methods)
		},
		"解锁失败, 请重试",
	)
}

// unlock 是三种解锁的共同事务: 幂等回执 -> 已解锁检查 -> 元宝不足 -> 扣款 ->
// 记录解锁 -> 返回最新列表与余额。官方 AssemblyBuyColorAffixs 的顺序相同。
func (s *Service) unlock(
	ctx context.Context,
	accountID string,
	userID int64,
	endpoint string,
	params map[string]any,
	kind string,
	resolve func(*state) (id, price int64, err error),
	already func(*state) bool,
	apply func(*state),
	list func(*state) any,
	failureMessage string,
) (map[string]any, error) {
	key, fingerprint := replayInfo(endpoint, params)
	var out map[string]any
	var businessErr error
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if replay, done, err := s.replay(st, key, fingerprint); err != nil {
			return err
		} else if done {
			out = replay
			return nil
		}
		id, price, err := resolve(st)
		if err != nil {
			businessErr = err
			return nil
		}
		if already(st) {
			businessErr = fail("当前该模块已解锁过")
			return nil
		}
		balance := int64(0)
		if price > 0 {
			var debitErr error
			balance, debitErr = s.charge(ctx, accountID, userID, kind, id, price)
			if debitErr != nil {
				businessErr = debitErr
				return nil
			}
			role.SetInt(wallet.AccountCurrency, balance)
		} else {
			balance, err = s.yuanbao(ctx, accountID, userID)
			if err != nil {
				return err
			}
		}
		apply(st)
		out = map[string]any{"lists": list(st), "yuanbao": balance}
		st.remember(key, fingerprint, cloneAny(out))
		if err := st.save(role); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("selfskill: unlocking %s: %w", kind, err)
	}
	if businessErr != nil {
		return nil, businessErr
	}
	if out == nil {
		// 防御: resolve/apply 未返回错误却没有结果时按官方「解锁失败」处理。
		return nil, fail(failureMessage)
	}
	return out, nil
}

// charge 扣账号级元宝; 幂等键由账号/角色/解锁项决定, 重试回放同一笔账。
func (s *Service) charge(ctx context.Context, accountID string, userID int64, kind string, id, price int64) (int64, error) {
	if s.ledger == nil {
		return 0, fmt.Errorf("selfskill: wallet ledger is not configured: %w", ErrClosed)
	}
	key := fmt.Sprintf("selfskill-%s-%s-%d-%d", kind, accountID, userID, id)
	result, err := s.ledger.Debit(ctx, wallet.Entry{
		IdempotencyKey: key,
		AccountID:      accountID,
		RoleID:         roleBucket(userID),
		Currency:       wallet.AccountCurrency,
		Amount:         price,
		Reference:      "selfskill:unlock_" + kind,
	})
	if errors.Is(err, wallet.ErrInsufficientFunds) {
		return 0, fail("少侠，你的元宝不够，无法解锁")
	}
	if err != nil {
		return 0, fmt.Errorf("selfskill: charging unlock: %w", err)
	}
	return result.Balance, nil
}

// ---------------------------------------------------------------- 列表构造

// colorList 组装招式颜料列表: state 1 解锁 / 2 待买 (官方 AssemblyColorAffixs)。
func (s *Service) colorList(st *state) []any {
	owned := map[string]bool{}
	for _, id := range st.stringList("colors") {
		owned[id] = true
	}
	items := make([]map[string]any, 0, len(s.content.Colors))
	for _, color := range s.content.Colors {
		stateValue := int64(2)
		if color.Lock == 0 || owned[strconv.FormatInt(color.ID, 10)] {
			stateValue = 1
		}
		items = append(items, map[string]any{
			"id":    color.ID,
			"state": stateValue,
			"price": color.Price,
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i]["state"] != items[j]["state"] {
			return items[i]["state"].(int64) < items[j]["state"].(int64)
		}
		return items[i]["id"].(int64) < items[j]["id"].(int64)
	})
	out := make([]any, 0, len(items))
	for _, item := range items {
		out = append(out, item)
	}
	return out
}

// affixList 组装武学名后缀列表 (只列当前武学三型可用的后缀)。
func (s *Service) affixList(st *state, methods int64) []any {
	owned := map[string]bool{}
	for _, id := range st.stringList("affixs") {
		owned[id] = true
	}
	candidates := s.content.AffixesForType(methods)
	items := make([]map[string]any, 0, len(candidates))
	for _, affix := range candidates {
		stateValue := int64(2)
		if affix.Lock == 0 || owned[strconv.FormatInt(affix.ID, 10)] {
			stateValue = 1
		}
		items = append(items, map[string]any{
			"id":    affix.ID,
			"state": stateValue,
			"price": affix.Price,
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i]["state"] != items[j]["state"] {
			return items[i]["state"].(int64) < items[j]["state"].(int64)
		}
		return items[i]["id"].(int64) < items[j]["id"].(int64)
	})
	out := make([]any, 0, len(items))
	for _, item := range items {
		out = append(out, item)
	}
	return out
}

// dscList 组装招式描述列表。
//
// 已解锁系列列出全部文本; 未解锁系列只保留 1 条代表行 (客户端点它购买整个系列),
// 否则同一系列会显示 50 条一模一样的购买行 (Python 补充的 UI 观察)。
func (s *Service) dscList(st *state, methods int64) []any {
	owned := map[string]bool{}
	for _, id := range st.stringList("dscXiLie") {
		owned[id] = true
	}
	items := make([]map[string]any, 0, 64)
	for _, series := range s.content.SeriesForType(methods) {
		unlocked := series.Lock == 0 || owned[strconv.FormatInt(series.ID, 10)]
		ids := s.content.TextsForSeries(series.ID)
		if len(ids) == 0 {
			continue
		}
		if !unlocked {
			ids = ids[:1]
		}
		stateValue := int64(2)
		if unlocked {
			stateValue = 1
		}
		for _, textID := range ids {
			items = append(items, map[string]any{
				"id":      textID,
				"xiLieId": series.ID,
				"state":   stateValue,
				"price":   series.Price,
			})
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i]["state"] != items[j]["state"] {
			return items[i]["state"].(int64) < items[j]["state"].(int64)
		}
		return items[i]["id"].(int64) < items[j]["id"].(int64)
	})
	out := make([]any, 0, len(items))
	for _, item := range items {
		out = append(out, item)
	}
	return out
}

// ---------------------------------------------------------------- 载荷

func (s *Service) bookList(books []map[string]any) []any {
	out := make([]any, 0, len(books))
	for _, book := range books {
		out = append(out, s.bookPayload(book))
	}
	return out
}

func (s *Service) bookPayload(book map[string]any) map[string]any {
	if book == nil {
		return map[string]any{}
	}
	name := strings.TrimSpace(toString(book["name"]))
	if name == "" {
		name = "无名武学"
	}
	zhaos := make([]any, 0)
	for _, entry := range anyList(book["zhaos"]) {
		if zhao, ok := entry.(map[string]any); ok {
			zhaos = append(zhaos, zhaoPayload(zhao))
		}
	}
	unlocks := make([]any, 0)
	for _, entry := range anyList(book["unlocks"]) {
		if text := toString(entry); text != "" {
			unlocks = append(unlocks, text)
		}
	}
	return map[string]any{
		"id":         payloadID(book),
		"templateId": intValue(book["templateId"]),
		"name":       name,
		"colorId":    intValueDefault(book["colorId"], 1),
		"outputType": intValueDefault(book["outputType"], 1),
		"zhaos":      zhaos,
		"unlocks":    unlocks,
	}
}

func zhaoPayload(zhao map[string]any) map[string]any {
	name := strings.TrimSpace(toString(zhao["name"]))
	if name == "" {
		name = "无名招式"
	}
	return map[string]any{
		"index":      intValue(zhao["index"]),
		"name":       name,
		"colorId":    intValueDefault(zhao["colorId"], 1),
		"dscId":      intValue(zhao["dscId"]),
		"lv":         intValue(zhao["lv"]),
		"quality":    intValue(zhao["quality"]),
		"useType":    intValue(zhao["useType"]),
		"templateId": intValue(zhao["templateId"]),
		"atkAffixs":  anyList(zhao["atkAffixs"]),
		"defAffixs":  anyList(zhao["defAffixs"]),
	}
}

// creatingPayload 组装 creatingBook; 没有正在创作的书时官方返回空数组。
func (s *Service) creatingPayload(role *roledata.Role, st *state) any {
	creating := st.creating()
	if creating == nil {
		return []any{}
	}
	payload := s.bookPayload(creating)
	prop := activePropID(role)
	if prop == "" {
		prop = ""
	}
	payload["prop"] = prop
	return payload
}

// ---------------------------------------------------------------- 成功率

// successRate 官方公式: 等级成功率 + 招式成功率 + 道具成功率, 下限为基础成功系数。
//
//	等级成功率 = round(lv/(标准+lv) * 等级系数, 2)
//	招式成功率 = max(0, round(基础 - 基础/调节*已创招数, 2))
//	道具成功率 = 创作卷轴 successRateAdd
func (s *Service) successRate(moves int, lv int64, propAdd float64) float64 {
	lvRate := 0.0
	if lv > 0 {
		lvRate = round2(float64(lv) / (rateRoleLvStandard + float64(lv)) * rateRoleLvBase)
	}
	movesRate := round2(rateZhaoBase - rateZhaoBase/rateZhaoAdjust*float64(moves))
	if movesRate < 0 {
		movesRate = 0
	}
	rate := round2(lvRate + movesRate + propAdd)
	if rate < rateBaseFloor {
		rate = rateBaseFloor
	}
	return rate
}

func round2(value float64) float64 {
	return math.Round(value*100) / 100
}

// ---------------------------------------------------------------- 状态/依赖小工具

func (s *Service) loadRole(ctx context.Context, accountID string, userID int64) (*roledata.Role, error) {
	return s.roles.Load(ctx, accountID, userID)
}

func (s *Service) yuanbao(ctx context.Context, accountID string, userID int64) (int64, error) {
	if s.ledger == nil {
		return 0, nil
	}
	return s.ledger.Balance(ctx, accountID, roleBucket(userID), wallet.AccountCurrency)
}

func roleBucket(userID int64) string { return strconv.FormatInt(userID, 10) }

func (s *Service) today() string { return s.now().Format("2006-01-02") }

func (s *Service) creatingMethods(st *state) (int64, error) {
	creating := st.creating()
	if creating == nil {
		return 0, fail("当前没有正在创作的武学")
	}
	methods := intValue(creating["methods"])
	if methods <= 0 {
		return 0, fail("当前没有正在创作的武学")
	}
	return methods, nil
}

// templateForDscs 校验 templateId (招式模板) 存在; 官方用它取该模板的描述列表。
func (s *Service) templateForDscs(params map[string]any) (int64, error) {
	templateID := intParam(params, "templateId")
	if templateID == 0 {
		templateID = intParam(params, "zhaoTemplateId")
	}
	if templateID <= 0 {
		return 0, fail("参数错误1")
	}
	if _, ok := s.content.Zhao(templateID); !ok {
		return 0, fail("参数错误1")
	}
	return templateID, nil
}

// replayInfo 提取显式幂等键并生成请求指纹。只有客户端带 requestId/
// idempotencyKey 时才回放, 避免把两次合法的同参数创作误判成重试。
func replayInfo(endpoint string, params map[string]any) (string, string) {
	raw := strings.TrimSpace(strParam(params, "requestId"))
	if raw == "" {
		raw = strings.TrimSpace(strParam(params, "idempotencyKey"))
	}
	if raw == "" {
		raw = strings.TrimSpace(strParam(params, "request_id"))
	}
	if raw == "" {
		return "", ""
	}
	copyParams := make(map[string]any, len(params))
	for key, value := range params {
		switch key {
		case "requestId", "idempotencyKey", "request_id":
			continue
		}
		copyParams[key] = value
	}
	encoded, err := json.Marshal(copyParams)
	if err != nil {
		encoded = []byte(fmt.Sprint(copyParams))
	}
	sum := sha256.Sum256(encoded)
	return endpoint + ":" + raw, hex.EncodeToString(sum[:])
}

func (s *Service) replay(st *state, key, fingerprint string) (map[string]any, bool, error) {
	if key == "" {
		return nil, false, nil
	}
	record, ok := st.lookupRequest(key)
	if !ok {
		return nil, false, nil
	}
	if record.Fingerprint != fingerprint {
		return nil, false, fail("参数错误")
	}
	data, ok := record.Data.(map[string]any)
	if !ok {
		return nil, false, fail("参数错误")
	}
	return cloneMap(data), true, nil
}

func cloneAny(value any) any {
	raw, err := json.Marshal(value)
	if err != nil {
		return value
	}
	var out any
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	if err := decoder.Decode(&out); err != nil {
		return value
	}
	return out
}

func cloneMap(value map[string]any) map[string]any {
	if value == nil {
		return nil
	}
	cloned, _ := cloneAny(value).(map[string]any)
	return cloned
}

func (s *state) qualityMode() string {
	switch mode := s.stringValue("qualityMode"); mode {
	case qualityTop, qualityRandom:
		return mode
	default:
		return qualityRandom
	}
}

// ---------------------------------------------------------------- 卷轴

// activePropID 读取 inherit_skin 维护的创作/改良卷轴选中状态, 兼容旧档
// 直接写在 _selfskill.propActive 的情况。
func activePropID(role *roledata.Role) string {
	if role == nil {
		return ""
	}
	if prop := propFromRaw(role.Doc[inheritStateKey]); prop != "" {
		return prop
	}
	if prop := propFromRaw(role.Doc[stateKey]); prop != "" {
		return prop
	}
	return ""
}

func propFromRaw(value any) string {
	switch v := value.(type) {
	case string:
		if strings.TrimSpace(v) == "" {
			return ""
		}
		var doc map[string]any
		if err := json.Unmarshal([]byte(v), &doc); err != nil {
			return ""
		}
		return propFromDoc(doc)
	case map[string]any:
		return propFromDoc(v)
	default:
		return ""
	}
}

func propFromDoc(doc map[string]any) string {
	if doc == nil {
		return ""
	}
	switch v := doc["propActive"].(type) {
	case string:
		return strings.TrimSpace(v)
	case map[string]any:
		for _, key := range []string{"propId", "prop", "id"} {
			if text := strings.TrimSpace(toString(v[key])); text != "" {
				return text
			}
		}
	}
	return ""
}

// clearActiveProp 在一次创作后清掉卷轴效果 (官方 deleteSelfPropKey)。
func clearActiveProp(role *roledata.Role) {
	if role == nil {
		return
	}
	for _, key := range []string{inheritStateKey, stateKey} {
		switch v := role.Doc[key].(type) {
		case string:
			if strings.TrimSpace(v) == "" {
				continue
			}
			var doc map[string]any
			if err := json.Unmarshal([]byte(v), &doc); err != nil || doc == nil {
				continue
			}
			if _, ok := doc["propActive"]; !ok {
				continue
			}
			doc["propActive"] = ""
			raw, err := json.Marshal(doc)
			if err != nil {
				continue
			}
			role.SetString(key, string(raw))
		case map[string]any:
			if _, ok := v["propActive"]; !ok {
				continue
			}
			v["propActive"] = ""
		}
	}
}

// ---------------------------------------------------------------- 参数

func strParam(params map[string]any, key string) string {
	if params == nil {
		return ""
	}
	value, ok := params[key]
	if !ok {
		return ""
	}
	return toString(value)
}

func intParam(params map[string]any, key string) int64 {
	if params == nil {
		return 0
	}
	value, ok := toInt64(params[key])
	if !ok {
		return 0
	}
	return value
}

func intValue(value any) int64 {
	n, _ := toInt64(value)
	return n
}

func intValueDefault(value any, fallback int64) int64 {
	n, ok := toInt64(value)
	if !ok {
		return fallback
	}
	return n
}

func truthy(value any) bool {
	switch v := value.(type) {
	case bool:
		return v
	case string:
		return v == "true" || v == "1"
	case json.Number:
		return v.String() != "0"
	case float64:
		return v != 0
	default:
		return false
	}
}

func anyList(value any) []any {
	switch v := value.(type) {
	case []any:
		return v
	case nil:
		return nil
	default:
		return nil
	}
}

func payloadID(item map[string]any) int64 {
	for _, key := range []string{"id", "skillId"} {
		if value, ok := toInt64(item[key]); ok {
			return value
		}
	}
	return 0
}

func findZhao(zhaos []any, index int64) map[string]any {
	for _, entry := range zhaos {
		zhao, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if intValue(zhao["index"]) == index {
			return zhao
		}
	}
	if index >= 1 && int(index) <= len(zhaos) {
		zhao, _ := zhaos[index-1].(map[string]any)
		return zhao
	}
	return nil
}

func findListEntry(list any, id int64) map[string]any {
	switch entries := list.(type) {
	case []any:
		for _, entry := range entries {
			item, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			if intValue(item["id"]) == id {
				return item
			}
		}
	case []map[string]any:
		for _, item := range entries {
			if intValue(item["id"]) == id {
				return item
			}
		}
	}
	return nil
}
