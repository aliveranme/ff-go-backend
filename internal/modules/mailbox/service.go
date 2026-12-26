package mailbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

const (
	// EmailMaxNum 是客户端邮箱容量（Python EMAIL_MAX_NUM）。
	EmailMaxNum = 50

	// seedExpireDays 是种子/系统邮件的有效期（Python expired_days 缺省 30）。
	seedExpireDays int64 = 30

	// claimsKey 是角色档里的领取幂等记录（mailID → unix 秒）。
	// 与 economy 的 _economyGrants 同性质：服务端账，客户端不读。
	claimsKey = "_mailboxClaims"

	// claimRetentionSeconds 是领取记录的保留时长，超过就不再防止重放。
	claimRetentionSeconds int64 = 30 * 24 * 60 * 60
)

// Mail 是账里的一封邮件。
type Mail struct {
	ID          int64
	Title       string
	Contents    string
	IsRead      int
	IsGet       int
	ExpireAt    int64
	Attachments Attachments
}

// MailView 是 `get_email_info` / `read_email` 的邮件对象（Python `_norm_mail`）。
type MailView struct {
	ID            int64        `json:"id"`
	Title         string       `json:"title"`
	Contents      string       `json:"contents"`
	IsRead        int          `json:"is_read"`
	IsGet         int          `json:"is_get"`
	ExpireAt      int64        `json:"expire_at"`
	ExpiredTime   int64        `json:"expired_time"`
	LocItems      []RewardItem `json:"loc_items"`
	NetItems      []RewardItem `json:"net_items"`
	LocAttrs      []RewardItem `json:"loc_attrs"`
	NetAttrs      []RewardItem `json:"net_attrs"`
	NewCurrencies []RewardItem `json:"new_currencys"`
	TitleItems    []RewardItem `json:"title_items"`
}

// ListResult 是 `get_email_info` 的结果。
type ListResult struct {
	Mails []MailView
	Max   int
}

// ClaimResult 是单封领奖的结果。
type ClaimResult struct {
	Rewards
	Msg             string
	ExpiredTime     int64
	IsGet           int
	CurrencyVersion int64
}

// ClaimedMail 是 `get_all_email_rewards` 的 is_getList 元素。
type ClaimedMail struct {
	ID          int64 `json:"id"`
	ExpiredTime int64 `json:"expired_time"`
}

// ClaimAllResult 是一键全领的结果。
type ClaimAllResult struct {
	Rewards
	Msg             string
	IsGetList       []ClaimedMail
	ExpiredIDs      []int64
	CurrencyVersion int64
}

// SystemItem 是系统投递的一条附件；Currency 为 true 时进 new_currencys。
//
// Python 用 store.CURRENCIES 内容表自动分流；服务端仓库没有这张表，
// 所以由调用方显式声明类别（宁可多写一个字段，也不猜错账）。
type SystemItem struct {
	ID       string
	Num      int64
	Currency bool
}

// Service 是邮箱领域入口：邮件账在 mailbox_* 表，附件发放走 roledata/wallet。
type Service struct {
	store  *Store
	roles  *roledata.Service
	ledger *wallet.Ledger
	log    *slog.Logger
	now    func() time.Time
}

// NewService 构造邮箱服务；store 与 roles 必须非空，ledger 只在附件含元宝时用到。
func NewService(store *Store, roles *roledata.Service, ledger *wallet.Ledger, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		store:  store,
		roles:  roles,
		ledger: ledger,
		log:    log,
		now:    func() time.Time { return time.Now().In(cstZone) },
	}
}

// List 实现 get_email_info：规范化邮件并清理过期邮件。
//
// Python 在列表接口里还会补发 SYSTEM_MAILS（名士开通赠礼）；那一步依赖
// shop_store 的月卡有效期，尚未移植，见包文档。
func (s *Service) List(ctx context.Context, accountID string, userID int64) (ListResult, error) {
	now := s.now().Unix()
	if _, err := s.store.EnsureState(ctx, accountID, userID, now); err != nil {
		return ListResult{}, err
	}
	if err := s.ensurePrivilegeGift(ctx, accountID, userID, now); err != nil {
		s.log.Warn("mailbox privilege gift deferred", "account", accountID, "userid", userID, "err", err)
	}
	if err := s.retryPendingNotices(ctx, accountID, userID, now); err != nil {
		s.log.Warn("mailbox notice delivery deferred", "account", accountID, "userid", userID, "err", err)
	}
	mails, err := s.store.Mails(ctx, accountID, userID)
	if err != nil {
		return ListResult{}, err
	}

	alive := make([]MailView, 0, len(mails))
	expired := 0
	for _, mail := range mails {
		view := newMailView(mail, now)
		if view.ExpiredTime <= 0 {
			expired++
			continue
		}
		alive = append(alive, view)
	}
	if expired > 0 {
		// 与 Python 一样：列表接口顺手删掉过期邮件。
		if _, err := s.store.PruneExpired(ctx, accountID, userID, now); err != nil {
			return ListResult{}, err
		}
		s.log.Debug("mailbox pruned expired mails", "account", accountID, "userid", userID, "count", expired)
	}
	return ListResult{Mails: alive, Max: EmailMaxNum}, nil
}

// ensurePrivilegeGift 给有效江湖名士一次性投递官方“江湖名士赠礼”：
// 两枚福源丹通过江湖邮驿附件发放（官方 Common\Yueka::add 的邮件内容）。
func (s *Service) ensurePrivilegeGift(ctx context.Context, accountID string, userID int64, now int64) error {
	if s.roles == nil {
		return nil
	}
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil
	}
	shop, _ := role.Doc["_shop"].(map[string]any)
	privilege, _ := shop["privilege"].(map[string]any)
	expiry := numericValue(privilege["yueka_expired_time"])
	if expiry <= now {
		return nil
	}
	mail := Mail{
		Title:    "江湖名士赠礼",
		Contents: "      感谢你购买尊贵的江湖名士权益，这是权益里包含的两枚福源丹，福源丹使用后可以影响挂机收益和部分江湖探索内容，请尽快领取使用，感谢你的购买。",
		IsRead:   Unread,
		IsGet:    UngetAward,
		ExpireAt: now + 30*daySeconds,
		Attachments: Attachments{
			LocItems: []Attachment{{ID: "fuyuandan", Num: 2, State: ItemUnget}},
			// title_receive_once_prize.jingli_max=100：最大精力 +100 随开通赠礼
			// 入账（LocAttrs 领取时写角色档 jingMax，G3-64）。
			LocAttrs: []Attachment{{ID: "jingMax", Num: 100, State: ItemUnget}},
		},
	}
	_, delivered, err := s.store.DeliverOnce(ctx, accountID, userID, "jhms_once_prize", mail, now)
	if err != nil {
		return err
	}
	if delivered {
		s.log.Info("mailbox delivered privilege gift", "account", accountID, "userid", userID)
	}
	return nil
}

func numericValue(value any) int64 {
	switch v := value.(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case float64:
		return int64(v)
	case json.Number:
		n, _ := v.Int64()
		return n
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		return n
	}
	return 0
}

// Read 实现 read_email：校验存在与有效期，落已读，返回规范化邮件。
func (s *Service) Read(ctx context.Context, accountID string, userID int64, mailID int64) (MailView, error) {
	now := s.now().Unix()
	if _, err := s.store.EnsureState(ctx, accountID, userID, now); err != nil {
		return MailView{}, err
	}
	mail, err := s.store.Mail(ctx, accountID, userID, mailID)
	if err != nil {
		return MailView{}, notFoundOr(err)
	}
	if mail.ExpireAt <= now {
		return MailView{}, fmt.Errorf("mailbox: reading mail %d: %w", mailID, ErrMailExpired)
	}
	if mail.IsRead != IsRead {
		if err := s.store.SetRead(ctx, accountID, userID, mailID); err != nil {
			return MailView{}, err
		}
		mail.IsRead = IsRead
	}
	return newMailView(mail, now), nil
}

// Delete 实现 delete_email：删除单封邮件。
func (s *Service) Delete(ctx context.Context, accountID string, userID int64, mailID int64) error {
	now := s.now().Unix()
	if _, err := s.store.EnsureState(ctx, accountID, userID, now); err != nil {
		return err
	}
	mail, err := s.store.Mail(ctx, accountID, userID, mailID)
	if err != nil {
		return notFoundOr(err)
	}
	if mail.ExpireAt <= now {
		return fmt.Errorf("mailbox: deleting mail %d: %w", mailID, ErrMailExpired)
	}
	return s.store.DeleteMail(ctx, accountID, userID, mailID)
}

// DeleteProcessed 实现 delete_processed_emails，返回被删的邮件 id（按列表顺序）。
func (s *Service) DeleteProcessed(ctx context.Context, accountID string, userID int64) ([]int64, error) {
	now := s.now().Unix()
	if _, err := s.store.EnsureState(ctx, accountID, userID, now); err != nil {
		return nil, err
	}
	mails, err := s.store.Mails(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	gone := make([]int64, 0, len(mails))
	for _, mail := range mails {
		if processed(mail) {
			gone = append(gone, mail.ID)
		}
	}
	if len(gone) == 0 {
		return gone, nil
	}
	if _, err := s.store.DeleteMails(ctx, accountID, userID, gone); err != nil {
		return nil, err
	}
	return gone, nil
}

// RewardsList 实现 get_email_rewards_list：合并所有未领取完邮件的附件。
func (s *Service) RewardsList(ctx context.Context, accountID string, userID int64) (Rewards, error) {
	now := s.now().Unix()
	if _, err := s.store.EnsureState(ctx, accountID, userID, now); err != nil {
		return Rewards{}, err
	}
	mails, err := s.store.Mails(ctx, accountID, userID)
	if err != nil {
		return Rewards{}, err
	}
	return allRewards(mails), nil
}

// Claim 实现 get_email_reward：发放附件、标记已领取。
//
// 重复领取不会重复发放：邮件一旦标成已领取就只回空附件（Python 契约，
// 也避免客户端 `receiveReward` 重放又把物品入一次包）；万一「已发放、未标记」
// 落库失败，角色档里的 _mailboxClaims 会挡住第二次发放。
func (s *Service) Claim(ctx context.Context, accountID string, userID int64, mailID int64) (ClaimResult, error) {
	now := s.now().Unix()
	if _, err := s.store.EnsureState(ctx, accountID, userID, now); err != nil {
		return ClaimResult{}, err
	}
	mail, err := s.store.Mail(ctx, accountID, userID, mailID)
	if err != nil {
		return ClaimResult{}, notFoundOr(err)
	}
	if mail.ExpireAt <= now {
		return ClaimResult{}, fmt.Errorf("mailbox: claiming mail %d: %w", mailID, ErrMailExpired)
	}

	if mail.IsGet != UngetAward {
		// 已领取（含纯文本邮件）：只 bump 货币版本，回空附件（Python 行为）。
		version, err := s.store.MarkClaimed(ctx, accountID, userID, nil, now)
		if err != nil {
			return ClaimResult{}, err
		}
		return ClaimResult{
			Rewards:         EmptyRewards(),
			Msg:             claimedMessage(mail.Title),
			ExpiredTime:     remainingSeconds(mail.ExpireAt, now),
			IsGet:           mail.IsGet,
			CurrencyVersion: version,
		}, nil
	}
	if !mail.Attachments.HasAny() {
		// 状态写着“可领”但附件是空的：标成已领取，不谎称发过东西。
		version, err := s.store.MarkClaimed(ctx, accountID, userID, []Mail{mail}, now)
		if err != nil {
			return ClaimResult{}, err
		}
		return ClaimResult{
			Rewards:         EmptyRewards(),
			Msg:             claimedMessage(mail.Title),
			ExpiredTime:     remainingSeconds(mail.ExpireAt, now),
			IsGet:           GetAward,
			CurrencyVersion: version,
		}, nil
	}

	granted, version, err := s.grantMails(ctx, accountID, userID, now, []Mail{mail})
	if err != nil {
		return ClaimResult{}, err
	}
	result := ClaimResult{
		Rewards:         EmptyRewards(),
		Msg:             claimedMessage(mail.Title),
		ExpiredTime:     remainingSeconds(mail.ExpireAt, now),
		IsGet:           GetAward,
		CurrencyVersion: version,
	}
	if granted[mail.ID] {
		result.Rewards = mail.Attachments.ClaimRewards(mail.ID)
	}
	return result, nil
}

// ClaimAll 实现 get_all_email_rewards：把全部未领取完的邮件一次领完。
func (s *Service) ClaimAll(ctx context.Context, accountID string, userID int64) (ClaimAllResult, error) {
	now := s.now().Unix()
	if _, err := s.store.EnsureState(ctx, accountID, userID, now); err != nil {
		return ClaimAllResult{}, err
	}
	mails, err := s.store.Mails(ctx, accountID, userID)
	if err != nil {
		return ClaimAllResult{}, err
	}

	targets := make([]Mail, 0, len(mails))
	for _, mail := range mails {
		if mail.IsGet == UngetAward {
			targets = append(targets, mail)
		}
	}

	result := ClaimAllResult{
		Rewards:    EmptyRewards(),
		IsGetList:  []ClaimedMail{},
		ExpiredIDs: []int64{},
	}
	if len(targets) == 0 {
		version, err := s.store.MarkClaimed(ctx, accountID, userID, nil, now)
		if err != nil {
			return ClaimAllResult{}, err
		}
		result.CurrencyVersion = version
		return result, nil
	}

	granted, version, err := s.grantMails(ctx, accountID, userID, now, targets)
	if err != nil {
		return ClaimAllResult{}, err
	}
	result.CurrencyVersion = version
	for _, mail := range targets {
		if !granted[mail.ID] {
			continue
		}
		MergeRewards(&result.Rewards, mail.Attachments.ClaimRewards(mail.ID))
		result.IsGetList = append(result.IsGetList, ClaimedMail{
			ID:          mail.ID,
			ExpiredTime: remainingSeconds(mail.ExpireAt, now),
		})
	}
	if len(result.IsGetList) > 0 {
		result.Msg = "已领取全部邮件附件"
	}
	return result, nil
}

// Deliver 实现 Python 的 add_system_mail：给角色投递一封带附件的系统邮件。
//
// 供后续「背包满转邮箱」等模块使用；分类由调用方通过 SystemItem.Currency 声明。
func (s *Service) Deliver(ctx context.Context, accountID string, userID int64, title, contents string, items []SystemItem) (int64, error) {
	now := s.now().Unix()
	if _, err := s.store.EnsureState(ctx, accountID, userID, now); err != nil {
		return 0, err
	}

	mail := Mail{
		Title:    title,
		Contents: contents,
		IsRead:   Unread,
		IsGet:    UngetAward,
		ExpireAt: now + seedExpireDays*daySeconds,
	}
	var currencies []Attachment
	for _, item := range items {
		itemID := strings.TrimSpace(item.ID)
		if itemID == "" || item.Num <= 0 {
			continue
		}
		if item.Currency {
			currencies = append(currencies, Attachment{ID: itemID, Num: item.Num, State: ItemUnget})
			continue
		}
		mail.Attachments.LocItems = append(mail.Attachments.LocItems,
			Attachment{ID: itemID, Num: item.Num, State: ItemUnget})
	}
	mail.Attachments.NewCurrencies = currencies

	id, err := s.store.Deliver(ctx, accountID, userID, mail, now)
	if err != nil {
		return 0, err
	}
	s.log.Info("mailbox delivered system mail",
		"account", accountID, "userid", userID, "mail", id, "title", title)
	return id, nil
}

// grantMails 发放一批邮件的附件，并把它们在账里标成已领取。
//
// 顺序是刻意的：
//  1. 元宝先走钱包（幂等键按邮件固定，重放不会重复加钱）；
//  2. 物品/角色级货币/属性在同一个 roledata.Update 里原子写入，
//     同一 Update 里写 _mailboxClaims 领取记录 —— 发送与记录同一份存档，
//     所以「已发未标」的重试不会二次发放；
//  3. 最后才把邮件标成已领取、递增 currencyVersion。
//
// 任何一步失败都不标记已领取：客户端拿 errcode 可以安全重试。
func (s *Service) grantMails(ctx context.Context, accountID string, userID int64, now int64, mails []Mail) (map[int64]bool, int64, error) {
	balances, err := s.creditAccountCurrency(ctx, accountID, userID, mails)
	if err != nil {
		return nil, 0, err
	}

	granted := make(map[int64]bool, len(mails))
	err = s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		for _, mail := range mails {
			if hasClaim(role, mail.ID) {
				s.log.Debug("mailbox claim marker already present",
					"account", accountID, "userid", userID, "mail", mail.ID)
				continue
			}
			if err := grantAttachments(role, mail, balances[mail.ID]); err != nil {
				return fmt.Errorf("mailbox: granting mail %d: %w", mail.ID, err)
			}
			markClaim(role, mail.ID, now)
			granted[mail.ID] = true
		}
		return nil
	})
	if err != nil {
		return nil, 0, fmt.Errorf("mailbox: granting attachments for %q/%d: %w", accountID, userID, errors.Join(ErrGrant, err))
	}

	version, err := s.store.MarkClaimed(ctx, accountID, userID, mails, now)
	if err != nil {
		return nil, 0, err
	}
	return granted, version, nil
}

// creditAccountCurrency 把元宝附件（new_currencys 与 loc_attrs 里的同名项）
// 记进钱包，返回每个邮件对应的新余额。
func (s *Service) creditAccountCurrency(ctx context.Context, accountID string, userID int64, mails []Mail) (map[int64]int64, error) {
	balances := make(map[int64]int64, len(mails))
	for _, mail := range mails {
		total, err := yuanbaoTotal(mail)
		if err != nil {
			return nil, err
		}
		if total <= 0 {
			continue
		}
		if s.ledger == nil {
			return nil, fmt.Errorf("mailbox: no wallet ledger for yuanbao in mail %d: %w", mail.ID, ErrGrant)
		}
		result, err := s.ledger.Credit(ctx, wallet.Entry{
			IdempotencyKey: fmt.Sprintf("mailbox:%s:%d:%d:%s", accountID, userID, mail.ID, wallet.AccountCurrency),
			AccountID:      accountID,
			RoleID:         strconv.FormatInt(userID, 10),
			Currency:       wallet.AccountCurrency,
			Amount:         total,
			Reference:      "mailbox",
		})
		if err != nil {
			return nil, fmt.Errorf("mailbox: granting yuanbao for mail %d: %w", mail.ID, errors.Join(ErrGrant, err))
		}
		balances[mail.ID] = result.Balance
	}
	return balances, nil
}

// yuanbaoTotal 汇总一封邮件里所有未领取的元宝附件。
func yuanbaoTotal(mail Mail) (int64, error) {
	var total int64
	for _, list := range mail.Attachments.lists() {
		if list.kind != kindNewCurrencies && list.kind != kindLocAttrs {
			continue
		}
		for _, item := range list.items {
			if item.State == ItemIsGet || strings.TrimSpace(item.ID) != wallet.AccountCurrency {
				continue
			}
			if item.Num <= 0 {
				continue
			}
			sum, overflow := addInt64(total, item.Num)
			if overflow {
				return 0, fmt.Errorf("mailbox: yuanbao amount overflow for mail %d: %w", mail.ID, ErrGrant)
			}
			total = sum
		}
	}
	return total, nil
}

// grantAttachments 把一封邮件的附件写进角色档。
//
// 类别处理与 Python 的对应关系：
//   - new_currencys：服务端真发。元宝写钱包余额，其余写角色档顶层货币字段；
//   - loc_items / net_items：服务端物品账（角色档物品容器），itemId 原样使用
//     （没有内容表可做商品键归一，这是文档化的保守回退）；
//   - loc_attrs：角色档顶层属性字段（pot/exp/...），按整数加；
//   - net_attrs：网络属性由客户端落账，Python 同样不在服务端发；
//   - title_items：后端没有称号账本，Python 也只下发给客户端，由客户端落账。
func grantAttachments(role *roledata.Role, mail Mail, yuanbaoBalance int64) error {
	added := make(map[string]int64)
	before := make(map[string]int64)
	for _, list := range mail.Attachments.lists() {
		for _, item := range list.items {
			if item.State == ItemIsGet {
				continue
			}
			itemID := strings.TrimSpace(item.ID)
			if itemID == "" || item.Num <= 0 {
				continue
			}
			switch list.kind {
			case kindLocItems, kindNetItems:
				if _, ok := before[itemID]; !ok {
					before[itemID] = role.ItemCount(itemID)
				}
				role.AddItem(itemID, item.Num)
				added[itemID] += item.Num
			case kindLocAttrs, kindNewCurrencies:
				if itemID == wallet.AccountCurrency {
					if yuanbaoBalance > 0 {
						role.SetInt(wallet.AccountCurrency, yuanbaoBalance)
					}
					continue
				}
				if _, err := role.AddCurrency(itemID, item.Num, 0); err != nil {
					return fmt.Errorf("granting %s %q: %w", list.kind, itemID, err)
				}
			case kindNetAttrs, kindTitleItems:
				// 网络属性/称号由客户端落账（Python 同样不在服务端发）。
			}
		}
	}
	return verifyItemGrant(role, before, added)
}

// verifyItemGrant 确认物品真的进了角色档：roledata.AddItem 遇到不支持的物品容器
// 会静默不写，这里把它变成错误，避免「标了已领取但东西没到手」。
func verifyItemGrant(role *roledata.Role, before, added map[string]int64) error {
	for itemID, delta := range added {
		current := role.ItemCount(itemID)
		if current < before[itemID] {
			return fmt.Errorf("item %q count moved backwards (%d → %d): %w",
				itemID, before[itemID], current, roledata.ErrUnsupportedShape)
		}
		if current == math.MaxInt64 {
			continue
		}
		if gained := current - before[itemID]; gained < delta {
			return fmt.Errorf("item %q granted %d but role holds %d more: %w",
				itemID, delta, gained, roledata.ErrUnsupportedShape)
		}
	}
	return nil
}

// hasClaim 报告角色档里是否已有这封邮件的领取记录。
func hasClaim(role *roledata.Role, mailID int64) bool {
	claims, ok := role.Doc[claimsKey].(map[string]any)
	if !ok {
		return false
	}
	_, found := claims[strconv.FormatInt(mailID, 10)]
	return found
}

// markClaim 记录这封邮件已发放，并清掉过期的领取记录。
func markClaim(role *roledata.Role, mailID int64, now int64) {
	if role.Doc == nil {
		role.Doc = make(map[string]any)
	}
	claims, ok := role.Doc[claimsKey].(map[string]any)
	if !ok {
		claims = make(map[string]any)
	}
	cutoff := now - claimRetentionSeconds
	for key, value := range claims {
		stamp, ok := intValue(value)
		if !ok || stamp < cutoff {
			delete(claims, key)
		}
	}
	claims[strconv.FormatInt(mailID, 10)] = json.Number(strconv.FormatInt(now, 10))
	role.Doc[claimsKey] = claims
}

func newMailView(mail Mail, now int64) MailView {
	isGet := mail.IsGet
	rewards := mail.Attachments.Normalized(mail.ID)
	if isGet == UngetAward && !mail.Attachments.HasAny() {
		// 附件空了就别谎称可领（Python `_norm_mail`）。
		isGet = NotAward
	}
	return MailView{
		ID:            mail.ID,
		Title:         mail.Title,
		Contents:      mail.Contents,
		IsRead:        mail.IsRead,
		IsGet:         isGet,
		ExpireAt:      mail.ExpireAt,
		ExpiredTime:   remainingSeconds(mail.ExpireAt, now),
		LocItems:      rewards.LocItems,
		NetItems:      rewards.NetItems,
		LocAttrs:      rewards.LocAttrs,
		NetAttrs:      rewards.NetAttrs,
		NewCurrencies: rewards.NewCurrencies,
		TitleItems:    rewards.TitleItems,
	}
}

// processed 实现她面板上的规则：领取完的含附件邮件 / 已读的纯文本邮件可清。
func processed(mail Mail) bool {
	if mail.Attachments.HasAny() {
		return mail.IsGet == GetAward && !mail.Attachments.Unclaimed()
	}
	return mail.IsRead == IsRead
}

func allRewards(mails []Mail) Rewards {
	out := EmptyRewards()
	for _, mail := range mails {
		if mail.IsGet != UngetAward {
			continue
		}
		MergeRewards(&out, mail.Attachments.ClaimRewards(mail.ID))
	}
	return out
}

func claimedMessage(title string) string {
	return fmt.Sprintf("已领取《%s》的全部附件", title)
}

func remainingSeconds(expireAt, now int64) int64 {
	if expireAt <= now {
		return 0
	}
	return expireAt - now
}

// notFoundOr 把仓储层的 errNoMail 翻成领域错误。
func notFoundOr(err error) error {
	if errors.Is(err, errNoMail) {
		return fmt.Errorf("%w: %v", ErrMailNotFound, err)
	}
	return err
}

func (s *Service) ready() bool {
	return s != nil && s.store != nil && s.roles != nil
}

func addInt64(a, b int64) (int64, bool) {
	sum := a + b
	if (b > 0 && sum < a) || (b < 0 && sum > a) {
		return 0, true
	}
	return sum, false
}

// intValue 把角色档里的数字（json.Number/float64/字符串）转成整数。
func intValue(value any) (int64, bool) {
	switch typed := value.(type) {
	case json.Number:
		if n, err := typed.Int64(); err == nil {
			return n, true
		}
		asFloat, err := typed.Float64()
		if err != nil {
			return 0, false
		}
		return int64(asFloat), true
	case float64:
		return int64(typed), true
	case int64:
		return typed, true
	case int:
		return int64(typed), true
	case string:
		parsed, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		if err != nil {
			return 0, false
		}
		return parsed, true
	default:
		return 0, false
	}
}

// cstZone 统一使用官方 UTC+8 时区做日切（G7-512）。
var cstZone = time.FixedZone("CST", 8*3600)
