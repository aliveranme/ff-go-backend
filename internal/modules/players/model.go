// Package players 负责玩家档案的创建、查询与列表。
package players

import (
	"time"

	"uuid"
)

// Player 是对外的玩家档案。
type Player struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Level     int64     `json:"level"`
	Gold      int64     `json:"gold"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// createPlayerRequest 是 POST /api/v1/players 的请求体。
type createPlayerRequest struct {
	Name string `json:"name"`
}
