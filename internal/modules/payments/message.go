package payments

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
)

// 官方 MessageController 的队列/支付回调与客户端消息入口。
// 这些路由是给内部队列/支付回调用的纯文本接口, 不使用 FZJH03 加密。
const (
	pathCheckApplePay    = "POST /api/service/check_apple_pay_message/{id}"
	pathCheckNotFinished = "GET /api/service/check_not_finished_message"
	pathChongzhi         = "POST /api/service/chongzhi"
	pathMessage          = "POST /api/v5/message/{id}"
	pathUpdateVersion    = "GET /api/v5/update_game_version"
	pathUpdateVersionAny = "GET /api/v5/update_game_version/{args...}"
)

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

func (m *Module) handleCheckNotFinished(w http.ResponseWriter, _ *http.Request) {
	// 官方返回 "ok <未处理消息数>"; 本服没有队列, 固定 0。
	writeText(w, "ok 0")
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
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" || id == "0" {
		writeText(w, "fail")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil || len(raw) > maxBody || len(strings.TrimSpace(string(raw))) == 0 {
		writeText(w, "fail")
		return
	}
	var body any
	if err := json.Unmarshal(raw, &body); err != nil || body == nil {
		writeText(w, "fail")
		return
	}
	// 没有消息队列; 按官方 progress() 的成功分支应答, 不执行额外副作用。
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
