package inheritskin

import (
	"sync"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

func TestThemeListSeedsDefaultTheme(t *testing.T) {
	env := newTestEnv(t)
	data := mustData(t, env.call(t, "GET", pathThemeList, nil))
	if intAt(data, "canghuangling") != 1000 {
		t.Fatalf("canghuangling = %v, want 1000", data["canghuangling"])
	}
	if used, _ := data["usedUiId"].(string); used != "default" {
		t.Fatalf("usedUiId = %v, want default", data["usedUiId"])
	}
	themes := listOf(t, data["list"])
	if len(themes) != 8 {
		t.Fatalf("theme list = %d entries, want 8", len(themes))
	}
	defaults := 0
	for _, theme := range themes {
		if theme["uiId"] == "default" {
			defaults++
			if intAt(theme, "isBuy") != 1 {
				t.Fatalf("default theme isBuy = %v, want 1", theme["isBuy"])
			}
		}
	}
	if defaults != 1 {
		t.Fatalf("default theme rows = %d, want 1", defaults)
	}
}

func TestBuyAndUseTheme(t *testing.T) {
	env := newTestEnv(t)

	bought := mustData(t, env.call(t, "GET", testPath(pathBuyTheme, "uijiemian1"), nil))
	if intAt(bought, "remove") != 30 {
		t.Fatalf("remove = %v, want 30", bought["remove"])
	}
	if got := env.role(t, testUserID).Currency(themeCurrency); got != 970 {
		t.Fatalf("canghuangling = %d, want 970", got)
	}

	// 重复购买被拒, 余额不再变化。
	mustErr(t, env.call(t, "GET", testPath(pathBuyTheme, "uijiemian1"), nil), 1, "已拥有")
	if got := env.role(t, testUserID).Currency(themeCurrency); got != 970 {
		t.Fatalf("canghuangling after duplicate = %d, want 970", got)
	}

	// 目录外的 uiId。
	mustErr(t, env.call(t, "GET", testPath(pathBuyTheme, "nope"), nil), 1, "参数异常")

	// 使用: 0 成功, 再用 errcode 2, 未拥有 errcode 1。
	mustData(t, env.call(t, "GET", testPath(pathUseTheme, "uijiemian1"), nil))
	mustErr(t, env.call(t, "GET", testPath(pathUseTheme, "uijiemian1"), nil), 2, "已在使用中")
	mustErr(t, env.call(t, "GET", testPath(pathUseTheme, "uijiemian2"), nil), 1, "未拥有")

	list := mustData(t, env.call(t, "GET", pathThemeList, nil))
	if used, _ := list["usedUiId"].(string); used != "uijiemian1" {
		t.Fatalf("usedUiId = %v, want uijiemian1", list["usedUiId"])
	}
	for _, theme := range listOf(t, list["list"]) {
		if theme["uiId"] == "uijiemian1" && intAt(theme, "isBuy") != 1 {
			t.Fatalf("owned theme isBuy = %v, want 1", theme["isBuy"])
		}
	}
}

func TestBuyThemeInsufficientCurrency(t *testing.T) {
	env := newTestEnv(t)
	env.mutateRole(t, func(role *roledata.Role) {
		role.SetInt(themeCurrency, 10)
	})
	mustErr(t, env.call(t, "GET", testPath(pathBuyTheme, "uijiemian1"), nil), 1, "苍黄令不足支付")

	// 扣款失败后不留皮肤 (补偿删除)。
	owned, _, err := env.module.Service().themeState(t.Context(), testAccount)
	if err != nil {
		t.Fatalf("themeState() error = %v", err)
	}
	if _, ok := owned["uijiemian1"]; ok {
		t.Fatal("uijiemian1 was granted without payment")
	}
	if got := env.role(t, testUserID).Currency(themeCurrency); got != 10 {
		t.Fatalf("canghuangling = %d, want 10", got)
	}
}

func TestBuyThemeConcurrent(t *testing.T) {
	env := newTestEnv(t)
	service := env.module.Service()

	const racers = 8
	var wg sync.WaitGroup
	results := make([]error, racers)
	wg.Add(racers)
	for i := range racers {
		go func(index int) {
			defer wg.Done()
			_, results[index] = service.BuyUITheme(t.Context(), testAccount, testUserID, "uijiemian3")
		}(i)
	}
	wg.Wait()

	successes := 0
	for _, err := range results {
		if err == nil {
			successes++
			continue
		}
		if business, ok := asBusiness(err); !ok || business.Code != 1 {
			t.Fatalf("concurrent buy error = %v, want errcode 1", err)
		}
	}
	if successes != 1 {
		t.Fatalf("successful buys = %d, want 1", successes)
	}
	if got := env.role(t, testUserID).Currency(themeCurrency); got != 970 {
		t.Fatalf("canghuangling = %d, want 970 (charged once)", got)
	}
}
