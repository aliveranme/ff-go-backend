package players

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"uuid"
)

const (
	maxNameLength = 32
	defaultLimit  = 20
	maxListLimit  = 100
)

// Service 承载玩家档案的业务规则。
type Service struct {
	store *Store
}

// NewService 构造 Service。
func NewService(store *Store) *Service {
	return &Service{store: store}
}

// Create 校验昵称并创建 1 级、0 金币的新玩家。
func (s *Service) Create(ctx context.Context, name string) (Player, error) {
	name = strings.TrimSpace(name)
	if err := validateName(name); err != nil {
		return Player{}, err
	}

	// SQLite 以毫秒整数保存时间, 先截断保证响应与落库值一致。
	now := time.Now().UTC().Truncate(time.Millisecond)
	player := Player{
		ID:        uuid.New(),
		Name:      name,
		Level:     1,
		Gold:      0,
		CreatedAt: now,
		UpdatedAt: now,
	}
	return s.store.Create(ctx, player)
}

// Get 解析并查询玩家 ID。
func (s *Service) Get(ctx context.Context, rawID string) (Player, error) {
	id, err := uuid.Parse(strings.TrimSpace(rawID))
	if err != nil {
		return Player{}, &ValidationError{Field: "id", Message: "必须是合法的 UUID"}
	}
	return s.store.Get(ctx, id)
}

// List 返回一页玩家, limit/offset 越界时自动收敛。
func (s *Service) List(ctx context.Context, limit, offset int) ([]Player, error) {
	if limit <= 0 {
		limit = defaultLimit
	}
	limit = min(limit, maxListLimit)
	offset = max(offset, 0)
	return s.store.List(ctx, limit, offset)
}

func validateName(name string) error {
	if name == "" {
		return &ValidationError{Field: "name", Message: "不能为空"}
	}
	if n := utf8.RuneCountInString(name); n > maxNameLength {
		return &ValidationError{Field: "name", Message: fmt.Sprintf("不能超过 %d 个字符", maxNameLength)}
	}
	if strings.ContainsFunc(name, unicode.IsControl) {
		return &ValidationError{Field: "name", Message: "不能包含控制字符"}
	}
	return nil
}
