package shop

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

// 内容层: 只读的商品/货架/礼包/特权快照。
//
// 官方真源在客户端 Lua 表 (shoplist/storeItem/familylist) 与服务端 game-data
// (goodsShelfConfig/meritStoreConfig/exchangeStoreConfig) 里, 本仓库不读
// main-reverse: 构建期把需要的最小切片固化成 assets/*.json 并用 go:embed 打进二进制。
//
//	assets/store.json          官方 GET /api/v5/get_store_list_4 真实应答 (39 件商品 / 4 个页签)
//	assets/limit_package.json  官方 16 档限时礼包详情 (get_limit_package 的原样结构)
//	assets/privilege.json      官方江湖名士面板 (get_jhms_desc 的原样结构)
//	assets/catalog.json        商品目录: itemId → 名称/图标/档位/真实价/所属货架标签
//	assets/sect_exchange.json  官方门派兑换配置 exchangeStoreConfig (14 条)
//	assets/merit_store.json    官方功绩商店 meritStoreConfig (5 档) + 被引用货架组
//	assets/prestige_goods.json 官方 goodsShelfConfig 声望货架 (goodsshelf=0, 133 件残页)
//	assets/storage_boxes.json  官方 familylist["储物箱"] (13 个储物箱)
//
// 未覆盖的表 (见 doc.go): config.json 不含商店表; 家园/活动/科举/梦境货架属于
// 未移植域; 官方 DB 的 NPC 货架轮换 (storeConfig.goodsshelf) 没有快照,
// NPC 商人货架改为按商品标签的确定性抽签, 见 shelf.go。

//go:embed assets/*.json
var assetsFS embed.FS

// ShopKind 是一个商店面板; 决定价格基数与扣款币种。
type ShopKind string

const (
	ShopStore    ShopKind = "store"    // 元宝商城 (官方货架)
	ShopBlack    ShopKind = "black"    // 黑市
	ShopMingbi   ShopKind = "mingbi"   // 冥币商人
	ShopTrader   ShopKind = "trader"   // 游商 / NPC 商人
	ShopMerit    ShopKind = "merit"    // 功绩商店 (个人功绩 reputation)
	ShopSect     ShopKind = "sect"     // 门派兑换 (配置里的 cost 币种)
	ShopPrestige ShopKind = "prestige" // 声望商人 (师门贡献点)
	ShopMatters  ShopKind = "matters"  // 续卷商店 (师门贡献点)
	ShopDevote   ShopKind = "devote"   // 贡献点商人
	ShopMask     ShopKind = "mask"     // 制作组面具材料 (江湖美誉)
	ShopStorage  ShopKind = "storage"  // 储物箱 (银票)
)

// Catalog tags: 一件商品可以同时出现在多个货架池里。
const (
	tagStore    = "store"
	tagLimit    = "limit"
	tagMask     = "mask"
	tagMatters  = "matters"
	tagMingbi   = "mingbi"
	tagTrader   = "trader"
	tagBlack    = "black"
	tagSect     = "sect"
	tagDevote   = "devote"
	tagPrestige = "prestige"
	tagMerit    = "merit"
)

// CatalogItem 是商品目录的一行。
//
// Price 是**官方货架价** (store.json 的 price / 礼包价 / 官货架价); 为 0 时按
// ShopKind 的基数 × 档位推算 (与 fz_api/shop_store.py 的 price_of 同口径)。
type CatalogItem struct {
	ItemID    string   `json:"id"`
	Name      string   `json:"name"`
	Dsc       string   `json:"dsc"`
	Icon      string   `json:"icon"`
	IType     int      `json:"itype"`
	View      int      `json:"view"`
	Price     int64    `json:"price"`
	Unit      string   `json:"unit"`
	PriceUnit string   `json:"priceUnit"`
	Tags      []string `json:"tags"`
}

// ExchangeEntry 是官方门派兑换配置的一行 (货币兑货币)。
type ExchangeEntry struct {
	ID         string  `json:"id"`
	Goods      [2]any  `json:"goods"`
	Cost       [2]any  `json:"cost"`
	Stock      int64   `json:"stock"`
	UnlockText string  `json:"unlockText"`
	Unlock     [][]any `json:"unlock"`
}

// MeritTier 是官方 meritStoreConfig 的一档 (天宝斋等级).
type MeritTier struct {
	Refresh       int64    `json:"refresh"`
	PurchaseCount int64    `json:"purchaseCount"`
	Quantity      [][2]any `json:"quantity"`
}

// MeritGood 是官方 goodsShelfConfig 的一行 (功绩商店货).
type MeritGood struct {
	ItemID        string  `json:"itemId"`
	Quantity      int64   `json:"quantity"`
	Stock         int64   `json:"stock"`
	Price         int64   `json:"price"`
	Shelf         string  `json:"shelf"`
	ThresholdText string  `json:"thresholdText"`
	Threshold     [][]any `json:"threshold"`
}

// PrestigeGood 是官方声望货架 (goodsshelf=0) 的一行。
type PrestigeGood struct {
	ID            string `json:"id"`
	ItemID        string `json:"itemId"`
	Quantity      int64  `json:"quantity"`
	Stock         int64  `json:"stock"`
	Price         int64  `json:"price"`
	ThresholdText string `json:"thresholdText"`
}

// StorageBox 是官方 familylist["储物箱"] 的一个箱子。
type StorageBox struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Dsc         string `json:"dsc"`
	AddCapacity int64  `json:"addCapacity"`
	Grade       int64  `json:"grade"`
}

// Content 是构建期固化的只读内容层。
type Content struct {
	catalog    map[string]CatalogItem
	byTag      map[string][]string
	store      map[string]any
	classes    []storeClass
	shelfIdx   map[string]map[string]any
	numericIDs map[string]string
	packages   map[string]map[string]any
	privilege  map[string]any
	exchange   []ExchangeEntry
	meritTiers map[string]MeritTier
	meritGoods map[string]MeritGood
	prestige   []PrestigeGood
	boxes      []StorageBox
}

type storeClass struct {
	ClassID string
	Name    string
	Items   []map[string]any
}

// loadContent 解析内嵌资产; 任何缺失/损坏都在构造期报错, 不在请求期 panic。
func loadContent() (*Content, error) {
	c := &Content{
		catalog:    make(map[string]CatalogItem),
		byTag:      make(map[string][]string),
		shelfIdx:   make(map[string]map[string]any),
		numericIDs: make(map[string]string),
		packages:   make(map[string]map[string]any),
		meritTiers: make(map[string]MeritTier),
		meritGoods: make(map[string]MeritGood),
	}

	var catalogFile struct {
		Items []CatalogItem `json:"items"`
	}
	if err := decodeAsset("catalog.json", &catalogFile); err != nil {
		return nil, err
	}
	if len(catalogFile.Items) == 0 {
		return nil, errors.New("shop: embedded catalog is empty")
	}
	for _, item := range catalogFile.Items {
		if item.ItemID == "" {
			return nil, errors.New("shop: catalog item with empty id")
		}
		c.catalog[item.ItemID] = item
		for _, tag := range item.Tags {
			c.byTag[tag] = append(c.byTag[tag], item.ItemID)
		}
	}
	for tag := range c.byTag {
		sort.Strings(c.byTag[tag])
	}

	var storeFile struct {
		Endpoints map[string]struct {
			Payload struct {
				Data map[string]any `json:"data"`
			} `json:"payload"`
		} `json:"endpoints"`
	}
	if err := decodeAsset("store.json", &storeFile); err != nil {
		return nil, err
	}
	for _, endpoint := range storeFile.Endpoints {
		if endpoint.Payload.Data != nil {
			c.store = endpoint.Payload.Data
			break
		}
	}
	if c.store == nil {
		return nil, errors.New("shop: embedded store snapshot has no get_store_list_4 payload")
	}
	if rawList, ok := c.store["list"].([]any); ok {
		for _, rawClass := range rawList {
			class, ok := rawClass.(map[string]any)
			if !ok {
				continue
			}
			sc := storeClass{ClassID: asString(class["classId"]), Name: asString(class["name"])}
			if items, ok := class["items"].([]any); ok {
				for _, rawItem := range items {
					item, ok := rawItem.(map[string]any)
					if !ok {
						continue
					}
					sc.Items = append(sc.Items, item)
					if id := asString(item["itemId"]); id != "" {
						if _, exists := c.shelfIdx[id]; !exists {
							c.shelfIdx[id] = item
						}
						if numeric := asString(item["id"]); numeric != "" {
							c.numericIDs[numeric] = id
						}
					}
				}
			}
			c.classes = append(c.classes, sc)
		}
	}

	var limitFile struct {
		Packages map[string]map[string]any `json:"packages"`
	}
	if err := decodeAsset("limit_package.json", &limitFile); err != nil {
		return nil, err
	}
	c.packages = limitFile.Packages
	if len(c.packages) == 0 {
		return nil, errors.New("shop: embedded limit packages are empty")
	}

	var privilegeFile struct {
		Endpoints map[string]struct {
			Payload struct {
				Data map[string]any `json:"data"`
			} `json:"payload"`
		} `json:"endpoints"`
	}
	if err := decodeAsset("privilege.json", &privilegeFile); err != nil {
		return nil, err
	}
	for _, endpoint := range privilegeFile.Endpoints {
		if endpoint.Payload.Data != nil {
			c.privilege = endpoint.Payload.Data
			break
		}
	}
	if c.privilege == nil {
		return nil, errors.New("shop: embedded privilege snapshot has no get_jhms_desc payload")
	}

	var exchangeFile struct {
		Entries []ExchangeEntry `json:"entries"`
	}
	if err := decodeAsset("sect_exchange.json", &exchangeFile); err != nil {
		return nil, err
	}
	c.exchange = exchangeFile.Entries
	sort.SliceStable(c.exchange, func(i, j int) bool { return c.exchange[i].ID < c.exchange[j].ID })

	var meritFile struct {
		Tiers map[string]MeritTier `json:"tiers"`
		Goods map[string]MeritGood `json:"goods"`
	}
	if err := decodeAsset("merit_store.json", &meritFile); err != nil {
		return nil, err
	}
	c.meritTiers = meritFile.Tiers
	c.meritGoods = meritFile.Goods
	if len(c.meritTiers) == 0 || len(c.meritGoods) == 0 {
		return nil, errors.New("shop: embedded merit store config is empty")
	}
	for key, good := range c.meritGoods {
		if key != "" && good.ItemID != "" {
			c.numericIDs[key] = good.ItemID
		}
	}

	var prestigeFile struct {
		Goods []PrestigeGood `json:"goods"`
	}
	if err := decodeAsset("prestige_goods.json", &prestigeFile); err != nil {
		return nil, err
	}
	c.prestige = prestigeFile.Goods
	for _, good := range c.prestige {
		if good.ID != "" && good.ItemID != "" {
			c.numericIDs[good.ID] = good.ItemID
		}
	}

	var boxFile struct {
		Boxes []StorageBox `json:"boxes"`
	}
	if err := decodeAsset("storage_boxes.json", &boxFile); err != nil {
		return nil, err
	}
	c.boxes = boxFile.Boxes
	sort.SliceStable(c.boxes, func(i, j int) bool {
		if c.boxes[i].AddCapacity != c.boxes[j].AddCapacity {
			return c.boxes[i].AddCapacity < c.boxes[j].AddCapacity
		}
		return c.boxes[i].ID < c.boxes[j].ID
	})
	if len(c.boxes) == 0 {
		return nil, errors.New("shop: embedded storage boxes are empty")
	}
	return c, nil
}

func decodeAsset(name string, dst any) error {
	raw, err := fs.ReadFile(assetsFS, "assets/"+name)
	if err != nil {
		return fmt.Errorf("shop: reading embedded asset %q: %w", name, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("shop: decoding embedded asset %q: %w", name, err)
	}
	return nil
}

// Item 返回一件商品目录条目。
func (c *Content) Item(itemID string) (CatalogItem, bool) {
	item, ok := c.catalog[strings.TrimSpace(itemID)]
	return item, ok
}

// Pool 返回某个货架池的商品 (已排序, 确定性).
func (c *Content) Pool(tag string) []string {
	if c == nil {
		return nil
	}
	return c.byTag[tag]
}

// Package 返回一件限时礼包配置。
func (c *Content) Package(itemID string) (map[string]any, bool) {
	pkg, ok := c.packages[itemID]
	return pkg, ok
}

// ShelfRow 返回官方元宝商城货架上的原始行。
func (c *Content) ShelfRow(itemID string) (map[string]any, bool) {
	row, ok := c.shelfIdx[itemID]
	return row, ok
}

// itemIDByNumericID 把官方条目 id (数字串) 映射回 itemId。
func (c *Content) itemIDByNumericID(numeric string) string {
	if c == nil {
		return ""
	}
	return c.numericIDs[strings.TrimSpace(numeric)]
}

// Box 按 itemId 查储物箱配置。
func (c *Content) Box(itemID string) (StorageBox, bool) {
	for _, box := range c.boxes {
		if box.ID == itemID {
			return box, true
		}
	}
	return StorageBox{}, false
}

// tierOf 把商品 viewtype 映射成 1..3 档 (面具/挂饰/武学/宝箱比普通道具贵)。
func tierOf(view int) int64 {
	switch view {
	case 1, 2, 4:
		return 2
	case 3:
		return 3
	default:
		return 1
	}
}

// priceOf 给一件商品在某商店里的价格。
//
// 与 fz_api/shop_store.py 的 price_of 同口径:
//   - 黑市/游商/声望: 有真实价 ⇒ 价 × 2 (批发), 否则 100 × 档位;
//   - 功绩 100 / 门派 60 / 续卷 120 × 档位, 其余 100 × 档位。
//
// 官方元宝商城的货架价不在这里算 (见 mallPrice), 因为那是抓包里的 real price。
func (c *Content) priceOf(itemID string, shop ShopKind) int64 {
	item, ok := c.Item(itemID)
	if !ok {
		return 100
	}
	tier := tierOf(item.View)
	switch shop {
	case ShopBlack, ShopTrader, ShopPrestige:
		if item.Price > 0 {
			return maxInt64(1, item.Price*2)
		}
		return maxInt64(1, 100*tier)
	case ShopMatters:
		return maxInt64(1, 120*tier)
	case ShopSect:
		return maxInt64(1, 60*tier)
	case ShopMerit:
		return maxInt64(1, 100*tier)
	default:
		return maxInt64(1, 100*tier)
	}
}

// mallPrice 是元宝商城的成交价: 官方货架价优先, 否则按游商口径推算。
func (c *Content) mallPrice(itemID string) int64 {
	if item, ok := c.Item(itemID); ok && item.Price > 0 {
		return item.Price
	}
	return c.priceOf(itemID, ShopTrader)
}

func asString(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case json.Number:
		return v.String()
	case float64:
		return trimFloat(v)
	case bool:
		if v {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprint(v)
	}
}

func trimFloat(f float64) string {
	if f == float64(int64(f)) {
		return fmt.Sprint(int64(f))
	}
	return fmt.Sprint(f)
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
