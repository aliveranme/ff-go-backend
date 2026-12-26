package savetransfer

import (
	"bytes"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"math"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/mailbox"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

// accountProgress is the allowlist of independently stored state in the v3 archive.
// User IDs refer to the source manifest. Account IDs and wallet replay keys are
// supplied by the destination, never read from this document.
type accountProgress struct {
	SlotsBought int               `json:"slotsBought"`
	Profiles    []roleProfile     `json:"profiles"`
	Wallets     []walletBalance   `json:"wallets"`
	Mailboxes   []mailboxSnapshot `json:"mailboxes"`
	Notices     []noticeSnapshot  `json:"notices"`
}

type roleProfile struct {
	UserID    int64  `json:"userid"`
	Name      string `json:"name"`
	CreatedAt int64  `json:"createdAtMs"`
}

type walletBalance struct {
	UserID   int64  `json:"userid"` // 0 denotes the account wallet.
	Currency string `json:"currency"`
	Balance  int64  `json:"balance"`
}

type noticeSnapshot struct {
	UserID      int64  `json:"userid"`
	Key         string `json:"key"`
	Title       string `json:"title"`
	Contents    string `json:"contents"`
	DeliveredAt *int64 `json:"deliveredAt"`
}

type mailboxSnapshot struct {
	UserID          int64         `json:"userid"`
	NextID          int64         `json:"nextId"`
	CurrencyVersion int64         `json:"currencyVersion"`
	Messages        []mailMessage `json:"messages"`
}

type mailMessage struct {
	ID          int64          `json:"id"`
	Title       string         `json:"title"`
	Contents    string         `json:"contents"`
	IsRead      int            `json:"isRead"`
	IsGet       int            `json:"isGet"`
	ExpireAt    int64          `json:"expireAt"`
	Attachments jsontext.Value `json:"attachments"`
	Claim       *mailClaim     `json:"claim,omitempty"`
}

// Only receipts for the mailbox's own yuanbao ledger operation are portable.
// The destination reconstructs the idempotency key from its account and user ID.
type mailClaim struct {
	Delta        int64 `json:"delta"`
	BalanceAfter int64 `json:"balanceAfter"`
	CreatedAt    int64 `json:"createdAtMs"`
}

func validateProgress(snapshot accountSnapshot) error {
	progress := snapshot.Progress
	if progress.SlotsBought < 1 || progress.SlotsBought > maxRoles {
		return fmt.Errorf("%w: invalid slot entitlement", ErrManifest)
	}
	highestSlot := 0
	for _, role := range snapshot.Roles {
		if role.SlotIndex > highestSlot {
			highestSlot = role.SlotIndex
		}
	}
	for _, slot := range snapshot.EmptySlots {
		if slot > highestSlot {
			highestSlot = slot
		}
	}
	if progress.SlotsBought < highestSlot {
		return fmt.Errorf("%w: slot entitlement %d covers only up to slot %d", ErrManifest, progress.SlotsBought, highestSlot)
	}
	missingEconomy := progress.Wallets == nil || progress.Mailboxes == nil
	if missingEconomy || progress.Profiles == nil || progress.Notices == nil {
		return fmt.Errorf("%w: missing portable progress collections", ErrManifest)
	}
	owners := make(map[int64]struct{}, len(snapshot.Roles))
	for _, role := range snapshot.Roles {
		owners[role.UserID] = struct{}{}
	}
	profiles := make(map[int64]struct{}, len(progress.Profiles))
	for _, profile := range progress.Profiles {
		if _, ok := owners[profile.UserID]; !ok {
			return fmt.Errorf("%w: unknown profile owner", ErrManifest)
		}
		if _, dup := profiles[profile.UserID]; dup {
			return fmt.Errorf("%w: profile owner", ErrDuplicate)
		}
		profiles[profile.UserID] = struct{}{}
		if len(profile.Name) > 1024 || profile.CreatedAt < 0 {
			return fmt.Errorf("%w: invalid role profile", ErrManifest)
		}
	}

	type walletKey struct {
		userID   int64
		currency string
	}
	wallets := make(map[walletKey]struct{}, len(progress.Wallets))
	for _, balance := range progress.Wallets {
		if _, ok := owners[balance.UserID]; !ok && balance.UserID != 0 {
			return fmt.Errorf("%w: unknown wallet owner", ErrManifest)
		}
		if (balance.UserID == 0) != (balance.Currency == wallet.AccountCurrency) {
			return fmt.Errorf("%w: incorrect wallet scope", ErrManifest)
		}
		if !roleIDPattern.MatchString(balance.Currency) || balance.Balance < 0 || balance.Balance > wallet.MaxValue {
			return fmt.Errorf("%w: invalid wallet balance", ErrManifest)
		}
		key := walletKey{userID: balance.UserID, currency: balance.Currency}
		if _, dup := wallets[key]; dup {
			return fmt.Errorf("%w: wallet balance", ErrDuplicate)
		}
		wallets[key] = struct{}{}
	}

	mailboxes := make(map[int64]struct{}, len(progress.Mailboxes))
	for _, box := range progress.Mailboxes {
		if _, ok := owners[box.UserID]; !ok {
			return fmt.Errorf("%w: unknown mailbox owner", ErrManifest)
		}
		if _, dup := mailboxes[box.UserID]; dup {
			return fmt.Errorf("%w: mailbox owner", ErrDuplicate)
		}
		mailboxes[box.UserID] = struct{}{}
		if err := validateMailbox(box); err != nil {
			return err
		}
	}
	type noticeKey struct {
		userID int64
		key    string
	}
	notices := make(map[noticeKey]struct{}, len(progress.Notices))
	for _, notice := range progress.Notices {
		if _, ok := owners[notice.UserID]; !ok {
			return fmt.Errorf("%w: unknown notice owner", ErrManifest)
		}
		missingText := strings.TrimSpace(notice.Title) == "" && strings.TrimSpace(notice.Contents) == ""
		if strings.TrimSpace(notice.Key) == "" || missingText || (notice.DeliveredAt != nil && *notice.DeliveredAt < 0) {
			return fmt.Errorf("%w: invalid mailbox notice", ErrManifest)
		}
		key := noticeKey{userID: notice.UserID, key: notice.Key}
		if _, dup := notices[key]; dup {
			return fmt.Errorf("%w: mailbox notice", ErrDuplicate)
		}
		notices[key] = struct{}{}
	}
	return nil
}

func validateMailbox(box mailboxSnapshot) error {
	badNextID := box.NextID <= 0 || box.NextID == math.MaxInt64
	badVersion := box.CurrencyVersion <= 0 || box.CurrencyVersion == math.MaxInt64
	if badNextID || badVersion || box.Messages == nil {
		return fmt.Errorf("%w: invalid mailbox counters", ErrManifest)
	}
	seen := make(map[int64]struct{}, len(box.Messages))
	for _, message := range box.Messages {
		if message.ID <= 0 || message.ID >= box.NextID || message.ExpireAt < 0 {
			return fmt.Errorf("%w: invalid mail id or expiry", ErrManifest)
		}
		if message.IsRead < mailbox.Unread || message.IsRead > mailbox.IsRead ||
			message.IsGet < mailbox.NotAward || message.IsGet > mailbox.GetAward {
			return fmt.Errorf("%w: invalid mail state", ErrManifest)
		}
		if _, dup := seen[message.ID]; dup {
			return fmt.Errorf("%w: mail id", ErrDuplicate)
		}
		seen[message.ID] = struct{}{}
		var attachments mailbox.Attachments
		if message.Attachments.Kind() != '{' {
			return fmt.Errorf("%w: mail attachments must be an object", ErrManifest)
		}
		if err := jsonv2.Unmarshal(message.Attachments, &attachments, jsonv2.RejectUnknownMembers(true)); err != nil {
			return fmt.Errorf("%w: invalid mail attachments: %w", ErrManifest, err)
		}
		if claim := message.Claim; claim != nil {
			invalidDelta := claim.Delta <= 0 || claim.Delta > claim.BalanceAfter
			if invalidDelta || claim.BalanceAfter > wallet.MaxValue || claim.CreatedAt < 0 {
				return fmt.Errorf("%w: invalid mail claim", ErrManifest)
			}
		}
	}
	return nil
}

// portableRoleDocument keeps protocol and identity data local to its original
// installation. A nonzero userID also rebinds the save to a destination user.
func portableRoleDocument(document, destination []byte, userID int64) ([]byte, error) {
	fields, tail, err := readRoleFields(document)
	if err != nil {
		return nil, err
	}
	var localFields map[string]jsontext.Value
	if len(destination) != 0 {
		localFields, _, err = readRoleFields(destination)
		if err != nil {
			return nil, err
		}
	}
	_, hasToken := fields["primeryKey"]
	delete(fields, "primeryKey")
	accountFiltered, err := replacePrivateFields(fields, localFields, "_account", "realname", "sessions")
	if err != nil {
		return nil, err
	}
	socialFiltered, err := replacePrivateFields(fields, localFields, "_social", "realname")
	if err != nil {
		return nil, err
	}
	if userID > 0 {
		var id any = userID
		if fields["userid"].Kind() == '"' {
			id = fmt.Sprint(userID)
		}
		fields["userid"], err = jsonv2.Marshal(id)
		if err != nil {
			return nil, fmt.Errorf("%w: encoding role userid: %w", ErrManifest, err)
		}
	}
	if userID == 0 && !hasToken && !accountFiltered && !socialFiltered {
		return document, nil
	}
	updated, err := jsonv2.Marshal(fields, jsonv2.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("%w: encoding role identity: %w", ErrManifest, err)
	}
	if len(tail) != 0 {
		tail[0] = updated
		updated, err = jsonv2.Marshal(tail)
		if err != nil {
			return nil, fmt.Errorf("%w: encoding wrapped role: %w", ErrManifest, err)
		}
	}
	return updated, nil
}

func readRoleFields(document []byte) (map[string]jsontext.Value, []jsontext.Value, error) {
	var tail []jsontext.Value
	value := jsontext.Value(document)
	if value.Kind() == '[' {
		if err := jsonv2.Unmarshal(document, &tail); err != nil {
			return nil, nil, fmt.Errorf("%w: decoding wrapped role: %w", ErrManifest, err)
		}
		if len(tail) == 0 {
			return nil, nil, fmt.Errorf("%w: empty wrapped role", ErrManifest)
		}
		value = tail[0]
	}
	var fields map[string]jsontext.Value
	if err := jsonv2.Unmarshal(value, &fields); err != nil {
		return nil, nil, fmt.Errorf("%w: decoding role identity: %w", ErrManifest, err)
	}
	return fields, tail, nil
}

func replacePrivateFields(source, local map[string]jsontext.Value, key string, keys ...string) (bool, error) {
	values, err := readRoleNamespace(source[key])
	if err != nil {
		return false, fmt.Errorf("%w: reading source role state %s: %w", ErrManifest, key, err)
	}
	localValues, err := readRoleNamespace(local[key])
	if err != nil {
		return false, fmt.Errorf("%w: reading local role state %s: %w", ErrState, key, err)
	}
	var changed bool
	for _, field := range keys {
		if _, exists := values[field]; exists {
			changed = true
			delete(values, field)
		}
		if value, exists := localValues[field]; exists {
			changed = true
			values[field] = value
		}
	}
	if !changed {
		return false, nil
	}
	updated, err := jsonv2.Marshal(values, jsonv2.Deterministic(true))
	if err != nil {
		return false, fmt.Errorf("%w: writing role state %s: %w", ErrManifest, key, err)
	}
	kind := source[key].Kind()
	if kind == 0 || kind == 'n' {
		kind = local[key].Kind()
	}
	if kind == '"' {
		updated, err = jsonv2.Marshal(string(updated))
		if err != nil {
			return false, fmt.Errorf("%w: writing encoded role state %s: %w", ErrManifest, key, err)
		}
	}
	source[key] = updated
	return true, nil
}

func readRoleNamespace(value jsontext.Value) (map[string]jsontext.Value, error) {
	values := map[string]jsontext.Value{}
	if value.Kind() == '"' {
		var encoded string
		if err := jsonv2.Unmarshal(value, &encoded); err != nil {
			return nil, err
		}
		value = []byte(strings.TrimSpace(encoded))
	}
	if len(value) != 0 && !bytes.Equal(value, []byte("null")) {
		if err := jsonv2.Unmarshal(value, &values); err != nil {
			return nil, err
		}
	}
	return values, nil
}

func profileName(document []byte, userID int64) string {
	role, err := validateRoleDocument(document, userID)
	if err != nil {
		return ""
	}
	name, _ := role["name"].(string)
	return strings.TrimSpace(name)
}

func validJSONDocument(document []byte) bool {
	return jsontext.Value(bytes.TrimSpace(document)).IsValid()
}
