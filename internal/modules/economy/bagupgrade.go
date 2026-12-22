package economy

import (
	"context"
	"errors"
	"fmt"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

// BagUpgradeResult 是 upgrade_user_bag 的结果 (字段名对齐客户端 Bag.lua)。
// Currency 是官方货币编码: 1=碎银, 2=元宝。
type BagUpgradeResult struct {
	Count    int64
	Currency int64
	Level    int64
	BagCount int64
	Type     int64
	DataVer  int64
}

var errBagLevelRaced = errors.New("economy: bag level changed concurrently")

// UpgradeUserBag 实现 upgrade_user_bag。
//
// type: 1=背包, 2=仓库, 3=神兵携带上限, 5=神兵拥有上限; 计价货币由客户端
// 档位表的 currency 字段决定 (背包/仓库为碎银, 神兵两档为元宝)。
// 未知 type 回落仓库 (与 Python 一致)。请求等级不高于当前档位时只回信息,
// 不扣费也不降级; 不在表里的等级回官方「已达最高等级」。
func (s *Service) UpgradeUserBag(ctx context.Context, accountID string, userID int64, kind, level int64) (BagUpgradeResult, error) {
	c, err := loadContent()
	if err != nil {
		return BagUpgradeResult{}, err
	}
	if kind == 0 {
		kind = 1
	}
	upgrade := upgradeKindFor(c, kind)

	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return BagUpgradeResult{}, fmt.Errorf("economy: loading role %q/%d: %w", accountID, userID, err)
	}
	st, err := loadState(role)
	if err != nil {
		return BagUpgradeResult{}, err
	}
	current := currentBagLevel(role, &st, upgrade)
	if level <= 0 {
		level = current
	}
	if level <= current {
		return bagUpgradeInfo(upgrade, current, kind, roleDataVer(role)), nil
	}

	node, ok := upgrade.rows[level]
	if !ok {
		return BagUpgradeResult{}, fmt.Errorf("%w: %s level %d", ErrBagMaxLevel, upgrade.label, level)
	}
	cost := node.Count
	currencyCode := node.Currency
	if currencyCode == 0 {
		currencyCode = 1
	}
	unit, hasUnit := upgradeUnit(currencyCode)

	var debited bool
	if cost > 0 && hasUnit && unit == wallet.AccountCurrency {
		balance, err := s.accountBalance(ctx, accountID, userID)
		if err != nil {
			return BagUpgradeResult{}, err
		}
		if balance < cost {
			return BagUpgradeResult{}, fmt.Errorf("economy: upgrading %s needs %d yuanbao (balance %d): %w",
				upgrade.label, cost, balance, wallet.ErrInsufficientFunds)
		}
		if _, err := s.applyAccountCurrency(ctx, accountID, userID, -cost); err != nil {
			return BagUpgradeResult{}, err
		}
		debited = true
	}

	var result BagUpgradeResult
	err = s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if currentBagLevel(role, &st, upgrade) >= level {
			return errBagLevelRaced
		}
		if cost > 0 && hasUnit && unit != wallet.AccountCurrency {
			if _, err := role.SpendCurrency(unit, cost); err != nil {
				return fmt.Errorf("economy: paying %d %s for %s upgrade: %w", cost, unit, upgrade.label, err)
			}
		}
		*upgrade.state(&st) = level
		if err := saveState(role, st); err != nil {
			return err
		}
		result = BagUpgradeResult{
			Count:    cost,
			Currency: currencyCode,
			Level:    level,
			BagCount: node.BagCount,
			Type:     kind,
			DataVer:  bumpDataVer(role),
		}
		return nil
	})
	if err != nil {
		if debited {
			if refundErr := s.refundYuanbao(ctx, accountID, userID, cost); refundErr != nil {
				return BagUpgradeResult{}, fmt.Errorf("economy: %s upgrade failed (%v) and refund failed: %w", upgrade.label, err, refundErr)
			}
		}
		if errors.Is(err, errBagLevelRaced) {
			return BagUpgradeResult{}, fmt.Errorf("%w: %s level changed, retry", ErrInvalidRequest, upgrade.label)
		}
		return BagUpgradeResult{}, err
	}
	return result, nil
}

// bagUpgradeInfo 组装「不高于当前档位」时的只读回包。
func bagUpgradeInfo(upgrade *upgradeKind, level, kind int64, dataVer int64) BagUpgradeResult {
	row := upgrade.rows[level]
	currencyCode := row.Currency
	if currencyCode == 0 {
		currencyCode = 1
	}
	return BagUpgradeResult{
		Count:    row.Count,
		Currency: currencyCode,
		Level:    level,
		BagCount: row.BagCount,
		Type:     kind,
		DataVer:  dataVer,
	}
}

// upgradeUnit 返回货币编码对应的币种键; 未知编码不扣费。
func upgradeUnit(currencyCode int64) (string, bool) {
	switch currencyCode {
	case 1:
		return "money", true
	case 2:
		return wallet.AccountCurrency, true
	default:
		return "", false
	}
}
