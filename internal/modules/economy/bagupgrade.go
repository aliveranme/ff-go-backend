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
// type: 1=背包, 2=仓库, 3=神兵携带上限, 4=悬兵洞, 5=神兵拥有上限; 计价货币由
// 客户端档位表的 currency 字段决定 (背包/仓库为碎银, 神兵两档为元宝)。
// 官方 controller 只接受 1..5，其它 type 回「参数错误」。
// 4=悬兵洞的 xuanbingdongLimit.json 只有 1 档 (bagcount=1000, currency=0,
// count=0)，因此只有 level=1 成功且不扣费，其余档位回官方「当前已是最大格数」。
// 请求等级不高于当前档位时只回信息, 不扣费也不降级。
func (s *Service) UpgradeUserBag(ctx context.Context, accountID string, userID int64, kind, level int64) (BagUpgradeResult, error) {
	c, err := loadContent()
	if err != nil {
		return BagUpgradeResult{}, err
	}
	if kind < 1 || kind > 5 {
		return BagUpgradeResult{}, fmt.Errorf("%w: unknown upgrade type %d", ErrInvalidRequest, kind)
	}
	if kind == 4 {
		return s.upgradeXuanBingDong(ctx, accountID, userID, level)
	}
	upgrade := upgradeKindFor(c, kind)
	id := roledata.Identity{AccountID: accountID, UserID: userID}
	var result BagUpgradeResult
	err = s.roles.InTransaction(ctx, []roledata.Identity{id}, func(tx *roledata.Transaction) error {
		role, err := tx.Load(ctx, id)
		if err != nil {
			return fmt.Errorf("economy: loading role %q/%d: %w", accountID, userID, err)
		}
		st, err := loadState(role)
		if err != nil {
			return err
		}
		current := currentBagLevel(role, &st, upgrade)
		if level <= 0 {
			level = current
		}
		if level <= current {
			result = bagUpgradeInfo(upgrade, current, kind, roleDataVer(role))
			return nil
		}
		// 官方档位表是逐档付费的: 不允许跳过中间档位只付一次最高档费用
		// (否则 30 格玩家可直接请求 1094 档, 只付 5M 就从 30 跳到 500 格)。
		if level != current+1 {
			return fmt.Errorf("%w: %s upgrade level %d from %d must be %d",
				ErrInvalidRequest, upgrade.label, level, current, current+1)
		}

		node, ok := upgrade.rows[level]
		if !ok {
			return fmt.Errorf("%w: %s level %d", ErrBagMaxLevel, upgrade.label, level)
		}
		cost := node.Count
		currencyCode := node.Currency
		if currencyCode == 0 {
			currencyCode = 1
		}
		unit, hasUnit := upgradeUnit(currencyCode)

		if cost > 0 && hasUnit {
			if unit == wallet.AccountCurrency {
				balance, err := s.ledger.BalanceInTx(ctx, tx.SQL, accountID, roleBucket(userID), wallet.AccountCurrency)
				if err != nil {
					return fmt.Errorf("economy: reading yuanbao balance: %w", err)
				}
				if balance < cost {
					return fmt.Errorf("economy: upgrading %s needs %d yuanbao (balance %d): %w",
						upgrade.label, cost, balance, wallet.ErrInsufficientFunds)
				}
				key := fmt.Sprintf("economy:bagupgrade:%s:%d:%d:%d", accountID, userID, kind, level)
				applied, err := s.ledger.DebitInTx(ctx, tx.SQL, wallet.Entry{
					IdempotencyKey: key,
					AccountID:      accountID,
					RoleID:         roleBucket(userID),
					Currency:       wallet.AccountCurrency,
					Amount:         cost,
					Reference:      "economy:bagupgrade",
				})
				if err != nil {
					return fmt.Errorf("economy: paying %d yuanbao for %s upgrade: %w", cost, upgrade.label, err)
				}
				role.SetInt(wallet.AccountCurrency, applied.Balance)
			} else if _, err := role.SpendCurrency(unit, cost); err != nil {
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
		return tx.Save(ctx, role)
	})
	if err != nil {
		if errors.Is(err, errBagLevelRaced) {
			return BagUpgradeResult{}, fmt.Errorf("%w: %s level changed, retry", ErrInvalidRequest, upgrade.label)
		}
		return BagUpgradeResult{}, err
	}
	return result, nil
}

// upgradeXuanBingDong 处理 type=4 (悬兵洞)：官方表 xuanbingdongLimit.json
// 只有 1 档 bagcount=1000, currency=0, count=0。
func (s *Service) upgradeXuanBingDong(ctx context.Context, accountID string, userID int64, level int64) (BagUpgradeResult, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return BagUpgradeResult{}, fmt.Errorf("economy: loading role %q/%d: %w", accountID, userID, err)
	}
	if level != 1 {
		return BagUpgradeResult{}, fmt.Errorf("%w: 悬兵洞 level %d", ErrBagMaxLevel, level)
	}
	return BagUpgradeResult{
		Count:    0,
		Currency: 0,
		Level:    1,
		BagCount: 1000,
		Type:     4,
		DataVer:  roleDataVer(role),
	}, nil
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
