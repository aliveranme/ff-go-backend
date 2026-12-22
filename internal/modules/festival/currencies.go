package festival

// currencyNames 镜像 wallet.currencies 的登记表。
//
// 官方的奖励条目里, 商品键解析出来的 itemId 有的是货币 (如 400005 → yinpiao),
// 有的是物品。钱包包没有导出登记表, 这里保持同一份清单: 新增币种时两处都要登记,
// 否则货币会被当成物品塞进背包 (客户端 addItemCount 查无此物)。
var currencyNames = map[string]struct{}{
	"amartial": {}, "bmartial": {}, "cmartial": {}, "dmartial": {},
	"jinchanzhu": {}, "canyechoice": {}, "canyechoice2": {}, "liujinye": {},
	"skillUpItem01": {}, "skillUpItem02": {}, "skillUpItem03": {}, "skillUpItem04": {},
	"skillUpItem05": {}, "skillUpItem06": {}, "skillUpItem07": {}, "skillUpItem08": {},
	"zongheng": {}, "ningshendan": {}, "yinpiao": {}, "yuanbao": {}, "bianpao": {}, "miyao": {},
	"jiaozi": {}, "prewxplus": {}, "tenyearscoin": {}, "tenyearscoin2": {},
	"meditateenergy": {}, "cangwuling": {}, "jiaochangcoin": {},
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
	"molizhu": {}, "zhounianqin_jf": {}, "zhounianqin_cz": {}, "zjjifen": {},
	"zhenpinquan1": {},
}

// isCurrency 判断 itemId 是否其实是货币键。
func isCurrency(itemID string) bool {
	_, ok := currencyNames[itemID]
	return ok
}
