package contentfill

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

const (
	// gongxiandian 是师门贡献点 (客户端 TeacherTaskSalesLayer 的 "gongxian")。
	gongxiandian = "gongxiandian"
	// gbpoint 是师门昌盛度 (振兴门派奖励)。
	gbpoint = "gbpoint"
	// yuanbao 是账号级元宝。
	yuanbao = wallet.AccountCurrency
	// featscountItem 是名绩点商品键; 它的 itemId 就是 featscount 币种名,
	// 由 social 模块存在角色档 _teacherBuild.featscount, 这里不另立账。
	featscountItem = "400030"
	featscountKey  = "featscount"
	// teacherBuildKey 是 social 模块的师门建设账字段。
	teacherBuildKey = "_teacherBuild"
	// pursueBuildingID 是官方 SectBuilding::REVITALIZE_SECT_BUILDING_ID。
	pursueBuildingID = "115"
	// devoteDailyCap 是客户端写死的师门任务贡献点每日上限 (/4000)。
	devoteDailyCap = 4000
	// devoteGreetGift / devoteGreetGiftMingshi 是请安的贡献点 (普通/江湖名士)。
	devoteGreetGift        = 500
	devoteGreetGiftMingshi = 2500
	// freshTaskFreeTimes 是客户端 setRefreshButton 的免费刷新次数。
	freshTaskFreeTimes = 3
	// freshTaskMaxCost 是客户端 math.min((count-2)*10,100) 的封顶。
	freshTaskMaxCost = 100
	// speedUpHours / speedUpPerHour 是加速按钮的固定口径 (5 小时, 10 元宝/小时)。
	speedUpHours   = 5
	speedUpPerHour = 10
	// taskRecordLimit 是官方 find_record_limit。
	taskRecordLimit = 15
)

var materialAttrs = []string{
	"bmaterials1", "bmaterials2", "bmaterials3",
	"bmaterials4", "bmaterials5", "bmaterials6",
}

// businessError 是官方 errcode + errmsg 的领域错误。
type businessError struct {
	code    int
	message string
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

// reason 取出业务错误里的 errcode 与文案。
func reason(err error) (int, string) {
	var business *businessError
	if errors.As(err, &business) {
		return business.code, business.message
	}
	return 1, "服务器内部错误"
}

// Service 是 contentfill 域的领域入口。
//
// 账务边界:
//   - 角色状态 (货架/指派记录/红点/首充累充/名绩领取/振兴回执) 在角色档 _contentFill,
//     经 roledata.Update 串行化, 与物品同一次写入落盘。
//   - 师门贡献点/昌盛度/建材/元宝 的真源是 wallet.Ledger; 名绩点数是 _teacherBuild.featscount。
//   - 门派每日振兴次数跨角色共享, 在 SQLite (Store)。
//   - 首充/累充的累计充值额本服没有支付通道; 组合根可注入 SetRechargeTotal,
//     测试后门 init_test_festival_data 只写角色档的模拟额。
type Service struct {
	roles    *roledata.Service
	economy  *economy.Service
	ledger   *wallet.Ledger
	store    *Store
	content  *Content
	counter  *dataver.Counter
	log      *slog.Logger
	now      func() time.Time
	recharge func(ctx context.Context, accountID string, userID int64) (int64, error)
}

// NewService 构造领域服务; roles/economy/ledger/store/content 必须非空。
func NewService(
	roles *roledata.Service,
	economySvc *economy.Service,
	ledger *wallet.Ledger,
	store *Store,
	content *Content,
	counter *dataver.Counter,
	log *slog.Logger,
) (*Service, error) {
	switch {
	case roles == nil:
		return nil, errors.New("contentfill: roledata service is required")
	case economySvc == nil:
		return nil, errors.New("contentfill: economy service is required")
	case ledger == nil:
		return nil, errors.New("contentfill: wallet ledger is required")
	case store == nil:
		return nil, errors.New("contentfill: store is required")
	case content == nil:
		return nil, errors.New("contentfill: content is required")
	}
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		roles:   roles,
		economy: economySvc,
		ledger:  ledger,
		store:   store,
		content: content,
		counter: counter,
		log:     log,
		now:     time.Now,
	}, nil
}

// SetRechargeTotal 注入累计充值额 (元); 本服没有支付通道, 缺省恒为 0。
func (s *Service) SetRechargeTotal(fn func(ctx context.Context, accountID string, userID int64) (int64, error)) {
	s.recharge = fn
}

// Content 返回只读内容层 (供组合根与测试检查)。
func (s *Service) Content() *Content { return s.content }

// gameDay 返回 05:00 分界的游戏日 (官方 refresh_clock 04:59:59)。
func (s *Service) gameDay() string { return s.now().Add(-5 * time.Hour).Format("20060102") }

// naturalDay 返回自然日 (官方振兴门派用 date('Y-m-d'))。
func (s *Service) naturalDay() string { return s.now().Format("20060102") }

// dataVer 返回会话级版本号; 未注入时回 1 (与 Python next_dataver 缺省一致)。
func (s *Service) dataVer() int64 {
	if s.counter == nil {
		return 1
	}
	return s.counter.Next()
}

func roleKey(accountID string, userID int64) string {
	return accountID + ":" + strconv.FormatInt(userID, 10)
}

func roleBucket(userID int64) string { return strconv.FormatInt(userID, 10) }

// balance 读钱包余额 (元宝是账号级, 其余按角色)。
func (s *Service) balance(ctx context.Context, accountID string, userID int64, currency string) (int64, error) {
	bucket := roleBucket(userID)
	if currency == wallet.AccountCurrency {
		bucket = ""
	}
	value, err := s.ledger.Balance(ctx, accountID, bucket, currency)
	if err != nil {
		return 0, fmt.Errorf("contentfill: reading %s balance: %w", currency, err)
	}
	return value, nil
}

// credit 往钱包入账; amount <= 0 时跳过。
func (s *Service) credit(ctx context.Context, key, accountID string, userID int64, currency string, amount int64, reference string) (int64, error) {
	if amount <= 0 {
		return s.balance(ctx, accountID, userID, currency)
	}
	bucket := roleBucket(userID)
	if currency == wallet.AccountCurrency {
		bucket = ""
	}
	result, err := s.ledger.Credit(ctx, wallet.Entry{
		IdempotencyKey: key,
		AccountID:      accountID,
		RoleID:         bucket,
		Currency:       currency,
		Amount:         amount,
		Reference:      reference,
	})
	if err != nil {
		return 0, fmt.Errorf("contentfill: crediting %s: %w", currency, err)
	}
	return result.Balance, nil
}

// debit 从钱包扣账; 余额不足回官方 errcode 1。
func (s *Service) debit(ctx context.Context, key, accountID string, userID int64, currency string, amount int64, reference string) (int64, error) {
	if amount <= 0 {
		return s.balance(ctx, accountID, userID, currency)
	}
	bucket := roleBucket(userID)
	if currency == wallet.AccountCurrency {
		bucket = ""
	}
	result, err := s.ledger.Debit(ctx, wallet.Entry{
		IdempotencyKey: key,
		AccountID:      accountID,
		RoleID:         bucket,
		Currency:       currency,
		Amount:         amount,
		Reference:      reference,
	})
	if err != nil {
		if errors.Is(err, wallet.ErrInsufficientFunds) {
			return 0, fail("%s不足", currencyLabel(currency))
		}
		return 0, fmt.Errorf("contentfill: debiting %s: %w", currency, err)
	}
	return result.Balance, nil
}

// currencyLabel 是官方 Role.lua:getCHAttrName 的中文名 (不足提示用)。
func currencyLabel(currency string) string {
	switch currency {
	case gongxiandian:
		return "师门贡献点"
	case gbpoint:
		return "师门昌盛度"
	case yuanbao:
		return "元宝"
	case "gongxian":
		return "师门贡献"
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
	default:
		return currency
	}
}

// rechargeTotal 返回累计充值额: 注入账本优先, 其次是测试后门造的模拟额。
func (s *Service) rechargeTotal(ctx context.Context, accountID string, userID int64, st *contentState) (int64, error) {
	total := st.Festival.TestRecharge
	if s.recharge != nil {
		value, err := s.recharge(ctx, accountID, userID)
		if err != nil {
			return 0, fmt.Errorf("contentfill: reading recharge total: %w", err)
		}
		if value > total {
			total = value
		}
	}
	return total, nil
}

// walletEntryRefund 构造一次补偿扣款 (撤销已入账的昌盛度)。
func walletEntryRefund(accountID string, userID int64, key string, amount int64) wallet.Entry {
	return wallet.Entry{
		IdempotencyKey: key + ":refund",
		AccountID:      accountID,
		RoleID:         roleBucket(userID),
		Currency:       gbpoint,
		Amount:         amount,
		Reference:      "sect revitalization rollback",
	}
}

// asInt 把 JSON 里的数字/数字串转成 int64。
func asInt(value any) int64 {
	switch typed := value.(type) {
	case nil:
		return 0
	case int:
		return int64(typed)
	case int64:
		return typed
	case float64:
		return int64(typed)
	case float32:
		return int64(typed)
	case json.Number:
		parsed, err := typed.Int64()
		if err != nil {
			value, ferr := typed.Float64()
			if ferr != nil {
				return 0
			}
			return int64(value)
		}
		return parsed
	case bool:
		if typed {
			return 1
		}
		return 0
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		if err != nil {
			return 0
		}
		return int64(parsed)
	default:
		return 0
	}
}

// asString 把 JSON 标量转成去掉首尾空白的字符串。
func asString(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(typed)
	case bool:
		if typed {
			return "true"
		}
		return "false"
	default:
		return strings.TrimSpace(fmt.Sprint(value))
	}
}

// asStringList 把 []any 转成字符串列表 (跳过空值)。
func asStringList(value any) []string {
	rows, ok := value.([]any)
	if !ok {
		if typed, ok := value.([]string); ok {
			return typed
		}
		return nil
	}
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		if text := asString(row); text != "" {
			out = append(out, text)
		}
	}
	return out
}
