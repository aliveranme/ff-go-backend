package inheritskin

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

// washPayload 是 get_attribute_times / remove_attribute_point 的 data。
//
// 客户端读 num / remove / cooltime / point / yuanbao / count (官方 getAttrbute)。
type WashInfo struct {
	Num      int64
	Remove   int64
	Cooltime int64
	Point    string
	Yuanbao  int64
	Count    int64
}

// Payload 转成官方应答对象。
func (w WashInfo) Payload() map[string]any {
	return map[string]any{
		"num":      w.Num,
		"remove":   w.Remove,
		"cooltime": w.Cooltime,
		"point":    w.Point,
		"yuanbao":  w.Yuanbao,
		"count":    w.Count,
	}
}

// WashTimes 实现 get_attribute_times (官方 DailyNewActivityController::getAttrbute)。
func (s *Service) WashTimes(ctx context.Context, accountID string, userID int64) (WashInfo, error) {
	role, err := s.loadRole(ctx, accountID, userID)
	if err != nil {
		return WashInfo{}, err
	}
	st := loadState(role)
	now := s.unix()
	st.refreshWash(now, s.content.Wash)
	balance, err := s.yuanbao(ctx, accountID, userID)
	if err != nil {
		return WashInfo{}, err
	}
	return s.washInfo(st, balance), nil
}

// RemoveAttributePoint 实现 remove_attribute_point (官方 setAttrbute):
// 花 300 元宝洗一次点, 每次把冷却窗口再延长 12 小时。
func (s *Service) RemoveAttributePoint(ctx context.Context, accountID string, userID int64) (WashInfo, error) {
	var info WashInfo
	now := s.unix()
	price := s.content.Wash.Price

	err := s.updateRole(ctx, accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		st.refreshWash(now, s.content.Wash)

		balance, err := s.yuanbao(ctx, accountID, userID)
		if err != nil {
			return err
		}
		// 官方先判元宝再判次数: 余额不足时即使没有次数也回「元宝不足」。
		if balance < price {
			return fail("元宝不足")
		}
		if st.Wash.Remaining <= 0 {
			return fail("冷却时间未到")
		}

		key, keyErr := randomKey()
		if keyErr != nil {
			return keyErr
		}
		result, debitErr := s.ledger.Debit(ctx, wallet.Entry{
			IdempotencyKey: "inheritskin-wash-" + key,
			AccountID:      accountID,
			RoleID:         roleBucket(userID),
			Currency:       wallet.AccountCurrency,
			Amount:         price,
			Reference:      "inheritskin:remove_attribute_point",
		})
		if debitErr != nil {
			if errors.Is(debitErr, wallet.ErrInsufficientFunds) {
				return fail("元宝不足")
			}
			return fmt.Errorf("inheritskin: charging wash: %w", debitErr)
		}
		// 元宝真源是账本; 角色档保留镜像, 客户端读的是镜像。
		role.SetInt(wallet.AccountCurrency, result.Balance)

		// 官方 setAttrTimes: 新窗口 now+12h; 已有窗口在剩余 TTL 上再 +12h。
		ttl := st.washCooltime(now)
		st.Wash.ExpiresAt = now + ttl + s.content.Wash.CooldownSeconds
		st.Wash.Remaining--
		st.Wash.LastAt = now
		if err := saveState(role, st); err != nil {
			return err
		}
		info = s.washInfo(st, result.Balance)
		return nil
	})
	if err != nil {
		return WashInfo{}, err
	}
	return info, nil
}

// UploadWashRecord 实现 upload_wash_attribute_record: 收下并留档洗点/洗髓账。
func (s *Service) UploadWashRecord(ctx context.Context, accountID string, userID int64, record map[string]any) (int64, error) {
	if record == nil {
		return 0, fail("参数有误！")
	}
	raw, err := json.Marshal(record)
	if err != nil {
		return 0, fail("参数有误！")
	}
	total, err := s.store.addWashRecord(ctx, accountID, userID, raw, nowMillis(s.now()))
	if err != nil {
		return 0, err
	}
	s.log.Debug("inheritskin: wash record stored", "account", accountID, "userid", userID, "total", total)
	return total, nil
}

// washInfo 组装官方应答。
func (s *Service) washInfo(st roleState, balance int64) WashInfo {
	return WashInfo{
		Num:      st.Wash.Remaining,
		Remove:   s.content.Wash.Price,
		Cooltime: st.washCooltime(s.unix()),
		Point:    s.content.Wash.Currency,
		Yuanbao:  balance,
		Count:    s.content.Wash.Count,
	}
}

// yuanbao 读账号钱包的元宝余额 (元宝真源是账本)。
func (s *Service) yuanbao(ctx context.Context, accountID string, userID int64) (int64, error) {
	balance, err := s.ledger.Balance(ctx, accountID, roleBucket(userID), wallet.AccountCurrency)
	if err != nil {
		return 0, fmt.Errorf("inheritskin: reading yuanbao balance: %w", err)
	}
	return balance, nil
}

// roleBucket 是钱包的角色分桶键 (与其它模块一致: userid 的十进制串)。
func roleBucket(userID int64) string {
	return fmt.Sprintf("%d", userID)
}

// randomKey 生成一次性的幂等键。
func randomKey() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("inheritskin: generating idempotency key: %w", err)
	}
	return hex.EncodeToString(buf[:]), nil
}
