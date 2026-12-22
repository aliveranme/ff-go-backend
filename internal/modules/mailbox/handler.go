package mailbox

import (
	"errors"
	"net/http"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
)

// mailFailure 是官方 errcode 2 的两种文案（不同端点措辞不同，按 Python 原样保留）。
type mailFailure struct {
	notFound string
	expired  string
}

func (m *Module) handleGetEmailInfo(w http.ResponseWriter, r *http.Request) {
	result, err := m.service.List(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	if err != nil {
		m.fail(w, r, err, mailFailure{})
		return
	}
	m.ok(w, r, map[string]any{
		"emailList":   result.Mails,
		"emailMaxNum": result.Max,
	})
}

func (m *Module) handleReadEmail(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err, mailFailure{})
		return
	}
	view, err := m.service.Read(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), mailIDFromBody(body))
	if err != nil {
		m.fail(w, r, err, mailFailure{
			notFound: "这封邮件已经不在邮驿里了",
			expired:  "此邮件已过期，无法打开",
		})
		return
	}
	m.ok(w, r, view)
}

func (m *Module) handleGetEmailReward(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err, mailFailure{})
		return
	}
	result, err := m.service.Claim(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), mailIDFromBody(body))
	if err != nil {
		m.fail(w, r, err, mailFailure{
			notFound: "此邮件已过期，无法领取",
			expired:  "此邮件已过期，无法领取",
		})
		return
	}
	data := result.Rewards.Map()
	data["msg"] = result.Msg
	data["expired_time"] = result.ExpiredTime
	data["is_get"] = result.IsGet
	data["currencyVersion"] = result.CurrencyVersion
	m.ok(w, r, data)
}

func (m *Module) handleGetEmailRewardsList(w http.ResponseWriter, r *http.Request) {
	rewards, err := m.service.RewardsList(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	if err != nil {
		m.fail(w, r, err, mailFailure{})
		return
	}
	m.ok(w, r, rewards.Map())
}

func (m *Module) handleDeleteEmail(w http.ResponseWriter, r *http.Request) {
	err := m.service.Delete(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), mailIDFromRequest(r))
	if err != nil {
		m.fail(w, r, err, mailFailure{
			notFound: "这封邮件已经不在邮驿里了",
			expired:  "此邮件已过期，无法删除",
		})
		return
	}
	m.ok(w, r, map[string]any{})
}

func (m *Module) handleDeleteProcessedEmails(w http.ResponseWriter, r *http.Request) {
	deleted, err := m.service.DeleteProcessed(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	if err != nil {
		m.fail(w, r, err, mailFailure{})
		return
	}
	if deleted == nil {
		deleted = []int64{}
	}
	m.ok(w, r, map[string]any{"delete_ids": deleted})
}

func (m *Module) handleGetAllEmailRewards(w http.ResponseWriter, r *http.Request) {
	// 官方正文带 retrievables/dataVer/familyId/currencyVersion；Python 不校验它们，
	// 这里只解密以确认协议可用，不据此发放。
	if _, err := m.decodeBody(r); err != nil {
		m.fail(w, r, err, mailFailure{})
		return
	}
	result, err := m.service.ClaimAll(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	if err != nil {
		m.fail(w, r, err, mailFailure{})
		return
	}
	data := result.Rewards.Map()
	data["msg"] = result.Msg
	data["is_getList"] = result.IsGetList
	data["expired_ids"] = result.ExpiredIDs
	data["currencyVersion"] = result.CurrencyVersion
	m.ok(w, r, data)
}

func (m *Module) ok(w http.ResponseWriter, r *http.Request, data any) {
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"data":    data,
		"rand_t":  officialapi.RandT(),
	})
}

// fail 把领域错误映射成官方 errcode：
//   - 邮件不存在/已过期 → 2（客户端按“提示 + 刷新列表”处理）；
//   - 附件发放失败、角色档缺失、币种未登记 → 1（业务失败，可重试）；
//   - 其它（含解密失败）→ 3，内部细节只进日志。
func (m *Module) fail(w http.ResponseWriter, r *http.Request, err error, messages mailFailure) {
	switch {
	case errors.Is(err, ErrMailNotFound):
		m.resp.Error(w, r, 2, messageOr(messages.notFound, "邮件不存在"))
	case errors.Is(err, ErrMailExpired):
		m.resp.Error(w, r, 2, messageOr(messages.expired, "邮件已过期"))
	case errors.Is(err, ErrGrant):
		m.resp.Error(w, r, 1, "附件发放失败")
	case errors.Is(err, roledata.ErrNotFound):
		m.resp.Error(w, r, 1, "角色存档不存在")
	case errors.Is(err, wallet.ErrUnknownCurrency):
		m.resp.Error(w, r, 1, "货币未注册或写入失败")
	case errors.Is(err, ErrStateMissing):
		m.resp.Error(w, r, 1, "邮箱账未初始化")
	case errors.Is(err, ErrInvalidRequest):
		m.resp.Error(w, r, 1, "参数错误")
	default:
		m.log.Error("mailbox request failed", "path", r.URL.Path, "err", err)
		m.resp.Error(w, r, 3, "服务器内部错误")
	}
}

func messageOr(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
