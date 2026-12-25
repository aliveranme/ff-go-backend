package economy

import (
	"fmt"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

// normalizeCurrency 把活动代币的旧键名归一到钱包键, 并拒绝未登记的币种。
//
// 与 fz_api/items_currency.py 的 TOKEN_ALIAS 保持一致: 老活动把
// nian_bianpao / sachet_key / lucky_coin 写进各自的 state, 客户端读的却是
// 钱包里的真键; 归一后余额只落一个地方。
func normalizeCurrency(currency string) (string, error) {
	currency = strings.TrimSpace(currency)
	if currency == "" {
		return "", fmt.Errorf("economy: empty currency name: %w", roledata.ErrInvalidKey)
	}
	if mapped := tokenAlias(currency); mapped != "" {
		currency = mapped
	}
	if !knownCurrency(currency) {
		return "", fmt.Errorf("economy: unknown currency %q: %w", currency, wallet.ErrUnknownCurrency)
	}
	return currency, nil
}

func tokenAlias(currency string) string {
	switch currency {
	case "nian_bianpao":
		return "bianpao"
	case "sachet_key":
		return "xiangnang"
	case "lucky_coin":
		return "haoyuntongbao"
	default:
		return ""
	}
}

// IsKnownCurrency reports whether currency is registered in the wallet registry.
func IsKnownCurrency(currency string) bool { return knownCurrency(currency) }

func knownCurrency(currency string) bool { return wallet.IsKnownCurrency(currency) }
