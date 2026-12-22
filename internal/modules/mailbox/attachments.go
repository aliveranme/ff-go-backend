package mailbox

import "fmt"

// 附件状态（客户端 MailBoxConstants）。
const (
	// ItemUnget 表示附件未领取。
	ItemUnget = 0
	// ItemIsGet 表示附件已领取。
	ItemIsGet = 1
	// ItemExceed 是客户端的上限占位，服务端不会写。
	ItemExceed = 2
)

// 邮件状态（客户端 MailBoxConstants）。
const (
	// NotAward 表示没有附件可领（纯文本邮件，或附件已领空）。
	NotAward = 0
	// UngetAward 表示还有附件未领取。
	UngetAward = 1
	// GetAward 表示附件已全部领取。
	GetAward = 2
)

// 阅读状态。
const (
	// Unread 表示未读。
	Unread = 0
	// IsRead 表示已读。
	IsRead = 1
)

// 附件类别键，顺序与 Python `_reward_lists` 一致。
const (
	kindLocItems      = "loc_items"
	kindNetItems      = "net_items"
	kindLocAttrs      = "loc_attrs"
	kindNetAttrs      = "net_attrs"
	kindNewCurrencies = "new_currencys"
	kindTitleItems    = "title_items"
)

// Attachment 是邮件里的一条附件，字段与客户端契约一致。
//
// OnlyID 与 Name 允许预先给定（Python 的 `src.get('onlyId')` / `src.get('name')`），
// 为空时按类别自动生成。
type Attachment struct {
	ID     string `json:"id"`
	Num    int64  `json:"num"`
	State  int    `json:"state"`
	OnlyID string `json:"onlyId,omitempty"`
	Name   string `json:"name,omitempty"`
}

// Attachments 是一封邮件的六类附件，与 Python 落盘的键一一对应。
type Attachments struct {
	LocItems      []Attachment `json:"loc_items,omitempty"`
	NetItems      []Attachment `json:"net_items,omitempty"`
	LocAttrs      []Attachment `json:"loc_attrs,omitempty"`
	NetAttrs      []Attachment `json:"net_attrs,omitempty"`
	NewCurrencies []Attachment `json:"new_currencys,omitempty"`
	TitleItems    []Attachment `json:"title_items,omitempty"`
}

// Rewards 是 `get_email_reward` / `get_email_rewards_list` / `get_all_email_rewards`
// 返回的六个数组。切片永远非 nil，空数组要序列化成 `[]` 而不是 `null`。
type Rewards struct {
	LocItems      []RewardItem `json:"loc_items"`
	NetItems      []RewardItem `json:"net_items"`
	LocAttrs      []RewardItem `json:"loc_attrs"`
	NetAttrs      []RewardItem `json:"net_attrs"`
	NewCurrencies []RewardItem `json:"new_currencys"`
	TitleItems    []RewardItem `json:"title_items"`
}

// RewardItem 是下发到客户端的一条附件。
type RewardItem struct {
	ID     string `json:"id"`
	Num    int64  `json:"num"`
	State  int    `json:"state"`
	OnlyID string `json:"onlyId"`
	Name   string `json:"name,omitempty"`
}

type attachmentList struct {
	kind  string
	items []Attachment
}

// lists 按客户端契约顺序返回六类附件。
func (a Attachments) lists() []attachmentList {
	return []attachmentList{
		{kind: kindLocItems, items: a.LocItems},
		{kind: kindNetItems, items: a.NetItems},
		{kind: kindLocAttrs, items: a.LocAttrs},
		{kind: kindNetAttrs, items: a.NetAttrs},
		{kind: kindNewCurrencies, items: a.NewCurrencies},
		{kind: kindTitleItems, items: a.TitleItems},
	}
}

// HasAny 报告邮件是否带附件。
func (a Attachments) HasAny() bool {
	for _, list := range a.lists() {
		if len(list.items) > 0 {
			return true
		}
	}
	return false
}

// Unclaimed 报告是否还有未领取的附件。
func (a Attachments) Unclaimed() bool {
	for _, list := range a.lists() {
		for _, item := range list.items {
			if item.State != ItemIsGet {
				return true
			}
		}
	}
	return false
}

// Claimed 返回一份把所有附件标成已领取的副本（不改原值）。
func (a Attachments) Claimed() Attachments {
	out := a.copy()
	for _, list := range out.lists() {
		for index := range list.items {
			list.items[index].State = ItemIsGet
		}
	}
	return out
}

// Normalized 生成 `get_email_info` / `read_email` 用的附件（onlyId 带数量，与 Python 一致）。
func (a Attachments) Normalized(mailID int64) Rewards {
	return a.toRewards(mailID, true)
}

// ClaimRewards 生成领奖应答里的附件（onlyId 不带数量，与 Python 一致）。
func (a Attachments) ClaimRewards(mailID int64) Rewards {
	return a.toRewards(mailID, false)
}

func (a Attachments) toRewards(mailID int64, seedStyle bool) Rewards {
	out := EmptyRewards()
	targets := map[string]*[]RewardItem{
		kindLocItems:      &out.LocItems,
		kindNetItems:      &out.NetItems,
		kindLocAttrs:      &out.LocAttrs,
		kindNetAttrs:      &out.NetAttrs,
		kindNewCurrencies: &out.NewCurrencies,
		kindTitleItems:    &out.TitleItems,
	}
	for _, list := range a.lists() {
		target := targets[list.kind]
		for index, item := range list.items {
			itemID := item.ID
			if itemID == "" {
				continue
			}
			num := numOrOne(item.Num)
			onlyID := item.OnlyID
			if onlyID == "" {
				if seedStyle {
					onlyID = fmt.Sprintf("%s_%d_%d_%d", list.kind, mailID, index, num)
				} else {
					onlyID = fmt.Sprintf("%s_%d_%d", list.kind, mailID, index)
				}
			}
			reward := RewardItem{ID: itemID, Num: num, State: item.State, OnlyID: onlyID}
			if item.Name != "" {
				reward.Name = item.Name
			} else if list.kind == kindNetItems {
				// Python 只给 net_items 兜名字，客户端拿它拼领取提示。
				reward.Name = "道具" + itemID
			}
			*target = append(*target, reward)
		}
	}
	return out
}

// copy 深拷贝六类附件，避免调用方改到账里的数据。
func (a Attachments) copy() Attachments {
	out := Attachments{
		LocItems:      append([]Attachment(nil), a.LocItems...),
		NetItems:      append([]Attachment(nil), a.NetItems...),
		LocAttrs:      append([]Attachment(nil), a.LocAttrs...),
		NetAttrs:      append([]Attachment(nil), a.NetAttrs...),
		NewCurrencies: append([]Attachment(nil), a.NewCurrencies...),
		TitleItems:    append([]Attachment(nil), a.TitleItems...),
	}
	return out
}

// EmptyRewards 返回六个空数组。
func EmptyRewards() Rewards {
	return Rewards{
		LocItems:      []RewardItem{},
		NetItems:      []RewardItem{},
		LocAttrs:      []RewardItem{},
		NetAttrs:      []RewardItem{},
		NewCurrencies: []RewardItem{},
		TitleItems:    []RewardItem{},
	}
}

// MergeRewards 把 src 合并进 dst（保持邮件顺序）。
func MergeRewards(dst *Rewards, src Rewards) {
	dst.LocItems = append(dst.LocItems, src.LocItems...)
	dst.NetItems = append(dst.NetItems, src.NetItems...)
	dst.LocAttrs = append(dst.LocAttrs, src.LocAttrs...)
	dst.NetAttrs = append(dst.NetAttrs, src.NetAttrs...)
	dst.NewCurrencies = append(dst.NewCurrencies, src.NewCurrencies...)
	dst.TitleItems = append(dst.TitleItems, src.TitleItems...)
}

// Map 把六个数组展开成应答里的键值（键名与客户端一致）。
func (r Rewards) Map() map[string]any {
	return map[string]any{
		kindLocItems:      r.LocItems,
		kindNetItems:      r.NetItems,
		kindLocAttrs:      r.LocAttrs,
		kindNetAttrs:      r.NetAttrs,
		kindNewCurrencies: r.NewCurrencies,
		kindTitleItems:    r.TitleItems,
	}
}

func numOrOne(num int64) int64 {
	if num <= 0 {
		return 1
	}
	return num
}
