package gm

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	modules "aliveranme.io/ff-go-backend/internal/modules"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

// sectBuildingTop 是官方 sectBuildInfo.lua 里某建筑的满级档位。
type sectBuildingTop struct {
	ID       string
	Lv       int64
	MaxExp   int64
	Sgbpoint int64
}

var (
	sectTopsOnce sync.Once
	sectTops     []sectBuildingTop
	sectTopsErr  error
)

// loadSectBuildingTops 读取 social 模块已内嵌的官方 sect_buildings.json，
// 不再把 lv=10 / 1e6 写死。文件缺失时明确报错，不猜数值。
func loadSectBuildingTops() ([]sectBuildingTop, error) {
	sectTopsOnce.Do(func() {
		raw, err := modules.ModuleFS("social").ReadFile("assets/sect_buildings.json")
		if err != nil {
			sectTopsErr = fmt.Errorf("gm: reading sect_buildings.json: %w", err)
			return
		}
		var doc struct {
			Buildings []struct {
				ID     string `json:"id"`
				Levels []struct {
					Level    int64 `json:"level"`
					MaxExp   int64 `json:"maxExp"`
					Sgbpoint int64 `json:"sgbpoint"`
				} `json:"levels"`
			} `json:"buildings"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			sectTopsErr = fmt.Errorf("gm: decoding sect_buildings.json: %w", err)
			return
		}
		for _, b := range doc.Buildings {
			if b.ID == "" || len(b.Levels) == 0 {
				continue
			}
			top := b.Levels[len(b.Levels)-1]
			sectTops = append(sectTops, sectBuildingTop{
				ID: b.ID, Lv: top.Level, MaxExp: top.MaxExp, Sgbpoint: top.Sgbpoint,
			})
		}
		if len(sectTops) == 0 {
			sectTopsErr = fmt.Errorf("gm: sect_buildings.json has no buildings")
		}
	})
	return sectTops, sectTopsErr
}

// sectWalletFloors 是一键师门满级同步补足的师门属性 (social 读 wallet)。
func sectWalletFloors(maxSgbpoint int64) map[string]int64 {
	return map[string]int64{
		"sgbpoint":   maxSgbpoint + 1000,
		"renown":     100000,
		"gbpoint":    200000,
		"reputation": 100000,
	}
}

// sectBuildMax 把全部官方建筑置为该建筑表内最高名位/修筑度，清施工状态，
// 并把钱包里的师门属性补到满级门槛以上。整个操作在一个 SQLite 事务里
// 提交角色档与钱包流水，重复调用幂等 (余额只补差额)。
func (s *Service) sectBuildMax(ctx context.Context, accountID string, userID int64) (int, int64, error) {
	tops, err := loadSectBuildingTops()
	if err != nil {
		return 0, 0, err
	}
	if s.roles == nil || s.ledger == nil {
		return 0, 0, fmt.Errorf("%w: gm service is not ready", errBadRequest)
	}
	var maxSgb int64
	for _, top := range tops {
		if top.Sgbpoint > maxSgb {
			maxSgb = top.Sgbpoint
		}
	}
	floors := sectWalletFloors(maxSgb)
	id := roledata.Identity{AccountID: accountID, UserID: userID}
	err = s.roles.InTransaction(ctx, []roledata.Identity{id}, func(tx *roledata.Transaction) error {
		role, err := tx.Load(ctx, id)
		if err != nil {
			return err
		}
		teacher, err := teacherDocument(role)
		if err != nil {
			return err
		}
		builds, ok := teacher["builds"].(map[string]any)
		if !ok || builds == nil {
			builds = map[string]any{}
			teacher["builds"] = builds
		}
		for _, top := range tops {
			build, ok := builds[top.ID].(map[string]any)
			if !ok || build == nil {
				build = map[string]any{}
				builds[top.ID] = build
			}
			build["exp"] = top.MaxExp
			build["lv"] = top.Lv
			build["state"] = int64(0)
			delete(build, "startTime")
			delete(build, "targetLv")
			delete(build, "needExp")
		}
		// diligent/featscount 没有官方上限表快照，保持原值不伪造。
		if err := saveTeacherDocument(role, teacher); err != nil {
			return err
		}
		for currency, target := range floors {
			current, err := s.ledger.BalanceInTx(ctx, tx.SQL, accountID, roleBucket(userID), currency)
			if err != nil {
				return err
			}
			if current >= target {
				continue
			}
			if _, err := s.ledger.CreditInTx(ctx, tx.SQL, wallet.Entry{
				IdempotencyKey: s.idempotencyKey(accountID, userID, "sectbuild-"+currency),
				AccountID:      accountID,
				RoleID:         roleBucket(userID),
				Currency:       currency,
				Amount:         target - current,
				Reference:      "gm:sectbuild_max",
			}); err != nil {
				return err
			}
		}
		return tx.Save(ctx, role)
	})
	if err != nil {
		return 0, 0, err
	}
	return len(tops), maxSgb, nil
}
