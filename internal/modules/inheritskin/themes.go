package inheritskin

import (
	"context"
	"errors"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// themeCurrency 是官方 UiThemes 使用的角色货币 (苍黄令)。
const themeCurrency = "canghuangling"

// ThemeList 实现 get_ui_theme_list (官方 CommonController::getUiThemesList)。
//
// 这不是 inherit_skin.py 的 22 条接口之一, 但换皮面板先读它再看 isBuy,
// 缺了它「购买/使用」在客户端就没有入口, 因此作为支撑接口一并实现。
func (s *Service) ThemeList(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, err := s.loadRole(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	if err := s.ensureThemeSeed(ctx, accountID); err != nil {
		return nil, err
	}
	owned, usedID, err := s.themeState(ctx, accountID)
	if err != nil {
		return nil, err
	}
	now := s.unix()
	list := make([]map[string]any, 0, len(s.content.ThemeList()))
	for _, theme := range s.content.ThemeList() {
		_, has := owned[theme.UIID]
		entry := map[string]any{
			"id":       theme.ID,
			"uiId":     theme.UIID,
			"uiName":   theme.Name,
			"price":    theme.Price,
			"type":     theme.Type,
			"rarity":   theme.Rarity,
			"buyTime":  theme.BuyTime,
			"endTime":  theme.EndTime,
			"buttonbg": theme.ButtonBG,
			"button":   theme.Button,
			"isBuy":    boolInt(has),
			"canBuy":   boolInt(!has && themeBuyable(theme, now)),
		}
		list = append(list, entry)
	}
	out := map[string]any{
		"list":          list,
		"canghuangling": role.Currency(themeCurrency),
		"usedUiId":      usedID,
	}
	return out, nil
}

// ResetUIThemes 清空账号皮肤并恢复默认皮肤，供 GM 清空皮肤使用。
func (s *Service) ResetUIThemes(ctx context.Context, accountID string) error {
	if !s.store.ready() {
		return nil
	}
	unlock := s.locks.lock(accountID)
	defer unlock()
	return s.store.resetThemes(ctx, accountID, s.content.DefaultTheme(), nowMillis(s.now()))
}

// BuyUITheme 实现 buy_ui_theme (官方 UiThemes::buyUiTheme)。
func (s *Service) BuyUITheme(ctx context.Context, accountID string, userID int64, uiID string) (map[string]any, error) {
	theme, ok := s.content.Theme(uiID)
	if !ok {
		return nil, fail("参数异常")
	}
	if theme.Type == 2 && !themeBuyable(theme, s.unix()) {
		return nil, fail("不在购买时段内，购买失败")
	}

	unlock := s.locks.lock(accountID)
	defer unlock()

	if err := s.ensureThemeSeed(ctx, accountID); err != nil {
		return nil, err
	}
	owned, _, err := s.themeState(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if _, has := owned[uiID]; has {
		return nil, fail("已拥有，无需再次购买")
	}

	price := theme.Price
	if err := s.store.insertTheme(ctx, accountID, theme, price, nowMillis(s.now())); err != nil {
		if errors.Is(err, ErrThemeOwned) {
			return nil, fail("已拥有，无需再次购买")
		}
		return nil, err
	}

	// 苍黄令是角色货币 (官方 CurrencyFactory::getMine($userid)); 扣款与
	// 皮肤落账分属两份存储, 扣款失败时补偿删除刚插入的皮肤。
	spendErr := s.updateRole(ctx, accountID, userID, func(role *roledata.Role) error {
		if _, err := role.SpendCurrency(themeCurrency, price); err != nil {
			if errors.Is(err, roledata.ErrInsufficientCurrency) {
				return fail("苍黄令不足支付，购买失败")
			}
			return err
		}
		return nil
	})
	if spendErr != nil {
		if deleteErr := s.store.deleteTheme(ctx, accountID, uiID); deleteErr != nil {
			s.log.Error("inheritskin: compensating theme purchase",
				"account", accountID, "uiId", uiID, "err", deleteErr)
		}
		return nil, spendErr
	}
	s.log.Info("inheritskin: ui theme bought", "account", accountID, "uiId", uiID, "price", price)
	return map[string]any{"remove": price, "uiId": uiID}, nil
}

// UseUITheme 实现 use_ui_theme (官方 UiThemes::useUiTheme)。
func (s *Service) UseUITheme(ctx context.Context, accountID string, uiID string) (map[string]any, error) {
	if _, ok := s.content.Theme(uiID); !ok {
		return nil, fail("参数异常")
	}
	unlock := s.locks.lock(accountID)
	defer unlock()

	if err := s.ensureThemeSeed(ctx, accountID); err != nil {
		return nil, err
	}
	switch err := s.store.useTheme(ctx, accountID, uiID); {
	case errors.Is(err, ErrThemeNotOwned):
		return nil, fail("未拥有，使用失败")
	case errors.Is(err, ErrThemeInUse):
		// 官方 errcode 2; 客户端把它也当成功 ("皮肤已在使用中")。
		return nil, failCode(2, "已在使用中，无需再次使用")
	case err != nil:
		return nil, err
	}
	return map[string]any{"uiId": uiID}, nil
}

// ensureThemeSeed 补上官方 initUiTheme 的默认皮肤 (type==3, 免费, 自动装备)。
func (s *Service) ensureThemeSeed(ctx context.Context, accountID string) error {
	return s.store.seedTheme(ctx, accountID, s.content.DefaultTheme(), nowMillis(s.now()))
}

// themeState 返回账号已拥有的皮肤集合与使用中的 uiId。
func (s *Service) themeState(ctx context.Context, accountID string) (map[string]struct{}, string, error) {
	themes, err := s.store.themes(ctx, accountID)
	if err != nil {
		return nil, "", err
	}
	owned := make(map[string]struct{}, len(themes))
	used := ""
	for _, theme := range themes {
		owned[theme.UIID] = struct{}{}
		if theme.Used {
			used = theme.UIID
		}
	}
	return owned, used, nil
}

// themeBuyable 复刻官方 canBuy: 限时皮肤只在 buyTime..endTime 可买。
func themeBuyable(theme Theme, now int64) bool {
	if theme.Type != 2 {
		return true
	}
	if theme.BuyTime <= 0 || theme.EndTime <= 0 {
		return false
	}
	return now >= theme.BuyTime && now <= theme.EndTime
}

// boolInt 把 bool 转成官方的 0/1。
func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
