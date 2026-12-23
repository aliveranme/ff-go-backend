// Package feed provides the result history and spectator count shared by the local fight modes.
package feed

import (
	"cmp"
	"context"
	"database/sql"
	"embed"
	json "encoding/json/v2"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const (
	retainedReports = 512
	publicLimit     = 100
	challengeLimit  = 10
)

// BiwuStateKey is the save document field that holds the local spectator state.
const BiwuStateKey = "_biwu"

//go:embed migrations/*.sql
var migrations embed.FS

// Migrations supplies the shared history schema to both fight modules.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		panic(err)
	}
	return sub
}

// Result describes an accepted report. Recipient is set for a defending spectator's result.
type Result struct {
	Player    string
	Opponent  string
	Outcome   string
	At        time.Time
	Recipient roledata.Identity
}

func (r Result) message() (string, error) {
	player := cmp.Or(strings.TrimSpace(r.Player), "无名侠客")
	opponent := cmp.Or(strings.TrimSpace(r.Opponent), "对手")
	switch r.Outcome {
	case "win":
		return fmt.Sprintf("%s在擂台上战胜了%s。", player, opponent), nil
	case "lose":
		return fmt.Sprintf("%s在擂台上负于%s。", player, opponent), nil
	case "run":
		return fmt.Sprintf("%s在与%s的比试中退场。", player, opponent), nil
	case "cancel":
		return fmt.Sprintf("%s取消了本场比试。", player), nil
	default:
		return "", fmt.Errorf("fight feed: unexpected result %q", r.Outcome)
	}
}

// Record adds one public result while the corresponding role update is still in tx.
func Record(ctx context.Context, tx *sql.Tx, result Result) error {
	message, err := result.message()
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO local_fight_history
		(message, reported_at, recipient_account, recipient_user_id) VALUES (?, ?, ?, ?)`,
		message, result.At.Unix(), result.Recipient.AccountID, result.Recipient.UserID); err != nil {
		return fmt.Errorf("fight feed: recording result: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM local_fight_history WHERE id <= (
		SELECT id FROM local_fight_history ORDER BY id DESC LIMIT 1 OFFSET ?
	)`, retainedReports); err != nil {
		return fmt.Errorf("fight feed: pruning history: %w", err)
	}
	return nil
}

// Messages returns the most recent local results in the legacy object shape.
func Messages(ctx context.Context, roles *roledata.Service) ([]map[string]any, error) {
	messages := []map[string]any{}
	err := roles.InTransaction(ctx, nil, func(tx *roledata.Transaction) error {
		rows, err := tx.SQL.QueryContext(ctx, `SELECT message FROM local_fight_history ORDER BY id DESC LIMIT ?`, publicLimit)
		if err != nil {
			return fmt.Errorf("fight feed: reading history: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var message string
			if err := rows.Scan(&message); err != nil {
				return fmt.Errorf("fight feed: scanning history: %w", err)
			}
			messages = append(messages, map[string]any{"msg": message})
		}
		return rows.Err()
	})
	return messages, err
}

// ReadChallenges returns and marks the recipient's oldest unread results for the local day.
func ReadChallenges(ctx context.Context, roles *roledata.Service, recipient roledata.Identity, now time.Time) ([]string, error) {
	if recipient.UserID <= 0 || recipient.AccountID == "" {
		return []string{}, nil
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	type entry struct {
		id      int64
		message string
	}
	entries := []entry{}
	err := roles.InTransaction(ctx, nil, func(tx *roledata.Transaction) error {
		rows, err := tx.SQL.QueryContext(ctx, `UPDATE local_fight_history SET is_read = 1 WHERE id IN (
		    SELECT id FROM local_fight_history WHERE recipient_account = ? AND recipient_user_id = ?
		    AND is_read = 0 AND reported_at >= ? AND reported_at < ? ORDER BY id LIMIT ?
		) RETURNING id, message`, recipient.AccountID, recipient.UserID,
			today.Unix(), today.AddDate(0, 0, 1).Unix(), challengeLimit)
		if err != nil {
			return fmt.Errorf("fight feed: reading challenges: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var report entry
			if err := rows.Scan(&report.id, &report.message); err != nil {
				return fmt.Errorf("fight feed: scanning challenge: %w", err)
			}
			entries = append(entries, report)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(entries, func(a, b entry) int { return cmp.Compare(a.id, b.id) })
	messages := make([]string, 0, len(entries))
	for _, report := range entries {
		messages = append(messages, report.message)
	}
	return messages, nil
}

// ActiveWatchers counts current persisted watch sessions, including the requester.
func ActiveWatchers(ctx context.Context, roles *roledata.Service, requester *roledata.Role, now time.Time) (int, error) {
	id := roledata.Identity{AccountID: requester.AccountID, UserID: requester.UserID}
	others, err := roles.LocalRoles(ctx, id)
	if err != nil {
		return 0, err
	}
	day := now.Add(-5 * time.Hour).Format("20060102")
	var count int
	for _, role := range append(others, requester) {
		var state struct {
			Day   string `json:"day"`
			Watch struct {
				IsActive bool  `json:"active"`
				Expired  int64 `json:"expired"`
			} `json:"watch"`
		}
		raw := role.String(BiwuStateKey)
		if role.UserID <= 0 || raw == "" || json.Unmarshal([]byte(raw), &state) != nil {
			continue
		}
		if state.Day == day && state.Watch.IsActive && state.Watch.Expired > now.Unix() {
			count++
		}
	}
	return count, nil
}
