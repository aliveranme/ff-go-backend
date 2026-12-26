package social

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
)

// businessError 是官方 errcode + errmsg (+ 可选 data) 的领域错误。
type businessError struct {
	code    int
	message string
	data    map[string]any
}

func (e *businessError) Error() string { return e.message }

// fail 构造 errcode 1 的业务错误。
func fail(format string, args ...any) error {
	return &businessError{code: 1, message: fmt.Sprintf(format, args...)}
}

// failCode 构造指定 errcode 的业务错误。
func failCode(code int, format string, args ...any) error {
	return &businessError{code: code, message: fmt.Sprintf(format, args...)}
}

// failData 构造带 data 的指定 errcode 业务错误 (客户端 errcode==4 分支要读 data)。
func failData(code int, data map[string]any, format string, args ...any) error {
	return &businessError{code: code, message: fmt.Sprintf(format, args...), data: data}
}

// reason 取出业务错误里的 errcode、文案与 data。
func reason(err error) (int, string, map[string]any) {
	var business *businessError
	if errors.As(err, &business) {
		return business.code, business.message, business.data
	}
	return 1, "社交数据异常", nil
}

// RecipientResolver 把角色 userID 解析成账号 id, 供跨角色写入 (送礼/好感度/祝福) 使用。
//
// 默认 (未注入) 时收礼人按"同一账号下的另一个角色"查找: 单机/多角色账号可以直接送礼;
// 多账号部署需要组合根注入 uid → account 的全局索引, 否则跨账号送礼会以
// "对方不在本服" 失败 (见 doc.go 的缺口清单)。
type RecipientResolver func(ctx context.Context, userID int64) (accountID string, ok bool)

// Service 是社交/师门域的领域入口。
type Service struct {
	roles   *roledata.Service
	economy *economy.Service
	ledger  *wallet.Ledger
	content *Content
	counter *dataver.Counter
	log     *slog.Logger
	now     func() time.Time

	resolver RecipientResolver
}

// NewService 构造服务; roles/content/counter 必须非空。
func NewService(
	roles *roledata.Service,
	economySvc *economy.Service,
	ledger *wallet.Ledger,
	content *Content,
	counter *dataver.Counter,
	log *slog.Logger,
) (*Service, error) {
	if roles == nil || content == nil || counter == nil || ledger == nil {
		return nil, errors.New("social: roles, wallet ledger, content and dataver counter are required")
	}
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		roles:   roles,
		economy: economySvc,
		ledger:  ledger,
		content: content,
		counter: counter,
		log:     log,
		now:     time.Now,
	}, nil
}

// Content 暴露内嵌内容快照供测试与组合根断言。
func (s *Service) Content() *Content { return s.content }

// SetRecipientResolver 注入 uid → 账号 的全局索引。
func (s *Service) SetRecipientResolver(resolver RecipientResolver) { s.resolver = resolver }

// SetClock 注入测试用时钟。
func (s *Service) SetClock(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

// dataVer 返回下一个 dataVer (官方 __saveAction 语义)。
func (s *Service) dataVer() int64 { return s.counter.Next() }

// gameClock 返回游戏日 05:00 切换后的时间 (官方 refresh_clock 04:59:59)。
func (s *Service) gameClock() time.Time {
	return s.now().In(time.Local).Add(-5 * time.Hour)
}

// today 返回游戏日 yyyymmdd (05:00 日切)。
func (s *Service) today() string { return s.gameClock().Format("20060102") }

// day 返回游戏日 yyyy-mm-dd (师门日常/声望/亲密的按天计数口径, 05:00 日切)。
func (s *Service) day() string { return s.gameClock().Format("2006-01-02") }

// mutateSocial 在 roledata.Update 内读写社交账。
func (s *Service) mutateSocial(ctx context.Context, accountID string, userID int64, fn func(*roledata.Role, *socialState) error) error {
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := socialOf(role)
		if err := fn(role, st); err != nil {
			return err
		}
		return storeState(role, socialKey, st)
	})
	if err != nil {
		return fmt.Errorf("social: updating %q/%d: %w", accountID, userID, err)
	}
	return nil
}

// mutateTeacher 在 roledata.Update 内读写师门建设进度。
func (s *Service) mutateTeacher(ctx context.Context, accountID string, userID int64, fn func(*roledata.Role, *teacherState) error) error {
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := teacherOf(role)
		if err := fn(role, st); err != nil {
			return err
		}
		if _, legacyField := role.Doc["gbpoint"]; legacyField && st.DefaultMaxApplied && role.Currency("gbpoint") < startGBPoint {
			role.SetInt("gbpoint", startGBPoint)
		}
		return storeState(role, teacherKey, st)
	})
	if err != nil {
		return fmt.Errorf("social: updating %q/%d: %w", accountID, userID, err)
	}
	return nil
}

// roleName 读角色名, 缺省回 "侠客<uid>" (官方 GroupController 的兜底文案)。
func roleName(role *roledata.Role, userID int64) string {
	if role != nil {
		if name := role.String("name"); strings.TrimSpace(name) != "" {
			return name
		}
	}
	return "侠客" + strconv.FormatInt(userID, 10)
}

// familyName 读角色的师门名 (角色档 family.name)。
func familyName(role *roledata.Role) string {
	if role == nil {
		return ""
	}
	family, ok := role.Doc["family"].(map[string]any)
	if !ok {
		return ""
	}
	if name, ok := family["name"].(string); ok {
		return name
	}
	return ""
}

// balance 读钱包余额。
func (s *Service) balance(ctx context.Context, accountID string, userID int64, currency string) (int64, error) {
	value, err := s.ledger.Balance(ctx, accountID, roleBucket(userID), currency)
	if err != nil {
		return 0, fmt.Errorf("social: reading %s balance: %w", currency, err)
	}
	return value, nil
}

// credit 往钱包记账; amount <= 0 时跳过 (钱包不接受零金额)。
func (s *Service) credit(ctx context.Context, key, accountID string, userID int64, currency string, amount int64, reference string) error {
	if amount <= 0 {
		return nil
	}
	if _, err := s.ledger.Credit(ctx, wallet.Entry{
		IdempotencyKey: idKey(key, accountID, userID, currency),
		AccountID:      accountID,
		RoleID:         roleBucket(userID),
		Currency:       currency,
		Amount:         amount,
		Reference:      reference,
	}); err != nil {
		return fmt.Errorf("social: crediting %s: %w", currency, err)
	}
	return nil
}

// debit 从钱包扣账; 余额不足回官方 errcode。
func (s *Service) debit(ctx context.Context, key, accountID string, userID int64, currency string, amount int64, reference string) error {
	if amount <= 0 {
		return nil
	}
	if _, err := s.ledger.Debit(ctx, wallet.Entry{
		IdempotencyKey: idKey(key, accountID, userID, currency),
		AccountID:      accountID,
		RoleID:         roleBucket(userID),
		Currency:       currency,
		Amount:         amount,
		Reference:      reference,
	}); err != nil {
		if errors.Is(err, wallet.ErrInsufficientFunds) {
			return fail("%s不足", currencyLabel(currency))
		}
		return fmt.Errorf("social: debiting %s: %w", currency, err)
	}
	return nil
}

// idKey 归一化幂等键 (去掉可能污染键的路径分隔符)。
func idKey(parts ...any) string {
	text := make([]string, 0, len(parts))
	for _, part := range parts {
		text = append(text, strings.TrimSpace(fmt.Sprint(part)))
	}
	joined := strings.Join(text, "-")
	joined = strings.NewReplacer("/", "_", " ", "_").Replace(joined)
	return joined
}

func roleBucket(userID int64) string { return strconv.FormatInt(userID, 10) }

// currencyLabel 给不足提示用的中文名 (Role.lua:getCHAttrName 同口径)。
func currencyLabel(currency string) string {
	switch currency {
	case "gbpoint":
		return "师门贡献"
	case "sgbpoint":
		return "贡献昌盛度"
	case "reputation":
		return "个人功绩"
	case "renown":
		return "资历"
	case "donate":
		return "佳绩"
	case "prestige":
		return "师门声望"
	case "bmaterials1":
		return "三合土"
	case "bmaterials2":
		return "青砖"
	case "bmaterials3":
		return "木料"
	case "bmaterials4":
		return "石料"
	case "bmaterials5":
		return "铁料"
	case "bmaterials6":
		return "漆料"
	case "amartial":
		return "精铁"
	case "bmartial":
		return "硬木"
	case "dmartial":
		return "玄石"
	}
	return currency
}

// recipient 解析收礼人角色所在的账号; 未找到时 ok=false。
func (s *Service) recipient(ctx context.Context, callerAccount string, uid string) (accountID string, userID int64, ok bool) {
	userID, err := strconv.ParseInt(strings.TrimSpace(uid), 10, 64)
	if err != nil || userID <= 0 {
		return "", 0, false
	}
	if s.resolver != nil {
		account, found := s.resolver(ctx, userID)
		if !found {
			return "", 0, false
		}
		return account, userID, true
	}
	return callerAccount, userID, true
}

// ensureGroup 复刻 Python 的默认同门: 按玩家门派做种, 从 bfrw npc生成表 里稳定挑 5 位。
func (s *Service) ensureGroup(role *roledata.Role, st *socialState) {
	family := familyName(role)
	if family == "" {
		family = "1"
	}
	if st.GroupFamily == family && len(st.Group) > 0 {
		seedGroupIntimacy(st)
		return
	}
	seed := fmt.Sprintf("%x", md5.Sum([]byte("tongmen|"+family)))
	pool := make([]NPC, len(s.content.npcs))
	copy(pool, s.content.npcs)
	sort.SliceStable(pool, func(i, j int) bool {
		left := fmt.Sprintf("%x", md5.Sum([]byte(seed+"|"+pool[i].ID)))
		right := fmt.Sprintf("%x", md5.Sum([]byte(seed+"|"+pool[j].ID)))
		return left < right
	})
	const groupSize = 5
	members := make([]groupMember, 0, groupSize)
	for _, npc := range pool {
		if len(members) >= groupSize {
			break
		}
		sum := md5.Sum([]byte(npc.ID))
		// Python: int(md5(id).hexdigest()[:6], 16) % 90000 —— 取前 6 位十六进制。
		offset := (uint32(sum[0])<<16 | uint32(sum[1])<<8 | uint32(sum[2])) % 90000
		members = append(members, groupMember{
			UserID:   900000 + int64(offset),
			Name:     npc.Name,
			Sex:      npc.Sex,
			Lv:       npc.Lv,
			Intimacy: groupIntimacy,
			NPC:      true,
			Looks:    npc.Looks,
			Age:      npc.Age,
		})
	}
	st.Group = members
	st.GroupFamily = family
	seedGroupIntimacy(st)
}

// seedGroupIntimacy 把默认同门的 3000 亲密度写入唯一的 st.Intimacy 账;
// 已存在记录不覆盖, 避免旧档已有亲密度被重置回默认值。
func seedGroupIntimacy(st *socialState) {
	if st.Intimacy == nil {
		st.Intimacy = map[string]int64{}
	}
	for _, member := range st.Group {
		key := strconv.FormatInt(member.UserID, 10)
		if _, ok := st.Intimacy[key]; ok {
			continue
		}
		value := member.Intimacy
		if value <= 0 {
			value = groupIntimacy
		}
		st.Intimacy[key] = value
	}
}

// groupIntimacy 是默认同门的初始亲密度 (莫逆之交, 多数任务倾向的契合门槛内)。
const groupIntimacy int64 = 3000

// randomSuffix 返回 0..999 的随机尾号 (祈福 record_id 用)。
func randomSuffix() int64 {
	var buf [2]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return time.Now().UnixNano() % 1000
	}
	return int64(binary.BigEndian.Uint16(buf[:]) % 1000)
}
