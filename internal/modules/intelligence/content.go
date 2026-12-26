package intelligence

// intelligenceTemplate 是官方客户端 qingbaomoban.lua["Sheet1"] 的一行。
//
// 官方在 errcode==2 分支先抽一条模板，把模板的 type/price 作为 currency_type/price
// 连同抽到的情报一起上传；服务端官方 PHP 直接采信上行价格。本后端改为按官方
// 模板表校验并与模板对齐，防止改包 0 元购买（审计 G7-350 / MAP-09）。
//
// 来源（base APK / hotupdate 2.1.02 客户端表，四个版本一致）：
//
//	1000 activity_num=2 plot_num=2 technique_open=0 type=1 price=13500 probability=5
//	1001 activity_num=2 plot_num=2 technique_open=1 type=1 price=46000 probability=2
//	1002 activity_num=2 plot_num=3 technique_open=1 type=2 price=20    probability=2
//	1003 activity_num=3 plot_num=3 technique_open=1 type=2 price=22    probability=2
//
// 说明：intelligence 模块尚无 assets 快照生成器，这 4 行官方数据内嵌为常量，
// 待 contentgen 增加 recipe 后迁入 assets（见 doc.go 已知缺口）。
type intelligenceTemplate struct {
	ID            int64
	CurrencyType  int64
	Price         int64
	ActivityNum   int64
	PlotNum       int64
	TechniqueOpen bool
}

var officialTemplates = []intelligenceTemplate{
	{ID: 1000, CurrencyType: 1, Price: 13500, ActivityNum: 2, PlotNum: 2, TechniqueOpen: false},
	{ID: 1001, CurrencyType: 1, Price: 46000, ActivityNum: 2, PlotNum: 2, TechniqueOpen: true},
	{ID: 1002, CurrencyType: 2, Price: 20, ActivityNum: 2, PlotNum: 3, TechniqueOpen: true},
	{ID: 1003, CurrencyType: 2, Price: 22, ActivityNum: 3, PlotNum: 3, TechniqueOpen: true},
}

// templateByID 按模板 id 查表。
func templateByID(id int64) (intelligenceTemplate, bool) {
	for _, tpl := range officialTemplates {
		if tpl.ID == id {
			return tpl, true
		}
	}
	return intelligenceTemplate{}, false
}

// matchTemplate 用本次上传的 (currency_type, price, 情报数, 是否含技巧类)
// 唯一匹配官方模板。官方每个模板的四元组互不相同，匹配失败说明客户端改包
// 或配置已超出当前基线，一律按参数错误拒绝。
func matchTemplate(req uploadRequest) (intelligenceTemplate, bool) {
	intelCount := int64(len(req.Intelligence))
	hasTechnique := len(req.Techniques) > 0
	for _, tpl := range officialTemplates {
		if tpl.CurrencyType != req.CurrencyType || tpl.Price != req.Price {
			continue
		}
		if tpl.TechniqueOpen != hasTechnique {
			continue
		}
		if intelCount != tpl.ActivityNum+tpl.PlotNum {
			continue
		}
		return tpl, true
	}
	return intelligenceTemplate{}, false
}

// pricingAllowed 判断 (currency_type, price) 是否是官方模板中的合法组合，
// 用于旧档（无 template_id）和每日缓存未带模板时的防御性校验。
func pricingAllowed(currencyType, price int64) bool {
	if currencyType < 1 || currencyType > 3 || price <= 0 {
		return false
	}
	for _, tpl := range officialTemplates {
		if tpl.CurrencyType == currencyType && tpl.Price == price {
			return true
		}
	}
	return false
}
