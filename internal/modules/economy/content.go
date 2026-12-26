package economy

import (
	"fmt"
	"strconv"
	"sync"

	modules "aliveranme.io/ff-go-backend/internal/modules"
)

// 客户端内容表。升级档位表原样取自客户端
// res/script/others/{bagUpgrade,wareHouseUpgrade,godweaponCarry,godweaponhold}.lua,
// 由 tools 一次性转成 JSON 后内嵌; 运行时不再读客户端目录。
var assetFS = modules.ModuleFS("economy")

const (
	// maxUseItemCount 限制单次 useItem 的数量, 防止一次请求制造巨量效果。
	maxUseItemCount int64 = 99
	// maxConsumeProps int64 限制单次开启的礼盒数量。
	maxConsumeProps int64 = 99
	// maxExchangeEntries 限制兑换清单条目数。
	maxExchangeEntries = 20
	// maxExchangeNum int64 是单条兑换数量的上限。
	maxExchangeNum int64 = 9999
	// maxWarehouseStack int64 是仓库单件物品的堆叠上限。
	maxWarehouseStack int64 = 9999
	// maxWarehouseAcks 是每个仓库保留的入库幂等凭据条数。
	maxWarehouseAcks = 500
	// maxExchangeAcks 是银票兑换幂等凭据条数。
	maxExchangeAcks = 500

	yinpiaoPerYuanbao int64 = 10
	yinpiaoDialogNum  int64 = 50
	// maxYuanbaoPerExchange 是单次元宝兑换的元宝上限 (数量级保护, 非客户端配置)。
	maxYuanbaoPerExchange int64 = 1_000_000
)

// useEffect 是服务端可执行的使用效果: 心神回复或角色属性写入。
// 客户端内容表里没有服务端副作用的使用动作不会登记, 对应接口直接失败,
// 不伪造成功。
type useEffect struct {
	Mind       int64             `json:"mind,omitempty"`
	Attributes map[string]string `json:"attributes,omitempty"`
}

// useItemEffects 对应官方 ItemSystem::$itemInfoMap 的心神回复道具
// (res/script/skill/mindRecoverItems.lua 的 effect)。
var useItemEffects = map[string]useEffect{
	"minditem1": {Mind: 50},
	"minditem2": {Mind: 100},
	"minditem3": {Mind: 200},
	"minditem4": {Mind: 500},
}

// shopGoodsEffects 对应 StoreController:usingGoods 唯一支持的商城物品:
// 官府公文 (改名卡) 把角色名改成「无名氏」。
var shopGoodsEffects = map[string]useEffect{
	"guanfugongwen": {Attributes: map[string]string{"name": "无名氏"}},
}

// goodsValidity 是 check_goods_valid 认的限时特权商品 (fz_api BUFF_DAYS)。
// 不在表里的 itemId 按官方 invalid param 处理。
var goodsValidity = map[string]int64{
	"yuhuiling":   14,
	"shimenbuff1": 30,
	"byfenshenfu": 30,
}

// reelRewards 是 consume_special_props 的确定性配方:
// 礼盒 → 突破续卷, 取自 res/script/skill/breakThroughItems.lua 的真实 id。
var reelRewards = map[string]string{
	"22jianghureelbox": "skillUpItem05", // 江湖黄初续卷
	"22menpaireelbox":  "skillUpItem01", // 门派黄初续卷
	"22quanreelbox":    "skillUpItem01", // 江湖/门派都命中, Python 取排序第一档
}

// exchangeRecipe 是一条特殊物品兑换配方, 取自客户端
// res/script/map/mapConditionAndResult/*.lua 的「网络物品兑换网络物品」
// result (arg2=消耗, arg3=目标)。服务端只接受表里的确定性配方。
type exchangeRecipe struct {
	ExchangeID  string
	ExchangeNum int64
	TargetID    string
	TargetNum   int64
}

// specialExchangeRecipes 是客户端表里全部「网络物品兑换网络物品」配方。
var specialExchangeRecipes = []exchangeRecipe{
	{ExchangeID: "tianjiling001", ExchangeNum: 1, TargetID: "22quanreelbox", TargetNum: 1},
	{ExchangeID: "tianjiling002", ExchangeNum: 1, TargetID: "22jianghureelbox", TargetNum: 1},
	{ExchangeID: "tianjiling002", ExchangeNum: 1, TargetID: "22menpaireelbox", TargetNum: 1},
	{ExchangeID: "tianjiling002", ExchangeNum: 1, TargetID: "22xinshengiftbox", TargetNum: 1},
}

// matchExchangeRecipe 判断整单兑换是否命中一条客户端配方。
func matchExchangeRecipe(exchange, target []ItemAmount) (exchangeRecipe, bool) {
	if len(exchange) != 1 || len(target) != 1 {
		return exchangeRecipe{}, false
	}
	for _, recipe := range specialExchangeRecipes {
		if recipe.ExchangeID == exchange[0].ID && recipe.ExchangeNum == exchange[0].Num &&
			recipe.TargetID == target[0].ID && recipe.TargetNum == target[0].Num {
			return recipe, true
		}
	}
	return exchangeRecipe{}, false
}

// defaultReel 对应 Python 的 DEFAULT_REEL。
const defaultReel = "22jianghureelbox"

// warehouseNames 是客户端认可的仓库标识 (items_currency.py 的 CK_NAMES)。
var warehouseNames = map[string]bool{
	"cangyige":     true,
	"xuanbingdong": true,
	"shenbing":     true,
	"cangku":       true,
}

const defaultWarehouse = "shenbing"

// upgradeRow 是背包/仓库/神兵上限表的一档。
type upgradeRow struct {
	ID       int64 `json:"id"`
	BagCount int64 `json:"bagcount"`
	Count    int64 `json:"count"`
	Currency int64 `json:"currency"`
}

// upgradeKind 描述一类扩容: 档位表、状态字段与存档里的实际格数字段。
type upgradeKind struct {
	label    string
	rows     map[int64]upgradeRow
	spaceKey []string
	state    func(*econState) *int64
}

type content struct {
	bag       map[int64]upgradeRow
	warehouse map[int64]upgradeRow
	carry     map[int64]upgradeRow
	hold      map[int64]upgradeRow
	kinds     map[int64]*upgradeKind
}

var (
	contentOnce sync.Once
	contentVal  *content
	contentErr  error
)

func loadContent() (*content, error) {
	contentOnce.Do(func() {
		bag, err := readUpgradeAsset("assets/bag_upgrade.json")
		if err != nil {
			contentErr = err
			return
		}
		warehouse, err := readUpgradeAsset("assets/warehouse_upgrade.json")
		if err != nil {
			contentErr = err
			return
		}
		carry, err := readUpgradeAsset("assets/shenbing_carry.json")
		if err != nil {
			contentErr = err
			return
		}
		hold, err := readUpgradeAsset("assets/shenbing_hold.json")
		if err != nil {
			contentErr = err
			return
		}
		if len(bag) == 0 || len(warehouse) == 0 || len(carry) == 0 || len(hold) == 0 {
			contentErr = fmt.Errorf("economy: embedded upgrade tables are empty: %w", ErrConfig)
			return
		}
		c := &content{bag: bag, warehouse: warehouse, carry: carry, hold: hold}
		c.kinds = map[int64]*upgradeKind{
			1: {
				label:    "背包",
				rows:     bag,
				spaceKey: []string{"weight"},
				state:    func(st *econState) *int64 { return &st.BagLevel },
			},
			2: {
				label:    "仓库",
				rows:     warehouse,
				spaceKey: []string{"baseCkLimit", "ckLimit"},
				state:    func(st *econState) *int64 { return &st.WarehouseLevel },
			},
			3: {
				label:    "神兵携带上限",
				rows:     carry,
				spaceKey: []string{"bagShenBingNumLimit"},
				state:    func(st *econState) *int64 { return &st.ArsenalLevel },
			},
			5: {
				label:    "神兵拥有上限",
				rows:     hold,
				spaceKey: []string{"shenBingNumLimit"},
				state:    func(st *econState) *int64 { return &st.WeaponHoldLevel },
			},
		}
		contentVal = c
	})
	return contentVal, contentErr
}

func readUpgradeAsset(name string) (map[int64]upgradeRow, error) {
	raw, err := assetFS.ReadFile(name)
	if err != nil {
		return nil, fmt.Errorf("economy: reading %s: %w", name, err)
	}
	keyed, err := decodeUpgradeAsset(name, raw)
	if err != nil {
		return nil, fmt.Errorf("economy: %w", err)
	}
	out := make(map[int64]upgradeRow, len(keyed))
	for key, row := range keyed {
		level, err := strconv.ParseInt(key, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("economy: decoding %s level %q: %w", name, key, err)
		}
		row.ID = level
		out[level] = row
	}
	extension, err := readUpgradeExtension(name)
	if err != nil {
		return nil, err
	}
	for level, row := range extension {
		if _, exists := out[level]; exists {
			return nil, fmt.Errorf("economy: extension %s level %d collides with the official table", name, level)
		}
		out[level] = row
	}
	return out, nil
}

// upgradeKindFor 返回 type 对应的扩容档位 (1/2/3/5; type 4 悬兵洞由
// upgradeXuanBingDong 单独处理, 非法 type 在入口处已拒绝)。
func upgradeKindFor(c *content, kind int64) *upgradeKind {
	if row, ok := c.kinds[kind]; ok {
		return row
	}
	return c.kinds[2]
}

// minLevel 返回最低档 (缺省 30 格)。
func minLevel(rows map[int64]upgradeRow) int64 {
	var lowest int64
	for level := range rows {
		if lowest == 0 || level < lowest {
			lowest = level
		}
	}
	return lowest
}

// spaceToLevel 把格数映射回档位: 精确命中优先, 否则取最接近的一档,
// 与客户端 Bag:__getLevelByBagSpace 的容错一致。
func spaceToLevel(rows map[int64]upgradeRow, space int64) (int64, bool) {
	if len(rows) == 0 || space < 0 {
		return 0, false
	}
	var exact []int64
	var nearest int64
	var nearestDiff int64
	for level, row := range rows {
		if row.BagCount == space {
			exact = append(exact, level)
		}
		diff := row.BagCount - space
		if diff < 0 {
			diff = -diff
		}
		if nearestDiff == 0 || diff < nearestDiff {
			nearest, nearestDiff = level, diff
		}
	}
	if len(exact) > 0 {
		best := exact[0]
		for _, level := range exact[1:] {
			if level > best {
				best = level
			}
		}
		return best, true
	}
	if nearestDiff == 0 && nearest == 0 {
		return 0, false
	}
	return nearest, true
}
