package wallet

// AccountCurrency 是账号级币种；其余币种按角色分桶。
// 依据 fz_api/wallet.py: ACCOUNT_CURRENCIES = ('yuanbao',)。
const AccountCurrency = "yuanbao"

// IsKnownCurrency reports whether currency is registered in the wallet registry.
func IsKnownCurrency(currency string) bool {
	_, ok := currencies[currency]
	return ok
}

// currencies 与 fz_api/store.py 的 CURRENCIES 一致：官方 29 种 + 私服在用币种。
// 新增币种必须先登记，避免拼写错误静默建出永远为 0 的新账。
var currencies = map[string]struct{}{
	// 官方 monetarymanagement.lua 的 29 种
	"amartial": {}, "bmartial": {}, "cmartial": {}, "dmartial": {},
	"jinchanzhu": {}, "canyechoice": {}, "canyechoice2": {}, "liujinye": {},
	"skillUpItem01": {}, "skillUpItem02": {}, "skillUpItem03": {}, "skillUpItem04": {},
	"skillUpItem05": {}, "skillUpItem06": {}, "skillUpItem07": {}, "skillUpItem08": {},
	"zongheng": {}, "ningshendan": {}, "yinpiao": {}, "yuanbao": {}, "bianpao": {}, "miyao": {},
	"jiaozi": {}, "prewxplus": {}, "tenyearscoin": {}, "tenyearscoin2": {},
	"meditateenergy": {}, "cangwuling": {}, "jiaochangcoin": {},
	// 私服/活动/商店在用
	"money": {}, "mingbi": {}, "gbpoint": {}, "renown": {}, "reputation": {}, "donate": {},
	"sgbpoint": {}, "gongxian": {}, "gongxiandian": {},
	"bmaterials1": {}, "bmaterials2": {}, "bmaterials3": {},
	"bmaterials4": {}, "bmaterials5": {}, "bmaterials6": {},
	"meiyu": {}, "prestige": {},
	"duobaoling": {}, "jianghuling": {}, "wuxueminglu": {},
	"yirenitem1": {}, "baifangmingtie": {},
	"xiangnang": {}, "baiduo": {}, "fukuyaoshi": {}, "haoyuntongbao": {},
	"dreamCoins": {}, "dreamYiYu": {},
	"spcl":    {},
	"molizhu": {}, "zhounianqin_jf": {}, "zhounianqin_cz": {}, "zjjifen": {}, "zhenpinquan1": {},
}
