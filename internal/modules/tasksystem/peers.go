package tasksystem

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"strings"
)

// Peer 是一名同门玩家。
type Peer struct {
	UserID      int64
	Name        string
	FamilyLevel int64
	Level       int64
	Menpai      string
}

// PeerDirectory 提供同门玩家目录。
//
// 官方从门派排行榜 Redis 取前 500 名, 再回 tbl_user 补 name/familyLevel/lv;
// 本服没有排行榜服务, 由组合根注入一个从角色档里查的目录。没有注入时目录
// 为空, 对应官方 "没有同门玩家可供指派" 的空列表。
type PeerDirectory interface {
	SameMenpai(ctx context.Context, menpai string, excludeUserID int64, limit int) ([]Peer, error)
}

// emptyPeers 是默认目录: 没有任何同门。
type emptyPeers struct{}

func (emptyPeers) SameMenpai(context.Context, string, int64, int) ([]Peer, error) {
	return nil, nil
}

// rolePeers 从 role_saves 读玩家档 (官方 tbl_user 的等价物)。
//
// 与 miscsystems.RandomUserData 同一取舍: 直接查询 role_saves 的跨角色视图;
// role_saves 是存档模块的公开表结构, 不经过角色锁, 只读取已落盘的值。
type rolePeers struct {
	db *sql.DB
}

// NewRolePeerDirectory 用角色档表构造同门目录; db 为空时返回空目录。
func NewRolePeerDirectory(db *sql.DB) PeerDirectory {
	if db == nil {
		return emptyPeers{}
	}
	return &rolePeers{db: db}
}

// SameMenpai 返回同门玩家; menpai 为空时不过滤门派。
func (p *rolePeers) SameMenpai(ctx context.Context, menpai string, excludeUserID int64, limit int) ([]Peer, error) {
	if limit <= 0 {
		limit = 500
	}
	rows, err := p.db.QueryContext(ctx,
		`SELECT userid, document FROM role_saves WHERE userid <> ?
		 ORDER BY updated_at_ms DESC LIMIT ?`, excludeUserID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Peer, 0, limit)
	seen := make(map[int64]struct{}, limit)
	for rows.Next() {
		var userID int64
		var document []byte
		if err := rows.Scan(&userID, &document); err != nil {
			return nil, err
		}
		peer, ok := decodePeer(document, userID)
		if !ok {
			continue
		}
		if menpai != "" && peer.Menpai != menpai {
			continue
		}
		if _, duplicate := seen[peer.UserID]; duplicate {
			continue
		}
		seen[peer.UserID] = struct{}{}
		out = append(out, peer)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// decodePeer 解析角色档里的 name/lv/menpai/family.level。
func decodePeer(document []byte, fallbackID int64) (Peer, bool) {
	decoder := json.NewDecoder(strings.NewReader(string(document)))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return Peer{}, false
	}
	doc, ok := value.(map[string]any)
	if !ok {
		list, listOK := value.([]any)
		if !listOK || len(list) == 0 {
			return Peer{}, false
		}
		doc, ok = list[0].(map[string]any)
		if !ok {
			return Peer{}, false
		}
	}
	name, _ := doc["name"].(string)
	if strings.TrimSpace(name) == "" {
		return Peer{}, false
	}
	menpai, _ := doc["menpai"].(string)
	if menpai == "" {
		if family, ok := doc["family"].(map[string]any); ok {
			menpai, _ = family["name"].(string)
		}
	}
	familyLevel := int64(0)
	if family, ok := doc["family"].(map[string]any); ok {
		if level, ok := numberToInt64(family["level"]); ok {
			familyLevel = level
		}
	}
	userID := fallbackID
	if number, ok := numberToInt64(doc["userid"]); ok && number > 0 {
		userID = number
	}
	level, _ := numberToInt64(doc["lv"])
	return Peer{
		UserID:      userID,
		Name:        name,
		FamilyLevel: familyLevel,
		Level:       level,
		Menpai:      menpai,
	}, true
}

// numberToInt64 把存档里的数字 (json.Number/float64/string) 转成 int64。
func numberToInt64(value any) (int64, bool) {
	switch v := value.(type) {
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n, true
		}
		if f, err := v.Float64(); err == nil {
			return int64(f), true
		}
	case float64:
		return int64(v), true
	case int64:
		return v, true
	case int:
		return int64(v), true
	case string:
		var n json.Number = json.Number(strings.TrimSpace(v))
		if number, err := n.Int64(); err == nil {
			return number, true
		}
	}
	return 0, false
}

// roleBucket 是钱包账本的角色分桶键 (与其它模块一致)。
func roleBucket(userID int64) string { return strconv.FormatInt(userID, 10) }
