package homeland

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"strconv"
	"strings"
	"sync"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
)

const (
	// zhongChengMax is HomelandRoleUtil:getFidelityByLv(8)'s ceiling.
	zhongChengMax = 4000
	// bidWindow is the auction window in seconds (single-player server: short).
	bidWindow = 86400
	// claimWindow determines how long the winner can claim a deed before the plot opens again.
	claimWindow = 86400 * 7
	// askWindow is the buy-request settlement delay.
	askWindow = 60
	// askMinMultiple is the owner's minimum price multiple of startprice.
	askMinMultiple = 2
	// doorRoomType is HomelandRoomUtil:getDaMenRoomId's room.
	doorRoomType = "tsfangjian004"
)

// requestError carries an official errcode and message through the service.
type requestError struct {
	code    int
	message string
}

func (e *requestError) Error() string { return e.message }

func failf(code int, format string, args ...any) error {
	return &requestError{code: code, message: fmt.Sprintf(format, args...)}
}

func failMessage(err error) (int, string, bool) {
	var req *requestError
	if errors.As(err, &req) {
		return req.code, req.message, true
	}
	return 0, "", false
}

// Service implements the homeland domain over role state, content tables and
// the shared currency ledger.
type Service struct {
	roles   *roledata.Service
	economy *economy.Service
	ledger  *wallet.Ledger
	content *Content
	counter *dataver.Counter
	log     *slog.Logger
	now     func() time.Time

	landDB *sql.DB
	landMu sync.Mutex
}

// NewService wires the domain. content and roles are required; counter may be
// nil (wall clock fallback) and log may be nil.
func NewService(roles *roledata.Service, economySvc *economy.Service, ledger *wallet.Ledger, content *Content, counter *dataver.Counter, log *slog.Logger) (*Service, error) {
	if roles == nil || content == nil {
		return nil, errors.New("homeland: roles and content are required")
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

func (s *Service) nowUnix() int64 { return s.now().Unix() }

func (s *Service) nextDataVer() int64 {
	if s.counter != nil {
		return s.counter.Next()
	}
	return s.nowUnix()
}

func (s *Service) readRole(ctx context.Context, accountID string, userID int64) (*roledata.Role, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	if st, err := loadState(role); err == nil {
		s.migrateLegacyHome(role, st)
	}
	return role, nil
}

func (s *Service) update(ctx context.Context, accountID string, userID int64, fn func(*roledata.Role, *state) error) error {
	return s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		s.migrateLegacyHome(role, st)
		if err := fn(role, st); err != nil {
			return err
		}
		return saveState(role, st)
	})
}

// updateWithCost debits yuanbao from the wallet before applying the role
// update and refunds it if the update fails. Role-document currencies are
// spent inside fn, where they share the same serialised update.
func (s *Service) updateWithCost(ctx context.Context, accountID string, userID int64, currency string, amount int64, fn func(*roledata.Role, *state) error) error {
	currency = strings.TrimSpace(currency)
	if currency == "" {
		currency = "yinpiao"
	}
	if amount <= 0 || currency != "yuanbao" {
		return s.update(ctx, accountID, userID, fn)
	}
	if s.ledger == nil {
		return failf(1, "元宝不足")
	}
	key := s.idempotencyKey(accountID, userID, "debit")
	if _, err := s.ledger.Debit(ctx, wallet.Entry{
		IdempotencyKey: key,
		AccountID:      accountID,
		RoleID:         roleBucket(userID),
		Currency:       currency,
		Amount:         amount,
		Reference:      "homeland",
	}); err != nil {
		if errors.Is(err, wallet.ErrInsufficientFunds) {
			return failf(1, "元宝不足，需要%d元宝。", amount)
		}
		return err
	}
	if err := s.update(ctx, accountID, userID, fn); err != nil {
		if _, refundErr := s.ledger.Credit(ctx, wallet.Entry{
			IdempotencyKey: s.idempotencyKey(accountID, userID, "refund"),
			AccountID:      accountID,
			RoleID:         roleBucket(userID),
			Currency:       currency,
			Amount:         amount,
			Reference:      "homeland-refund",
		}); refundErr != nil {
			s.log.Error("homeland: refunding yuanbao", "err", refundErr)
		}
		return err
	}
	return nil
}

func (s *Service) idempotencyKey(accountID string, userID int64, action string) string {
	return fmt.Sprintf("homeland:%s:%d:%s:%d:%d", accountID, userID, action, s.nowUnix(), rand.Uint64())
}

func (s *Service) yuanbaoBalance(ctx context.Context, accountID string, userID int64) (int64, error) {
	if s.ledger == nil {
		return 0, nil
	}
	return s.ledger.Balance(ctx, accountID, roleBucket(userID), "yuanbao")
}

// debitYuanbao charges the account wallet from inside a role update.
func (s *Service) debitYuanbao(ctx context.Context, accountID string, userID int64, amount int64) error {
	if amount <= 0 {
		return nil
	}
	if s.ledger == nil {
		return failf(1, "元宝不足")
	}
	_, err := s.ledger.Debit(ctx, wallet.Entry{
		IdempotencyKey: s.idempotencyKey(accountID, userID, "debit"),
		AccountID:      accountID,
		RoleID:         roleBucket(userID),
		Currency:       "yuanbao",
		Amount:         amount,
		Reference:      "homeland",
	})
	if errors.Is(err, wallet.ErrInsufficientFunds) {
		return failf(1, "元宝不足")
	}
	return err
}

func (s *Service) creditYuanbao(ctx context.Context, accountID string, userID int64, amount int64) error {
	if amount <= 0 {
		return nil
	}
	if s.ledger == nil {
		return errors.New("homeland: wallet ledger is unavailable")
	}
	_, err := s.ledger.Credit(ctx, wallet.Entry{
		IdempotencyKey: s.idempotencyKey(accountID, userID, "credit"),
		AccountID:      accountID,
		RoleID:         roleBucket(userID),
		Currency:       "yuanbao",
		Amount:         amount,
		Reference:      "homeland-reward",
	})
	return err
}

func roleBucket(userID int64) string { return strconv.FormatInt(userID, 10) }

// currencyName renders the Chinese name used in official error messages.
func currencyName(currency string) string {
	switch currency {
	case "yuanbao":
		return "元宝"
	case "yinpiao":
		return "银票"
	default:
		return currency
	}
}

// spendRoleCurrency deducts a role-document currency, mapping the roledata
// error to the official rejection message.
func spendRoleCurrency(role *roledata.Role, currency string, amount int64) error {
	if amount <= 0 {
		return nil
	}
	if _, err := role.SpendCurrency(currency, amount); err != nil {
		if errors.Is(err, roledata.ErrInsufficientCurrency) {
			return failf(1, "%s不足，需要%d%s。", currencyName(currency), amount, currencyName(currency))
		}
		return err
	}
	return nil
}

func addRoleCurrency(role *roledata.Role, currency string, amount int64) {
	if amount <= 0 {
		return
	}
	_, _ = role.AddCurrency(currency, amount, 0)
}

// resolveMid picks the home id from the request body, then from the role's
// fq.mid. The client uses "0" when an older save has no home id.
func resolveMid(role *roledata.Role, requested string) string {
	if mid := strings.TrimSpace(requested); mid != "" {
		return mid
	}
	if mid := roleHomelandString(role, "fq", "mid"); mid != "" {
		return mid
	}
	return "0"
}

func roleHomeland(role *roledata.Role) map[string]any {
	doc, _ := role.Doc["Homeland"].(map[string]any)
	if doc == nil {
		return map[string]any{}
	}
	return doc
}

func roleHomelandString(role *roledata.Role, object, key string) string {
	doc := roleHomeland(role)
	nested, _ := doc[object].(map[string]any)
	if nested == nil {
		return ""
	}
	return valueString(nested[key])
}

func roleFQID(role *roledata.Role) string {
	return roleHomelandString(role, "fq", "fqId")
}

// setHomeLand updates fq.dpId/location in the role document, preserving every
// other Homeland/fq field.
func setHomeLand(role *roledata.Role, dpID, location string) {
	doc, _ := role.Doc["Homeland"].(map[string]any)
	if doc == nil {
		doc = map[string]any{}
	}
	fq, _ := doc["fq"].(map[string]any)
	if fq == nil {
		fq = map[string]any{}
	}
	fq["dpId"] = dpID
	fq["location"] = location
	if dpID == "" {
		fq["isbind"] = "N"
		fq["status"] = int64(0)
	} else {
		fq["isbind"] = "Y"
		fq["status"] = int64(1)
	}
	doc["fq"] = fq
	role.Doc["Homeland"] = doc
}

// houseRooms returns the effective room list for a home: the fq layout with
// transformed/deleted rooms applied, plus any room created outside the layout.
func (s *Service) houseRooms(role *roledata.Role, st *state, mid string) []HouseRoom {
	fqID := roleFQID(role)
	if fqID == "" {
		fqID = "yangzhou001"
	}
	layout, ok := s.content.House(fqID)
	if !ok {
		layout, _ = s.content.House("yangzhou001")
	}
	home := st.home(mid)
	out := make([]HouseRoom, 0, len(layout.Rooms))
	seen := map[string]struct{}{}
	for _, room := range layout.Rooms {
		effective := room
		if stateRoom := home.Rooms[room.FjID]; stateRoom != nil {
			if strings.TrimSpace(stateRoom.RoomType) != "" {
				effective.RoomType = strings.TrimSpace(stateRoom.RoomType)
			}
			if len(stateRoom.Link) > 0 {
				if effective.Links == nil {
					effective.Links = map[string]string{}
				} else {
					cloned := make(map[string]string, len(effective.Links)+len(stateRoom.Link))
					for k, v := range effective.Links {
						cloned[k] = v
					}
					effective.Links = cloned
				}
				for k, v := range stateRoom.Link {
					if strings.TrimSpace(v) != "" {
						effective.Links[k] = v
					}
				}
			}
		}
		if home.deleted(room.FjID) {
			continue
		}
		seen[room.FjID] = struct{}{}
		out = append(out, effective)
	}
	for rid, stateRoom := range home.Rooms {
		if _, ok := seen[rid]; ok {
			continue
		}
		if strings.EqualFold(stateRoom.IsDeleted, "Y") {
			continue
		}
		roomType := strings.TrimSpace(stateRoom.RoomType)
		if roomType == "" {
			continue
		}
		links := map[string]string{}
		for k, v := range stateRoom.Link {
			if strings.TrimSpace(v) != "" {
				links[k] = v
			}
		}
		out = append(out, HouseRoom{FjID: rid, Name: stateRoom.RoomName, RoomType: roomType, Links: links})
	}
	// Drop links pointing at deleted/nonexistent rooms so the client can never
	// be sent through a dangling doorway (docs/50, docs/54).
	valid := make(map[string]struct{}, len(out))
	for _, room := range out {
		valid[room.FjID] = struct{}{}
	}
	for i := range out {
		if len(out[i].Links) == 0 {
			continue
		}
		for dir, target := range out[i].Links {
			if target == "" {
				continue
			}
			if _, ok := valid[target]; !ok {
				delete(out[i].Links, dir)
			}
		}
	}
	return out
}

func (s *Service) entryRoom(role *roledata.Role, st *state, mid string) string {
	for _, room := range s.houseRooms(role, st, mid) {
		if room.RoomType == "tsfangjian002" {
			return room.FjID
		}
	}
	for _, room := range s.houseRooms(role, st, mid) {
		return room.FjID
	}
	return ""
}

func (s *Service) effectiveRoomType(role *roledata.Role, st *state, mid, roomID string) string {
	if roomID == "" {
		return ""
	}
	home := st.home(mid)
	if home.deleted(roomID) {
		return ""
	}
	if stateRoom := home.Rooms[roomID]; stateRoom != nil && strings.TrimSpace(stateRoom.RoomType) != "" {
		return strings.TrimSpace(stateRoom.RoomType)
	}
	for _, room := range s.houseRooms(role, st, mid) {
		if room.FjID == roomID {
			return room.RoomType
		}
	}
	return ""
}

func (s *Service) roomLimit(roomType string) int64 {
	if room, ok := s.content.RoomByID(roomType); ok && room.FurnitureLimit > 0 {
		return room.FurnitureLimit
	}
	return 4
}

func (s *Service) builtinItems(roomType string) []string {
	room, ok := s.content.RoomByID(roomType)
	if !ok {
		return nil
	}
	raw := strings.TrimSpace(room.NeizhiItem)
	if raw == "" {
		return nil
	}
	out := make([]string, 0)
	for _, part := range strings.Split(raw, ";") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// ownsHome mirrors Map::hasMapTheUser: the role's fq.mid is the only home this
// server knows about.
func (s *Service) ownsHome(role *roledata.Role, mid string) bool {
	mid = strings.TrimSpace(mid)
	if mid == "" {
		return false
	}
	return roleHomelandString(role, "fq", "mid") == mid
}

// checkVersion mirrors HomelandVersion::isEqual: the client echoes the integer
// version returned by the previous mutation.
func checkVersion(ver string, st *state) bool {
	return strings.TrimSpace(ver) == strconv.FormatInt(st.Ver, 10)
}

// dateDaysBetween mirrors PHP's strtotime(date('Y-m-d')) subtraction.
func dateDaysBetween(from, now int64) int64 {
	if from <= 0 {
		return 0
	}
	loc := time.Local
	a := time.Unix(from, 0).In(loc)
	b := time.Unix(now, 0).In(loc)
	start := time.Date(a.Year(), a.Month(), a.Day(), 0, 0, 0, 0, loc)
	end := time.Date(b.Year(), b.Month(), b.Day(), 0, 0, 0, 0, loc)
	days := int64(end.Sub(start) / (24 * time.Hour))
	if days < 0 {
		return 0
	}
	return days
}
