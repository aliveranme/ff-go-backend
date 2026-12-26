package anniversary

import "strconv"

// goodsAliases 是官方 store/shoplist.lua 的商品键 → 真 itemId 映射
// (与 shop/assets/shop_item_aliases.json 同源), 覆盖十载共此约全部奖励键。
var goodsAliases = map[string]string{
	"300002": "liuyunganlu",
	"300003": "jiu106",
	"300004": "qiannengdan",
	"300005": "xinggongsan",
	"300007": "juejinchan",
	"300021": "jingmai102",
	"300022": "jingxinwan",
	"300058": "jingmai101",
	"300142": "fenshenfu",
	"300143": "dundifu",
	"300144": "tianxiangyulu1",
	"300230": "jingmai103",
	"300581": "sancaidan",
	"301280": "jingmai105",
	"301281": "shenbingsuiji",
	"400001": "duzhijiasu",
	"400002": "ningshendan",
	"400003": "accpoint",
	"400005": "yinpiao",
	"400008": "characterPoint",
	"400034": "yuanbao",
	"400037": "gold",
	"400058": "jinchanzhu",
}

// roleCurrencies 是不走钱包账号账、直接写角色档顶层字段的货币 itemId。
var roleCurrencies = map[string]struct{}{
	"yinpiao": {}, "jinchanzhu": {}, "ningshendan": {}, "gold": {},
}

func resolveItemID(goodsKey string) string {
	if itemID, ok := goodsAliases[goodsKey]; ok {
		return itemID
	}
	return goodsKey
}

// rewardDef 是官方 anniversarylevelloginJL.json 的一行。
type rewardDef struct {
	goods string
	num   int64
}

var rewards = map[int]rewardDef{
	1: {"400034", 30}, 2: {"400058", 1},
	101: {"300004", 1}, 102: {"300142", 5}, 103: {"300143", 5},
	104: {"300007", 1}, 105: {"300004", 2}, 106: {"300022", 2},
	107: {"300005", 1}, 108: {"300005", 3}, 109: {"300002", 1},
	110: {"400001", 50}, 120: {"300021", 1}, 121: {"300230", 5},
	122: {"300058", 2}, 123: {"300230", 10}, 124: {"300058", 4},
	125: {"301280", 2}, 126: {"400003", 15}, 127: {"400008", 15},
	130: {"400005", 200}, 131: {"300144", 1}, 132: {"300003", 1},
	133: {"400037", 100}, 134: {"400037", 200}, 135: {"400037", 300},
	136: {"400037", 400}, 137: {"400002", 20}, 138: {"300581", 1},
	139: {"301281", 2},
}

const (
	actName     = "十载共此约"
	stateKey    = "_anniversaryLogin"
	cyclicMax   = 30
	cyclicMinLv = 50
)

var cyclicRewards = []map[string]any{
	{"goodsId": "400034", "num": 30},
	{"goodsId": "400058", "num": 1},
}

type cumulativePool struct {
	id    int
	name  string
	level int
	rows  [][2]int // day, rewardID
}

var cumulativePools = []cumulativePool{
	{2, "出鞘之礼", 100, [][2]int{
		{1, 101}, {2, 101}, {3, 101}, {4, 101}, {5, 102}, {6, 103}, {7, 102}, {8, 103},
		{9, 104}, {10, 104}, {11, 105}, {12, 105}, {13, 106}, {14, 106}, {15, 106},
		{16, 106}, {17, 107}, {18, 107}, {19, 107}, {20, 107}, {21, 108}, {22, 108},
		{23, 108}, {24, 108}, {25, 109}, {26, 109}, {27, 109}, {28, 110}, {29, 110}, {30, 110},
	}},
	{3, "问剑之礼", 300, [][2]int{
		{1, 120}, {2, 120}, {3, 120}, {4, 121}, {5, 121}, {6, 121}, {7, 121},
		{8, 122}, {9, 122}, {10, 122}, {11, 123}, {12, 123}, {13, 123}, {14, 124},
		{15, 124}, {16, 124}, {17, 125}, {18, 125}, {19, 125}, {20, 126}, {21, 126},
		{22, 126}, {23, 126}, {24, 126}, {25, 127}, {26, 127}, {27, 127}, {28, 127},
		{29, 127}, {30, 127},
	}},
	{4, "登峰之礼", 600, [][2]int{
		{1, 130}, {2, 130}, {3, 130}, {4, 131}, {5, 131}, {6, 131}, {7, 131},
		{8, 107}, {9, 107}, {10, 132}, {11, 133}, {12, 134}, {13, 135}, {14, 136},
		{15, 137}, {16, 137}, {17, 137}, {18, 137}, {19, 137}, {20, 108}, {21, 108},
		{22, 108}, {23, 108}, {24, 138}, {25, 139}, {26, 139}, {27, 139}, {28, 139},
		{29, 139}, {30, 139},
	}},
}

func field(poolID, day int) string { return strconv.Itoa(poolID) + "_" + strconv.Itoa(day) }
