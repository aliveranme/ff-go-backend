package shop

import (
	"testing"
)

// 内容层与货架抽签的单元测试 (不依赖数据库)。

func TestContentAssetsAreConsistent(t *testing.T) {
	content, err := loadContent()
	if err != nil {
		t.Fatalf("loadContent() error = %v", err)
	}

	for _, tag := range []string{tagBlack, tagTrader, tagMingbi, tagSect, tagDevote, tagMatters, tagMask, tagStore, tagLimit, tagPrestige, tagMerit} {
		if pool := content.Pool(tag); len(pool) == 0 {
			t.Errorf("pool %q is empty", tag)
		}
	}
	for _, itemID := range content.Pool(tagStore) {
		row, ok := content.ShelfRow(itemID)
		if !ok {
			t.Errorf("store item %q has no official shelf row", itemID)
			continue
		}
		if got := content.mallPrice(itemID); got <= 0 {
			t.Errorf("mall price for %q = %d, want positive", itemID, got)
		}
		// 官方 0 价货架行 (新手礼包/实名礼) 不免费发放, 退到目录推算价。
		if shelfPrice := intAt(row, "price"); shelfPrice > 0 && shelfPrice != content.mallPrice(itemID) {
			t.Errorf("mall price for %q = %d, shelf price = %d",
				itemID, content.mallPrice(itemID), shelfPrice)
		}
	}
	for itemID, pkg := range content.packages {
		if _, err := packageGrants(pkg); err != nil {
			t.Errorf("package %q contents: %v", itemID, err)
		}
		if intAt(pkg, "limit_num") <= 0 {
			t.Errorf("package %q limit_num = %d, want positive", itemID, intAt(pkg, "limit_num"))
		}
	}

	if len(content.exchange) == 0 {
		t.Fatal("exchange config is empty")
	}
	for _, entry := range content.exchange {
		if asString(entry.Cost[0]) == "" || asString(entry.Goods[0]) == "" {
			t.Errorf("exchange entry %q has empty currency", entry.ID)
		}
		if entry.Stock <= 0 {
			t.Errorf("exchange entry %q stock = %d, want positive", entry.ID, entry.Stock)
		}
	}

	if len(content.meritTiers) == 0 {
		t.Fatal("merit tiers are empty")
	}
	for tierKey, tier := range content.meritTiers {
		if got := len(pickMeritTier(content, tier)); got == 0 {
			t.Errorf("merit tier %q resolves no goods", tierKey)
		}
	}
	if len(content.boxes) != 13 {
		t.Errorf("storage boxes = %d, want 13", len(content.boxes))
	}
	for i := 1; i < len(content.boxes); i++ {
		if content.boxes[i-1].AddCapacity > content.boxes[i].AddCapacity {
			t.Errorf("storage boxes not sorted by capacity: %v", content.boxes)
			break
		}
	}
	if len(content.prestige) == 0 {
		t.Error("prestige goods are empty")
	}
}

func pickMeritTier(content *Content, tier MeritTier) []string {
	service := &Service{content: content}
	return service.meritPick(tier, "test-seed")
}

func TestPriceRules(t *testing.T) {
	content, err := loadContent()
	if err != nil {
		t.Fatalf("loadContent() error = %v", err)
	}

	cases := []struct {
		name   string
		itemID string
		shop   ShopKind
		want   int64
	}{
		// 官方货架价 50 (洗颜水, viewtype 0) ⇒ 黑市/游商按批发价 ×2。
		{name: "black doubles official price", itemID: "xiyanshui", shop: ShopBlack, want: 100},
		{name: "trader doubles official price", itemID: "xiyanshui", shop: ShopTrader, want: 100},
		{name: "merit uses tier base", itemID: "xiyanshui", shop: ShopMerit, want: 100},
		{name: "sect uses tier base", itemID: "xiyanshui", shop: ShopSect, want: 60},
		{name: "matters uses tier base", itemID: "xiyanshui", shop: ShopMatters, want: 120},
		{name: "mask flat base", itemID: "cailiao200_01", shop: ShopMask, want: 100},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := content.priceOf(testCase.itemID, testCase.shop); got != testCase.want {
				t.Fatalf("priceOf(%s, %s) = %d, want %d",
					testCase.itemID, testCase.shop, got, testCase.want)
			}
		})
	}

	// 档位: viewtype 1..2 → 2 档, 3 → 3 档。
	if got := tierOf(1); got != 2 {
		t.Errorf("tierOf(1) = %d, want 2", got)
	}
	if got := tierOf(3); got != 3 {
		t.Errorf("tierOf(3) = %d, want 3", got)
	}
	if got := tierOf(0); got != 1 {
		t.Errorf("tierOf(0) = %d, want 1", got)
	}
}

func TestPickKeysIsDeterministicAndUnique(t *testing.T) {
	pool := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"}

	first := pickKeys("scope|20261222", pool, 6, 0)
	second := pickKeys("scope|20261222", pool, 6, 0)
	if len(first) != 6 {
		t.Fatalf("pick size = %d, want 6", len(first))
	}
	for i := range first {
		if first[i] != second[i] {
			t.Fatalf("pick is not deterministic: %v vs %v", first, second)
		}
	}
	seen := make(map[string]struct{}, len(first))
	for _, item := range first {
		if _, duplicate := seen[item]; duplicate {
			t.Fatalf("duplicate item %q in %v", item, first)
		}
		seen[item] = struct{}{}
	}

	rotated := pickKeys("scope|20261222", pool, 6, 1)
	if len(rotated) != 6 {
		t.Fatalf("rotated pick size = %d, want 6", len(rotated))
	}

	// 池子比需求小时返回全池。
	all := pickKeys("small", []string{"x", "y"}, 5, 0)
	if len(all) != 2 {
		t.Fatalf("small pool pick = %v, want 2 items", all)
	}
}

func TestResolveItemID(t *testing.T) {
	content, err := loadContent()
	if err != nil {
		t.Fatalf("loadContent() error = %v", err)
	}
	service := &Service{content: content}

	if _, err := service.resolveItemID("xiyanshui"); err != nil {
		t.Fatalf("resolveItemID(xiyanshui) error = %v", err)
	}
	if _, err := service.resolveItemID(""); err == nil {
		t.Fatal("resolveItemID(\"\") = nil error, want ErrInvalidRequest")
	}
	if _, err := service.resolveItemID("no-such-goods"); err == nil {
		t.Fatal("resolveItemID(no-such-goods) = nil error, want ErrUnknownItem")
	}
}
