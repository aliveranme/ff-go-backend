package payments

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
)

// 官方 MessageController 的队列/支付回调。返回纯文本。
const (
	pathCheckApplePay    = "POST /api/service/check_apple_pay_message/{id}"
	pathCheckNotFinished = "GET /api/service/check_not_finished_message"
	pathChongzhi         = "POST /api/service/chongzhi"
	pathMessage          = "POST /api/v5/message/{id}"
	pathUpdateVersion    = "GET /api/v5/update_game_version"
	pathUpdateVersionAny = "GET /api/v5/update_game_version/{args...}"
)

// NoticeQueue reports pending local notices and delivers server-created notices by queue ID.
type NoticeQueue interface {
	PendingNotices(ctx context.Context) (int64, error)
	AcknowledgeNotice(ctx context.Context, id int64) (bool, error)
}

// messagePassword 是官方 chongzhi 的管理密码; 默认关闭, 只有显式配置才接受。
func (m *Module) messagePassword() string {
	return strings.TrimSpace(os.Getenv("FF_MESSAGE_PASSWORD"))
}

func (m *Module) handleCheckApplePay(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" || id == "0" {
		writeText(w, "fail")
		return
	}
	// 本服没有苹果订单表; 官方在订单不存在时同样返回 fail。
	writeText(w, "fail")
}

func (m *Module) handleCheckNotFinished(w http.ResponseWriter, r *http.Request) {
	if m.notices == nil {
		writeText(w, "ok 0")
		return
	}
	pending, err := m.notices.PendingNotices(r.Context())
	if err != nil {
		m.log.Error("counting pending local notices", "err", err)
		writeText(w, "fail")
		return
	}
	writeText(w, "ok "+strconv.FormatInt(pending, 10))
}

func (m *Module) handleChongzhi(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil || len(raw) > maxBody {
		writeText(w, "1")
		return
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		writeText(w, "1")
		return
	}
	if _, ok := body["list"]; !ok {
		writeText(w, "1")
		return
	}
	password := m.messagePassword()
	if password == "" || text(body["passwd"]) != password {
		writeText(w, "2")
		return
	}
	list, ok := body["list"].([]any)
	if !ok {
		writeText(w, "3")
		return
	}
	lines := make([]string, 0, len(list))
	for _, item := range list {
		line, ok := item.(string)
		if !ok {
			encoded, _ := json.Marshal(item)
			lines = append(lines, string(encoded)+", item is not string")
			continue
		}
		parts := strings.Split(strings.TrimRight(line, ","), ",")
		if len(parts) != 4 {
			lines = append(lines, line+", item format is wrong")
			continue
		}
		// 没有跨库用户表; 与官方 db/user 不存在时的分支保持一致。
		lines = append(lines, "platform: "+parts[0]+", channel: "+parts[1]+
			", userid: "+parts[2]+", product_id: "+parts[3]+", user not found")
	}
	writeText(w, strings.Join(lines, "\n"))
}

func (m *Module) handleMessage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(strings.TrimSpace(r.PathValue("id")), 10, 63)
	if err != nil || id == 0 || m.notices == nil {
		writeText(w, "fail")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil || len(raw) > maxBody {
		writeText(w, "fail")
		return
	}
	var envelope struct {
		Kind string `json:"kind"`
	}
	if err := jsonv2.Unmarshal(raw, &envelope, jsonv2.RejectUnknownMembers(true)); err != nil || envelope.Kind != "local_notice" {
		writeText(w, "fail")
		return
	}
	// The stored notice supplies the recipient and text. The envelope only signals delivery.
	acknowledged, err := m.notices.AcknowledgeNotice(r.Context(), int64(id))
	if err != nil {
		m.log.Error("delivering queued local notice", "id", id, "err", err)
		writeText(w, "fail")
		return
	}
	if !acknowledged {
		writeText(w, "fail")
		return
	}
	writeText(w, "success")
}

func (m *Module) handleUpdateGameVersion(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	applibID := strings.TrimSpace(query.Get("applib_id"))
	appID := strings.TrimSpace(query.Get("app_id"))
	if applibID == "" || appID == "" {
		writeText(w, "fail")
		return
	}
	// 没有热更目录/数据库 option 表; 只返回官方成功标记, 不写入版本。
	writeText(w, "success")
}

func writeText(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(body))
}
