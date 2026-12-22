package players

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/aliveranme/ff-go-backend/internal/platform/web"
)

type listResponse struct {
	Players []Player `json:"players"`
	Count   int      `json:"count"`
}

func (m *Module) handleCreate(w http.ResponseWriter, r *http.Request) {
	var req createPlayerRequest
	if err := web.DecodeJSON(w, r, &req); err != nil {
		m.log.Debug("invalid create player request", "err", err)
		m.writeError(w, http.StatusBadRequest, "invalid_body", `请求体必须是 {"name":"..."}`)
		return
	}

	player, err := m.service.Create(r.Context(), req.Name)
	if err != nil {
		m.writeServiceError(w, err)
		return
	}

	w.Header().Set("Location", "/api/v1/players/"+player.ID.String())
	m.writeJSON(w, http.StatusCreated, player)
}

func (m *Module) handleGet(w http.ResponseWriter, r *http.Request) {
	player, err := m.service.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		m.writeServiceError(w, err)
		return
	}
	m.writeJSON(w, http.StatusOK, player)
}

func (m *Module) handleList(w http.ResponseWriter, r *http.Request) {
	limit, err := queryInt(r, "limit")
	if err != nil {
		m.writeServiceError(w, err)
		return
	}
	offset, err := queryInt(r, "offset")
	if err != nil {
		m.writeServiceError(w, err)
		return
	}

	players, err := m.service.List(r.Context(), limit, offset)
	if err != nil {
		m.writeServiceError(w, err)
		return
	}
	m.writeJSON(w, http.StatusOK, listResponse{Players: players, Count: len(players)})
}

// queryInt 解析可选整数参数, 缺省为 0 交给 Service 收敛。
func queryInt(r *http.Request, key string) (int, error) {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return 0, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, &ValidationError{Field: key, Message: "必须是整数"}
	}
	return value, nil
}

func (m *Module) writeServiceError(w http.ResponseWriter, err error) {
	if ve, ok := errors.AsType[*ValidationError](err); ok {
		m.writeError(w, http.StatusBadRequest, "invalid_"+ve.Field, ve.Message)
		return
	}

	switch {
	case errors.Is(err, ErrNotFound):
		m.writeError(w, http.StatusNotFound, "player_not_found", "玩家不存在")
	case errors.Is(err, ErrNameTaken):
		m.writeError(w, http.StatusConflict, "name_taken", "该昵称已被使用")
	default:
		m.log.Error("player request failed", "err", err)
		m.writeError(w, http.StatusInternalServerError, "internal_error", "internal server error")
	}
}

func (m *Module) writeJSON(w http.ResponseWriter, status int, payload any) {
	if err := web.Respond(w, status, payload); err != nil {
		m.log.Debug("writing response", "err", err)
	}
}

func (m *Module) writeError(w http.ResponseWriter, status int, code, message string) {
	if err := web.RespondError(w, status, code, message); err != nil {
		m.log.Debug("writing error response", "err", err)
	}
}
