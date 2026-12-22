package tasksystem

// currencyNames 镜像 wallet.currencies 的登记表。
//
// 官方奖励条目先经商品目录解析成 itemId; 解析结果为货币键时不能塞进背包,
// 必须走 economy 的货币账。wallet 没有导出登记表, 这里保持同一份清单:
// 新增币种时两处都要登记, 否则货币会被当成物品发出去。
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
