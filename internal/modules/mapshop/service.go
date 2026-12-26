package mapshop

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
)

// Service is the map/merchant misc domain entry point.
//
// Accounting boundaries:
//   - role-scoped currencies (yinpiao/money) and every counter live in the role
//     document and are written by the same roledata.Update, so a request either
//     charges and records or does neither;
//   - yuanbao is the account currency in wallet.Ledger. Wallet debits use a
//     state-derived idempotency key, so a retried request cannot pay twice;
//   - items granted by get_seventh_reward stay in the role document as well.
type Service struct {
	roles    *roledata.Service
	economy  *economy.Service
	ledger   *wallet.Ledger
	content  *Content
	versions *dataver.Counter
	log      *slog.Logger
	now      func() time.Time
}

// NewService constructs the domain service.
func NewService(
	roles *roledata.Service,
	economySvc *economy.Service,
	ledger *wallet.Ledger,
	content *Content,
	versions *dataver.Counter,
	log *slog.Logger,
) (*Service, error) {
	switch {
	case roles == nil:
		return nil, errors.New("mapshop: roledata service is required")
	case content == nil:
		return nil, errors.New("mapshop: content is required")
	}
	if versions == nil {
		versions = dataver.New(0)
	}
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		roles:    roles,
		economy:  economySvc,
		ledger:   ledger,
		content:  content,
		versions: versions,
		log:      log,
		now:      func() time.Time { return time.Now().In(cstZone) },
	}, nil
}

// Content returns the embedded read-only content snapshot.
func (s *Service) Content() *Content { return s.content }

func (s *Service) nextDataVer() int64 { return s.versions.Next() }

func (s *Service) today() string { return s.now().Format("2006-01-02") }

func roleBucket(userID int64) string { return strconv.FormatInt(userID, 10) }

// update runs fn under the per-role lock and persists the module state in the
// same role-document write as any currency/item changes fn makes.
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
		result, err := fn(role, st)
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
		return nil, fmt.Errorf("mapshop: updating role %q/%d: %w", accountID, userID, err)
	}
	return out, nil
}

func (s *Service) load(ctx context.Context, accountID string, userID int64) (*roledata.Role, *state, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, nil, err
	}
	st, err := loadState(role)
	if err != nil {
		return nil, nil, err
	}
	return role, st, nil
}

func (s *Service) yuanbaoBalance(ctx context.Context, accountID string, userID int64) (int64, error) {
	if s.ledger == nil {
		return 0, nil
	}
	return s.ledger.Balance(ctx, accountID, roleBucket(userID), wallet.AccountCurrency)
}

// debitYuanbao charges the account wallet. The key is derived from the role
// state *before* the action, so client retries replay instead of double-charging.
func (s *Service) debitYuanbao(ctx context.Context, accountID string, userID int64, amount int64, key, reference string) error {
	if amount <= 0 {
		return nil
	}
	if s.ledger == nil {
		return failf(1, "元宝不足")
	}
	_, err := s.ledger.Debit(ctx, wallet.Entry{
		IdempotencyKey: key,
		AccountID:      accountID,
		RoleID:         roleBucket(userID),
		Currency:       wallet.AccountCurrency,
		Amount:         amount,
		Reference:      reference,
	})
	if errors.Is(err, wallet.ErrInsufficientFunds) {
		return failf(1, "元宝不足")
	}
	if err != nil {
		return err
	}
	return nil
}

// withYuanbaoMessage preserves non-currency failures and changes only the
// official endpoint's insufficient-funds errmsg.
func withYuanbaoMessage(err error, message string) error {
	var problem *fault
	if errors.As(err, &problem) && problem.Message == "元宝不足" {
		return failf(problem.Code, "%s", message)
	}
	return err
}

func (s *Service) creditYuanbao(ctx context.Context, accountID string, userID int64, amount int64, key, reference string) error {
	if amount <= 0 || s.ledger == nil {
		return nil
	}
	_, err := s.ledger.Credit(ctx, wallet.Entry{
		IdempotencyKey: key,
		AccountID:      accountID,
		RoleID:         roleBucket(userID),
		Currency:       wallet.AccountCurrency,
		Amount:         amount,
		Reference:      reference,
	})
	return err
}

// ---------------------------------------------------------------- exam timing

// examWindow is one `exam_area`/`view_area` of the official exam_conf option.
// The archived package has the comments but not the DB option row, so the
// defaults documented next to each official controller are used.
type examWindow struct {
	Days  []int
	Begin string
	End   string
}

var (
	examWindows = map[int64]examWindow{
		0: {Days: []int{1, 2, 3, 4, 5}, Begin: "00:00:03", End: "23:59:59"},
		1: {Days: []int{1, 2, 3, 4, 5}, Begin: "00:00:03", End: "23:59:59"},
		2: {Days: []int{6, 7}, Begin: "09:00:03", End: "21:00:00"},
	}
	viewWindows = map[int64]examWindow{
		1: {Days: []int{6, 7}, Begin: "09:00:03", End: "21:00:00"},
		2: {Days: []int{1, 2, 3}, Begin: "00:00:03", End: "23:59:59"},
	}
)

// checkTimeArea copies BaseExamModel::checkTimeArea: the first day of a range
// is only open after Begin, the last day only before End, middle days all day.
func checkTimeArea(now time.Time, window examWindow) bool {
	if len(window.Days) == 0 {
		return false
	}
	weekday := int(now.Weekday())
	if weekday == 0 {
		weekday = 7
	}
	first := window.Days[0]
	last := window.Days[len(window.Days)-1]
	inRange := false
	for _, day := range window.Days {
		if day == weekday {
			inRange = true
			break
		}
	}
	if !inRange {
		return false
	}
	begin, err := time.ParseInLocation("15:04:05", window.Begin, now.Location())
	if err != nil {
		return false
	}
	end, err := time.ParseInLocation("15:04:05", window.End, now.Location())
	if err != nil {
		return false
	}
	begin = time.Date(now.Year(), now.Month(), now.Day(), begin.Hour(), begin.Minute(), begin.Second(), 0, now.Location())
	end = time.Date(now.Year(), now.Month(), now.Day(), end.Hour(), end.Minute(), end.Second(), 0, now.Location())
	switch weekday {
	case first:
		return now.After(begin)
	case last:
		return now.Before(end)
	default:
		return true
	}
}

func (s *Service) canExamTime(level int64) bool {
	window, ok := examWindows[level]
	if !ok {
		return false
	}
	return checkTimeArea(s.now(), window)
}

func (s *Service) canLookBoard(level int64) bool {
	window, ok := viewWindows[level]
	if !ok {
		return false
	}
	return checkTimeArea(s.now(), window)
}

// weekKey is the Monday of the current week (tbl_exam_time.wid semantics).
func weekKey(now time.Time) string {
	weekday := int(now.Weekday())
	if weekday == 0 {
		weekday = 7
	}
	monday := now.AddDate(0, 0, -(weekday - 1))
	return monday.Format("2006-01-02")
}

// formatLeft renders BaseExamModel::getLeftTime ("N天N小时N分N秒").
func formatLeft(duration time.Duration) string {
	if duration < 0 {
		duration = 0
	}
	seconds := int64(duration / time.Second)
	day := seconds / 86400
	hour := (seconds % 86400) / 3600
	minute := (seconds % 3600) / 60
	second := seconds % 60
	return fmt.Sprintf("%d天%d小时%d分%d秒", day, hour, minute, second)
}

// examBoardDeadline mirrors getExamStatus's countdown targets.
func (s *Service) examBoardDeadline(level int64) time.Time {
	now := s.now()
	weekday := int(now.Weekday())
	if weekday == 0 {
		weekday = 7
	}
	switch level {
	case 1:
		saturday := now.AddDate(0, 0, 6-weekday)
		return time.Date(saturday.Year(), saturday.Month(), saturday.Day(), 9, 0, 0, 0, now.Location())
	case 2:
		monday := now.AddDate(0, 0, 8-weekday)
		return time.Date(monday.Year(), monday.Month(), monday.Day(), 0, 0, 0, 0, now.Location())
	default:
		return now
	}
}

// cstZone 统一使用官方 UTC+8 时区做日切（G7-512）。
var cstZone = time.FixedZone("CST", 8*3600)
