package archive

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/officialapi"
)

const defaultLogoutAccountURL = "http://fzjh.xiaohoutiaotiao.com/"

func (m *Module) handleArchiveList(w http.ResponseWriter, r *http.Request) {
	accountID := officialapi.AccountID(r)
	if !m.ensureAccount(w, r, accountID) {
		return
	}
	metas, single, err := m.service.Slots(r.Context(), accountID)
	if err != nil {
		m.log.Error("listing archive slots", "account", accountID, "err", err)
		m.fail(w, r, 3, "获取存档失败")
		return
	}
	if single {
		data := metas[0].Map()
		data["yuanbao"] = SlotPrice
		m.resp.Business(w, r, map[string]any{
			"errcode": 1,
			"data":    data,
			"rand_t":  officialapi.RandT(),
		})
		return
	}
	items := make([]map[string]any, 0, len(metas))
	for _, meta := range metas {
		items = append(items, meta.Map())
	}
	m.ok(w, r, items)
}

func (m *Module) handleSwitchArchive(w http.ResponseWriter, r *http.Request) {
	accountID := officialapi.AccountID(r)
	if !m.ensureAccount(w, r, accountID) {
		return
	}
	slot := 0
	if raw := strings.TrimSpace(r.PathValue("switchTo")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			slot = parsed
		}
	}
	if slot <= 0 {
		m.fail(w, r, 1, "切换存档 参数使用出错 switchArchive")
		return
	}
	result, err := m.service.Switch(r.Context(), accountID, slot)
	switch {
	case errors.Is(err, ErrInvalidSlot):
		m.fail(w, r, 1, "切换存档 参数使用出错 switchArchive")
		return
	case errors.Is(err, ErrSlotNotPurchased):
		m.fail(w, r, 1, "该存档位尚未购买")
		return
	case errors.Is(err, ErrDuplicateSlotRole):
		m.fail(w, r, 1, "存档位角色重复")
		return
	case errors.Is(err, ErrSlotRoleMismatch):
		m.fail(w, r, 1, "存档数据异常")
		return
	case errors.Is(err, ErrAccountNotFound):
		m.fail(w, r, 3, "账号数据异常")
		return
	case err != nil:
		m.log.Error("switching archive", "account", accountID, "slot", slot, "err", err)
		m.fail(w, r, 3, "切换存档失败")
		return
	}
	changed := 0
	if result.Changed {
		changed = 1
	}
	m.ok(w, r, map[string]any{
		"index":   result.Slot,
		"userid":  result.UserID,
		"changed": changed,
	})
}

func (m *Module) handleLogin(w http.ResponseWriter, r *http.Request) {
	if strings.TrimSpace(r.Header.Get("uuid")) == "" {
		m.fail(w, r, 551, "invalid uuid")
		return
	}
	accountID := officialapi.AccountID(r)
	if !m.ensureAccount(w, r, accountID) {
		return
	}
	result, err := m.service.Login(r.Context(), accountID, officialapi.UserID(r))
	if err != nil {
		var loginErr *LoginError
		if errors.As(err, &loginErr) {
			m.fail(w, r, loginErr.Code, loginErr.Message)
			return
		}
		m.log.Error("validating login", "account", accountID, "err", err)
		m.fail(w, r, 1, "网络出错")
		return
	}
	// 只回 data.role：客户端 StartGameLayer 的 account/role 是 elseif，
	// 且 account.guanqaLimit 会与本地 nil 比较导致界面卡死。
	m.ok(w, r, map[string]any{
		"role": map[string]any{
			"yueka":        result.YuekaExpire > time.Now().Unix(),
			"expired_time": result.YuekaExpire,
		},
	})
}

func (m *Module) handleLoginRewardInfo(w http.ResponseWriter, r *http.Request) {
	m.ok(w, r, map[string]any{
		"name": "周年庆登陆得奖励",
		"dsc":  "谨此献上一份薄礼，还望大侠笑纳。",
		"item": map[string]any{"exp": 10000, "gold": 888},
	})
}

func (m *Module) handlePartitionList(w http.ResponseWriter, r *http.Request) {
	accountID := officialapi.AccountID(r)
	if !m.ensureAccount(w, r, accountID) {
		return
	}
	partitions, err := m.store.Partitions(r.Context())
	if err != nil {
		m.log.Error("listing partitions", "err", err)
		m.fail(w, r, 3, "获取分区失败")
		return
	}
	account, err := m.store.AccountState(r.Context(), accountID)
	if err != nil {
		m.log.Error("reading account state", "account", accountID, "err", err)
		m.fail(w, r, 3, "获取分区失败")
		return
	}
	list := make([]map[string]any, 0, len(partitions))
	for _, p := range partitions {
		list = append(list, map[string]any{
			"id":                    p.ID,
			"partition_name":        p.Name,
			"partition_title":       p.Title,
			"partition_desc":        p.Description,
			"channel":               p.Channel,
			"platform":              p.Platform,
			"channel_num":           p.ChannelNum,
			"is_open":               p.IsOpen,
			"should_select_migrate": p.ShouldSelectMigrate,
		})
	}
	m.ok(w, r, map[string]any{
		"list": list,
		"user": map[string]any{
			"should_migrate":   false,
			"email":            account.Email,
			"active_partition": account.PartitionID,
		},
	})
}

func (m *Module) handleSwitchPartition(w http.ResponseWriter, r *http.Request) {
	accountID := officialapi.AccountID(r)
	if !m.ensureAccount(w, r, accountID) {
		return
	}
	raw := strings.TrimSpace(r.PathValue("id"))
	partitionID, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || partitionID <= 0 {
		m.fail(w, r, 1, "参数使用出错 switchPartition")
		return
	}
	partition, found, err := m.store.Partition(r.Context(), partitionID)
	if err != nil {
		m.log.Error("reading partition", "id", partitionID, "err", err)
		m.fail(w, r, 3, "切换分区失败")
		return
	}
	if !found {
		m.fail(w, r, 1, "分区不存在")
		return
	}
	if err := m.store.SetPartition(r.Context(), accountID, partitionID); err != nil {
		m.log.Error("switching partition", "account", accountID, "id", partitionID, "err", err)
		m.fail(w, r, 3, "切换分区失败")
		return
	}
	m.ok(w, r, map[string]any{
		"msg":            "已切换到服务器：" + partition.Title,
		"serverId":       partition.ID,
		"partition_name": partition.Name,
		"uuid":           accountID,
	})
}

func (m *Module) handlePartitionClear(w http.ResponseWriter, r *http.Request) {
	accountID := officialapi.AccountID(r)
	if !m.ensureAccount(w, r, accountID) {
		return
	}
	old, err := m.store.ClearPartition(r.Context(), accountID)
	if err != nil {
		m.log.Error("clearing partition", "account", accountID, "err", err)
		m.fail(w, r, 3, "清除分区失败")
		return
	}
	m.ok(w, r, map[string]any{"active_partition": 0, "cleared": old})
}

func (m *Module) handleLoginDevice(w http.ResponseWriter, r *http.Request) {
	accountID := officialapi.AccountID(r)
	if !m.ensureAccount(w, r, accountID) {
		return
	}
	params := m.params(r)
	sendType, key, code := deviceParams(params)
	if sendType == "" || key == "" {
		m.fail(w, r, 1, "请填写邮箱或手机号")
		return
	}
	if code == "" {
		m.fail(w, r, 1, "验证码不能为空")
		return
	}
	if err := m.store.ConsumeVerifyCode(r.Context(), key, code); err != nil {
		m.fail(w, r, 1, verifyCodeMessage(err))
		return
	}
	if err := m.store.LoginDevice(r.Context(), accountID, sendType, key); err != nil {
		m.log.Error("binding device", "account", accountID, "err", err)
		m.fail(w, r, 3, "登录设备失败")
		return
	}
	m.ok(w, r, map[string]any{
		"send_type": sendType,
		"is_logout": 0,
		"uuid":      accountID,
	})
}

func (m *Module) handleLogoutDevice(w http.ResponseWriter, r *http.Request) {
	accountID := officialapi.AccountID(r)
	if !m.ensureAccount(w, r, accountID) {
		return
	}
	params := m.params(r)
	sendType, key, code := deviceParams(params)
	if strings.TrimSpace(r.Header.Get("isBind")) == "0" ||
		(sendType == "" && key == "" && code == "") {
		if err := m.store.LogoutDevice(r.Context(), accountID, ""); err != nil {
			m.log.Error("logging out device", "account", accountID, "err", err)
			m.fail(w, r, 3, "登出设备失败")
			return
		}
		m.ok(w, r, map[string]any{"is_logout": 1, "send_type": sendType})
		return
	}
	if sendType == "" || key == "" {
		m.fail(w, r, 1, "请填写邮箱或手机号")
		return
	}
	if code == "" {
		m.fail(w, r, 1, "验证码不能为空")
		return
	}
	if err := m.store.ConsumeVerifyCode(r.Context(), key, code); err != nil {
		m.fail(w, r, 1, verifyCodeMessage(err))
		return
	}
	if err := m.store.LogoutDevice(r.Context(), accountID, key); err != nil {
		m.log.Error("unbinding device", "account", accountID, "err", err)
		m.fail(w, r, 3, "登出设备失败")
		return
	}
	m.ok(w, r, map[string]any{
		"is_logout": 1,
		"send_type": sendType,
		"uuid":      accountID,
	})
}

func (m *Module) handleLogoutAccountURL(w http.ResponseWriter, r *http.Request) {
	accountID := officialapi.AccountID(r)
	if !m.ensureAccount(w, r, accountID) {
		return
	}
	if m.localInfoURL != "" {
		m.ok(w, r, map[string]any{"url": m.localInfoURL})
		return
	}
	account, err := m.store.AccountState(r.Context(), accountID)
	if err != nil {
		m.log.Error("reading logout url", "account", accountID, "err", err)
		m.fail(w, r, 3, "获取注销网址失败")
		return
	}
	url := strings.TrimSpace(account.LogoutURL)
	if url == "" {
		url = defaultLogoutAccountURL
	}
	m.ok(w, r, map[string]any{"url": url})
}

func (m *Module) handleClearAPIData(w http.ResponseWriter, r *http.Request) {
	accountID := officialapi.AccountID(r)
	if !m.ensureAccount(w, r, accountID) {
		return
	}
	params := m.params(r)
	act := paramString(params, "act")
	records, counter, err := m.store.ClearBucket(r.Context(), accountID, act)
	if err != nil {
		m.log.Error("clearing api data", "account", accountID, "err", err)
		m.fail(w, r, 3, "清除记录失败")
		return
	}
	m.ok(w, r, map[string]any{"act": act, "cleared": records, "counter": counter})
}

func (m *Module) handleDelDataByType(w http.ResponseWriter, r *http.Request) {
	accountID := officialapi.AccountID(r)
	if !m.ensureAccount(w, r, accountID) {
		return
	}
	params := m.params(r)
	typ := paramString(params, "type")
	deleted, err := m.store.DeleteByType(r.Context(), accountID, typ)
	if err != nil {
		m.log.Error("deleting data by type", "account", accountID, "err", err)
		m.fail(w, r, 3, "清除统计数据失败")
		return
	}
	m.ok(w, r, map[string]any{"type": typ, "deleted": deleted, "counter": 0})
}

func (m *Module) handleDelAllData(w http.ResponseWriter, r *http.Request) {
	accountID := officialapi.AccountID(r)
	if !m.ensureAccount(w, r, accountID) {
		return
	}
	params := m.params(r)
	typ := paramString(params, "type")
	records, counter, err := m.store.DeleteBucket(r.Context(), accountID, typ)
	if err != nil {
		m.log.Error("deleting all data for type", "account", accountID, "err", err)
		m.fail(w, r, 3, "删除数据失败")
		return
	}
	m.ok(w, r, map[string]any{"type": typ, "deleted": records, "counter": counter})
}

func (m *Module) handleClearShopRecord(w http.ResponseWriter, r *http.Request) {
	accountID := officialapi.AccountID(r)
	if !m.ensureAccount(w, r, accountID) {
		return
	}
	params := m.params(r)
	shop := paramString(params, "shop_id")
	cleared, err := m.store.ClearShopRecords(r.Context(), accountID, shop)
	if err != nil {
		m.log.Error("clearing shop records", "account", accountID, "err", err)
		m.fail(w, r, 3, "清除兑换记录失败")
		return
	}
	m.ok(w, r, map[string]any{"shop_id": shop, "cleared": cleared})
}

func (m *Module) handleCountSingleRecord(w http.ResponseWriter, r *http.Request) {
	accountID := officialapi.AccountID(r)
	if !m.ensureAccount(w, r, accountID) {
		return
	}
	typeParam := strings.TrimSpace(r.PathValue("type"))
	record, err := m.recordPayload(r, typeParam)
	if err != nil {
		m.fail(w, r, 1, "参数不能为空")
		return
	}
	items := normalizeRecords(record)
	if len(items) == 0 {
		m.fail(w, r, 1, "参数不能为空")
		return
	}

	now := time.Now().Unix()
	records := make([]NewRecord, 0, len(items))
	acts := make(map[string]struct{}, len(items))
	for _, item := range items {
		bucket := typeParam
		if obj, ok := item.(map[string]any); ok {
			if act := firstNonEmpty(
				paramString(obj, "act"),
				paramString(obj, "type"),
				paramString(obj, "key"),
			); act != "" {
				bucket = act
			}
			if _, ok := obj["t"]; !ok {
				obj["t"] = now
			}
		}
		if bucket == "" {
			bucket = "single"
		}
		payload, err := json.Marshal(item)
		if err != nil {
			m.log.Error("encoding record", "err", err)
			m.fail(w, r, 3, "记录数据异常")
			return
		}
		records = append(records, NewRecord{Bucket: bucket, Payload: string(payload)})
		acts[bucket] = struct{}{}
	}

	totals, err := m.store.AddRecords(r.Context(), accountID, records)
	if err != nil {
		m.log.Error("adding records", "account", accountID, "err", err)
		m.fail(w, r, 3, "记录数据异常")
		return
	}
	actList := make([]string, 0, len(acts))
	for act := range acts {
		actList = append(actList, act)
	}
	sort.Strings(actList)
	m.ok(w, r, map[string]any{
		"count": len(records),
		"acts":  actList,
		"total": totals,
	})
}

func (m *Module) handleUpDayGameTime(w http.ResponseWriter, r *http.Request) {
	accountID := officialapi.AccountID(r)
	if !m.ensureAccount(w, r, accountID) {
		return
	}
	params := m.params(r)
	report, ok := paramInt64(params, "time")
	if !ok || report < 0 {
		m.fail(w, r, 1, "参数使用出错 upDayGameTime")
		return
	}
	day := time.Now().Format("20060102")
	gameTime, err := m.store.AddGameTime(r.Context(), accountID, day, report)
	if err != nil {
		m.log.Error("recording game time", "account", accountID, "err", err)
		m.fail(w, r, 3, "记录游戏时长失败")
		return
	}
	m.ok(w, r, map[string]any{
		"time":   gameTime.TotalSeconds,
		"day":    gameTime.Day,
		"report": gameTime.LastReport,
		"count":  gameTime.Reports,
	})
}

func (m *Module) handleSetProductMark(w http.ResponseWriter, r *http.Request) {
	accountID := officialapi.AccountID(r)
	if !m.ensureAccount(w, r, accountID) {
		return
	}
	params := m.params(r)
	activityID := paramString(params, "activity_id")
	key := paramString(params, "key")
	if activityID == "" && key == "" {
		m.fail(w, r, 1, "参数使用出错")
		return
	}
	if err := m.store.SetProductMark(r.Context(), accountID, activityID, key); err != nil {
		m.log.Error("setting product mark", "account", accountID, "err", err)
		m.fail(w, r, 3, "记录活动标记失败")
		return
	}
	m.ok(w, r, map[string]any{"activity_id": activityID, "key": key, "marked": 1})
}

func (m *Module) ensureAccount(w http.ResponseWriter, r *http.Request, accountID string) bool {
	ctx := r.Context()
	if err := m.accounts.EnsureAccount(ctx, accountID, r.Header.Get("channel")); err != nil {
		m.log.Error("ensuring account", "account", accountID, "err", err)
		m.fail(w, r, 3, "账号数据异常")
		return false
	}
	if err := m.store.EnsureAccount(ctx, accountID); err != nil {
		m.log.Error("ensuring archive account", "account", accountID, "err", err)
		m.fail(w, r, 3, "账号数据异常")
		return false
	}
	if err := m.store.SeedSlot(ctx, accountID); err != nil {
		m.log.Error("seeding archive slot", "account", accountID, "err", err)
		m.fail(w, r, 3, "账号数据异常")
		return false
	}
	return true
}

func (m *Module) ok(w http.ResponseWriter, r *http.Request, data any) {
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"data":    data,
		"rand_t":  officialapi.RandT(),
	})
}

func (m *Module) fail(w http.ResponseWriter, r *http.Request, code int, message string) {
	m.resp.Error(w, r, code, message)
}

func (m *Module) params(r *http.Request) map[string]any {
	plain, err := m.resp.Decode(r)
	if err != nil || len(plain) == 0 {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(plain, &out); err != nil {
		return nil
	}
	return out
}

func (m *Module) recordPayload(r *http.Request, typeParam string) (any, error) {
	plain, err := m.resp.Decode(r)
	if err == nil && len(plain) > 0 {
		var value any
		if json.Unmarshal(plain, &value) == nil {
			if obj, ok := value.(map[string]any); ok {
				if inner, ok := obj["_value"]; ok {
					return inner, nil
				}
			}
			return value, nil
		}
	}
	if typeParam != "" {
		return map[string]any{"act": typeParam, "t": time.Now().Unix()}, nil
	}
	return nil, errors.New("archive: empty record body")
}

func normalizeRecords(value any) []any {
	switch record := value.(type) {
	case []any:
		return record
	case map[string]any:
		return []any{record}
	default:
		if value == nil {
			return nil
		}
		return []any{value}
	}
}

func deviceParams(params map[string]any) (sendType, key, code string) {
	sendType = paramString(params, "send_type")
	if sendType != "" {
		key = paramString(params, sendType)
	}
	if key == "" {
		key = firstNonEmpty(
			paramString(params, "email"),
			paramString(params, "phone"),
			paramString(params, "send_key"),
		)
	}
	code = firstNonEmpty(
		paramString(params, "verify_code"),
		paramString(params, "code"),
	)
	return sendType, key, code
}

func verifyCodeMessage(err error) string {
	switch {
	case errors.Is(err, ErrVerifyCodeMissing):
		return "请先获取验证码"
	case errors.Is(err, ErrVerifyCodeExpired):
		return "验证码已过期"
	case errors.Is(err, ErrVerifyCodeMismatch):
		return "验证码错误"
	default:
		return "验证码错误"
	}
}

func paramString(params map[string]any, key string) string {
	if params == nil {
		return ""
	}
	value, ok := params[key]
	if !ok || value == nil {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case json.Number:
		return typed.String()
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return strings.TrimSpace(fmt.Sprint(typed))
	}
}

func paramInt64(params map[string]any, key string) (int64, bool) {
	if params == nil {
		return 0, false
	}
	value, ok := params[key]
	if !ok || value == nil {
		return 0, false
	}
	switch typed := value.(type) {
	case float64:
		return int64(typed), true
	case json.Number:
		parsed, err := typed.Int64()
		return parsed, err == nil
	case string:
		raw := strings.TrimSpace(typed)
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil {
			return parsed, true
		}
		parsed, err := strconv.ParseFloat(raw, 64)
		return int64(parsed), err == nil
	default:
		return 0, false
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
