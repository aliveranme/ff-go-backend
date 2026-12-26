package miscextra

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
)

// classLevelFeats 是 family/featClassLevel.lua 的通用名衔门槛:
// classlevel 1..7 分别需要 0/70/180/430/720/1085/1530 点功绩。
var classLevelFeats = []int64{0, 70, 180, 430, 720, 1085, 1530}

// Service 是本批散装接口的领域入口。
//
// 官方这些接口分散在 BoardController / YuekaController / SectBuildController /
// SelfcreatedController / UserController / CommonController /
// ChallengeDungeonController, 状态分别在 Redis、tbl_* 与角色档。本模块把每个
// 角色自己的那份合并进角色档的 _miscextra。排行榜只读本地角色档。
type Service struct {
	roles    *roledata.Service
	eco      *economy.Service
	versions *dataver.Counter
	ledger   *wallet.Ledger
	content  *Content
	log      *slog.Logger
	now      func() time.Time

	// paidPageUnlock 由组合根注入 festival 的活动人民币页解锁实现。
	paidPageUnlock func(ctx context.Context, accountID string, userID int64, productKey string) (map[string]any, error)
}

// NewService 构造领域服务; 依赖必须非空。
func NewService(roles *roledata.Service, eco *economy.Service, versions *dataver.Counter, ledger *wallet.Ledger, content *Content, log *slog.Logger) (*Service, error) {
	if roles == nil {
		return nil, errors.New("miscextra: roledata service is required")
	}
	if eco == nil {
		return nil, errors.New("miscextra: economy service is required")
	}
	if versions == nil {
		return nil, errors.New("miscextra: dataver counter is required")
	}
	if ledger == nil {
		return nil, errors.New("miscextra: wallet ledger is required")
	}
	if content == nil {
		return nil, errors.New("miscextra: content is required")
	}
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		roles:    roles,
		eco:      eco,
		versions: versions,
		ledger:   ledger,
		content:  content,
		log:      log,
		now:      func() time.Time { return time.Now().In(cstZone) },
	}, nil
}

// Content 暴露只读配表。
func (s *Service) Content() *Content { return s.content }

// SetPaidPageUnlock 注入活动人民币页(百锻阁宝物页)解锁回调。
func (s *Service) SetPaidPageUnlock(fn func(ctx context.Context, accountID string, userID int64, productKey string) (map[string]any, error)) {
	s.paidPageUnlock = fn
}

// mutate 在 roledata.Update 内读写 _miscextra。
func (s *Service) mutate(ctx context.Context, accountID string, userID int64, fn func(*roledata.Role, *state) error) error {
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if err := fn(role, st); err != nil {
			return err
		}
		return saveState(role, st)
	})
	if err != nil {
		return fmt.Errorf("miscextra: updating %q/%d: %w", accountID, userID, err)
	}
	return nil
}

// roleBucket 是钱包角色分桶 (与 social/economy 一致)。
func roleBucket(userID int64) string { return strconv.FormatInt(userID, 10) }

// balance 读钱包余额。
func (s *Service) balance(ctx context.Context, accountID string, userID int64, currency string) (int64, error) {
	return s.ledger.Balance(ctx, accountID, roleBucket(userID), currency)
}

// credit 往钱包记账; 幂等键由调用方拼好。
func (s *Service) credit(ctx context.Context, key, accountID string, userID int64, currency string, amount int64, reference string) (int64, error) {
	if amount <= 0 {
		return s.balance(ctx, accountID, userID, currency)
	}
	result, err := s.ledger.Credit(ctx, wallet.Entry{
		IdempotencyKey: key,
		AccountID:      accountID,
		RoleID:         roleBucket(userID),
		Currency:       currency,
		Amount:         amount,
		Reference:      reference,
	})
	if err != nil {
		return 0, fmt.Errorf("miscextra: crediting %s: %w", currency, err)
	}
	return result.Balance, nil
}

// debit 扣钱包; 余额不足回官方 errcode 1。
func (s *Service) debit(ctx context.Context, key, accountID string, userID int64, currency string, amount int64, reference string) (int64, error) {
	if amount <= 0 {
		return s.balance(ctx, accountID, userID, currency)
	}
	result, err := s.ledger.Debit(ctx, wallet.Entry{
		IdempotencyKey: key,
		AccountID:      accountID,
		RoleID:         roleBucket(userID),
		Currency:       currency,
		Amount:         amount,
		Reference:      reference,
	})
	if err != nil {
		if errors.Is(err, wallet.ErrInsufficientFunds) {
			return 0, fail(codeBusiness, currencyLabel(currency)+"不足")
		}
		return 0, fmt.Errorf("miscextra: debiting %s: %w", currency, err)
	}
	return result.Balance, nil
}

// grantItem 发放客户端物品 (官方 NewGoods::GoodsProcess 的等价入口)。
func (s *Service) grantItem(ctx context.Context, accountID string, userID int64, goodsID string, count int64) error {
	if count <= 0 {
		return nil
	}
	itemID := s.content.itemID(strings.TrimSpace(goodsID))
	if itemID == "" {
		return fail(codeBusiness, "商品不存在")
	}
	if _, err := s.eco.AddItem(ctx, accountID, userID, itemID, count); err != nil {
		return fmt.Errorf("miscextra: granting item %q: %w", itemID, err)
	}
	return nil
}

// currencyVersion 回角色档里的货币版本号 (客户端只用它比对)。
func currencyVersion(role *roledata.Role) int64 {
	if role == nil {
		return economy.DefaultCurrencyVersion
	}
	if value := role.Int("currencyVersion"); value > 0 {
		return value
	}
	return economy.DefaultCurrencyVersion
}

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
	case "bmaterials1":
		return "三合土"
	case "bmaterials2":
		return "青石砖"
	case "bmaterials3":
		return "楠木"
	case "bmaterials4":
		return "精铁"
	case "bmaterials5":
		return "玄晶"
	case "bmaterials6":
		return "沉香"
	case "money":
		return "银两"
	case "yinpiao":
		return "银票"
	case "yuanbao":
		return "元宝"
	}
	return currency
}

// gameDay 返回易物堂按天重置的键 (05:00 切日, 与 challengemap 一致)。
func gameDay(now time.Time) string {
	shifted := now.Add(-5 * time.Hour)
	return shifted.Format("20060102")
}

// familyOf 读角色当前门派 id。顺序: 角色档 family.name (官方唯一权威) →
// _miscextra.sect.familyId (本模块兜底, 只在角色档完全没有门派信息时使用)。
func familyOf(role *roledata.Role, st *state) string {
	if role != nil {
		if family, ok := role.Doc["family"].(map[string]any); ok {
			if name, ok := family["name"].(string); ok && strings.TrimSpace(name) != "" {
				return strings.TrimSpace(name)
			}
		}
	}
	if st != nil {
		return strings.TrimSpace(st.Sect.FamilyID)
	}
	return ""
}

// setFamily 把门派真的写进角色档 family.name (官方 joinFamily 的等价写入)。
func setFamily(role *roledata.Role, familyID string) {
	if role == nil {
		return
	}
	family, ok := role.Doc["family"].(map[string]any)
	if !ok {
		family = map[string]any{}
		role.Doc["family"] = family
	}
	family["name"] = familyID
}

// teacherDoc 读 social 模块共享的 _teacherBuild 文档 (同一份数据, 不另记)。
func teacherDoc(role *roledata.Role) map[string]any {
	if role == nil {
		return nil
	}
	switch doc := role.Doc["_teacherBuild"].(type) {
	case map[string]any:
		return doc
	case string:
		var out map[string]any
		decoder := json.NewDecoder(strings.NewReader(doc))
		decoder.UseNumber()
		if err := decoder.Decode(&out); err == nil {
			return out
		}
	}
	return nil
}

// buildLevel 读易物堂 (building 116) 的当前等级; 没有建设档时按 1 级处理
// (与 fz_api/misc_extra.py 的兜底一致, 见 doc.go 的差距说明)。
func buildLevel(role *roledata.Role) int64 {
	doc := teacherDoc(role)
	if doc == nil {
		return 1
	}
	builds, ok := doc["builds"].(map[string]any)
	if !ok {
		return 1
	}
	row, ok := builds["116"].(map[string]any)
	if !ok {
		return 1
	}
	for _, key := range []string{"lv", "buildLv"} {
		if value := number(row[key]); value > 0 {
			return value
		}
	}
	return 1
}

// featscount 读师门功绩, 用于名衔门槛 (classlevel)。
func featscount(role *roledata.Role) int64 {
	doc := teacherDoc(role)
	if doc == nil {
		return 0
	}
	return number(doc["featscount"])
}

// classLevel 把功绩换成名衔等级 (1..7)。
func classLevel(feats int64) int64 {
	level := int64(0)
	for index, need := range classLevelFeats {
		if feats >= need {
			level = int64(index + 1)
		}
	}
	return level
}

// challengeFinished 读 challengemap 模块共享的 _challengemap.finished (同一份数据)。
// 读不到时返回空表, 面板显示 0 (真实状态, 不是假数据)。
func challengeFinished(role *roledata.Role) map[string]int64 {
	out := map[string]int64{}
	if role == nil {
		return out
	}
	raw := strings.TrimSpace(role.String("_challengemap"))
	if raw == "" {
		return out
	}
	var doc struct {
		Finished map[string]int64 `json:"finished"`
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&doc); err != nil {
		return out
	}
	for key, value := range doc.Finished {
		if value > 0 {
			out[key] = value
		}
	}
	return out
}

// jsonMarshal 是固定不转义 HTML 的 JSON 编码 (快照原样落档)。
func jsonMarshal(value any) ([]byte, error) {
	return json.Marshal(value)
}

// number 把任意 JSON 数字/字符串转成 int64。
func number(value any) int64 {
	switch v := value.(type) {
	case nil:
		return 0
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n
		}
		if f, err := v.Float64(); err == nil {
			return int64(f)
		}
	case float64:
		return int64(v)
	case float32:
		return int64(v)
	case int:
		return int64(v)
	case int64:
		return v
	case int32:
		return int64(v)
	case string:
		text := strings.TrimSpace(v)
		if text == "" {
			return 0
		}
		if n, err := strconv.ParseInt(text, 10, 64); err == nil {
			return n
		}
		if f, err := strconv.ParseFloat(text, 64); err == nil {
			return int64(f)
		}
	}
	return 0
}

// text 是宽松字符串。
func text(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case json.Number:
		return v.String()
	default:
		return fmt.Sprint(v)
	}
}

// object 把 JSON 对象转成 map; 字符串会尝试再解一层 JSON。
func object(value any) (map[string]any, bool) {
	switch v := value.(type) {
	case map[string]any:
		return v, true
	case string:
		var out map[string]any
		decoder := json.NewDecoder(strings.NewReader(v))
		decoder.UseNumber()
		if err := decoder.Decode(&out); err == nil && out != nil {
			return out, true
		}
	}
	return nil, false
}

// array 把 JSON 数组转成 []any; 字符串会尝试再解一层 JSON。
func array(value any) ([]any, bool) {
	switch v := value.(type) {
	case []any:
		return v, true
	case string:
		var out []any
		decoder := json.NewDecoder(strings.NewReader(v))
		decoder.UseNumber()
		if err := decoder.Decode(&out); err == nil {
			return out, true
		}
	}
	return nil, false
}

// cstZone 统一使用官方 UTC+8 时区做日切（G7-512）。
var cstZone = time.FixedZone("CST", 8*3600)
