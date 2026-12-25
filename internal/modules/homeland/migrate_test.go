package homeland

import (
	"testing"
)

func TestLegacyHomeMigrationRestoresBindingAndMergesMids(t *testing.T) {
	doc := defaultRoleDoc()
	fq := doc["Homeland"].(map[string]any)["fq"].(map[string]any)
	fq["dpId"] = ""
	fq["location"] = ""
	fq["isbind"] = "N"
	fq["mid"] = "1"
	delete(fq, "status")
	uh := doc["_homeland"].(map[string]any)
	uh["on_land"] = map[string]any{
		"dpId": "yangzhou057", "location": "扬州东大街长平六巷1号",
		"mid": "1", "moved_at": int64(1700000000),
	}
	// The client's old save also wrote an extension under a second mid.
	homes := map[string]any{
		"1": map[string]any{
			"furniture": []any{}, "rooms": map[string]any{},
			"affairs": []any{}, "asks": map[string]any{}, "map_extra": map[string]any{},
		},
	}
	uh["homes"] = homes
	second := map[string]any{
		"fq_id":     "yangzhou001",
		"furniture": []any{},
		"rooms": map[string]any{
			"fb319_04": map[string]any{"roomType": "tsfangjian002", "roomname": "新书房"},
		},
		"affairs": []any{}, "asks": map[string]any{}, "map_extra": map[string]any{},
	}
	homes["35"] = second
	env := newTestEnv(t, doc)
	role := env.role(t)
	st, err := loadState(role)
	if err != nil {
		t.Fatalf("loadState: %v", err)
	}
	env.service.migrateLegacyHome(role, st)
	if got := roleHomelandString(role, "fq", "dpId"); got != "yangzhou057" {
		t.Fatalf("migrated dpId = %q, want yangzhou057", got)
	}
	if got := roleHomelandString(role, "fq", "isbind"); got != "Y" {
		t.Fatalf("migrated isbind = %q, want Y", got)
	}
	if got, _ := toInt64(roleHomeland(role)["fq"].(map[string]any)["status"]); got != 1 {
		t.Fatalf("migrated status = %d, want 1", got)
	}
	if st.OnLand == nil || st.OnLand.DPID != "yangzhou057" || st.OnLand.Mid != "1" {
		t.Fatalf("on_land = %+v", st.OnLand)
	}
	if len(st.Homes) != 1 {
		t.Fatalf("split mids were not merged: %v", st.Homes)
	}
	if st.home("1").Rooms["fb319_04"] == nil {
		t.Fatalf("room under old split mid was lost: %v", st.home("1").Rooms)
	}
}

func TestLegacyHomeMigrationSynthesizesOnLandFromFQ(t *testing.T) {
	doc := defaultRoleDoc()
	uh := doc["_homeland"].(map[string]any)
	uh["on_land"] = nil
	fq := doc["Homeland"].(map[string]any)["fq"].(map[string]any)
	fq["dpId"] = "yangzhou057"
	fq["location"] = "扬州东大街长平六巷1号"
	fq["isbind"] = "Y"
	env := newTestEnv(t, doc)
	role := env.role(t)
	st, err := loadState(role)
	if err != nil {
		t.Fatalf("loadState: %v", err)
	}
	env.service.migrateLegacyHome(role, st)
	if st.OnLand == nil || st.OnLand.DPID != "yangzhou057" {
		t.Fatalf("on_land not synthesized: %+v", st.OnLand)
	}
	migratedFQ := roleHomeland(role)["fq"].(map[string]any)
	if got, _ := toInt64(migratedFQ["status"]); got != 1 {
		t.Fatalf("status = %d, want 1", got)
	}
}

func TestLegacyMapshopExtensionRoomsMigrateIntoHome(t *testing.T) {
	doc := defaultRoleDoc()
	doc["_mapshop"] = map[string]any{
		"rooms": map[string]any{
			"1": []any{map[string]any{
				"fjId": "fb319_88", "attr": map[string]any{
					"roomid": "tsfangjian001", "name": "旧扩建房", "left": "fb319_01",
				},
				"upload": []any{[]any{"fb319_01", "right", "fb319_88"}},
			}},
		},
	}
	env := newTestEnv(t, doc)
	role := env.role(t)
	st, err := loadState(role)
	if err != nil {
		t.Fatal(err)
	}
	env.service.migrateLegacyHome(role, st)
	home := st.home(testMid)
	room := home.Rooms["fb319_88"]
	if room == nil || room.Ext != 1 || room.RoomName != "旧扩建房" {
		t.Fatalf("old mapshop extension room not migrated: %+v", room)
	}
	if room.Link["left"] != "fb319_01" || home.Rooms["fb319_01"].Link["right"] != "fb319_88" {
		t.Fatalf("old extension links lost: room=%v parent=%v", room.Link, home.Rooms["fb319_01"])
	}
}

func TestLegacyMapshopBatchMigrationKeepsAllRoomTemplates(t *testing.T) {
	doc := defaultRoleDoc()
	upload := []any{
		[]any{"fb319_01", "right", "fb319_88"},
		[]any{"fb319_88", "right", "fb319_89"},
	}
	doc["_mapshop"] = map[string]any{
		"rooms": map[string]any{
			"1": []any{
				map[string]any{
					"fjId":   "fb319_88",
					"attr":   map[string]any{"roomid": "tsfangjian001", "name": "旧扩建一", "left": "fb319_01"},
					"upload": upload,
				},
				map[string]any{
					"fjId":   "fb319_89",
					"attr":   map[string]any{"roomid": "ptfangjian001", "name": "旧扩建二", "left": "fb319_88"},
					"upload": upload,
				},
			},
		},
	}
	env := newTestEnv(t, doc)
	role := env.role(t)
	st, err := loadState(role)
	if err != nil {
		t.Fatal(err)
	}
	env.service.migrateLegacyHome(role, st)
	home := st.home(testMid)
	first := home.Rooms["fb319_88"]
	second := home.Rooms["fb319_89"]
	if first == nil || first.RoomType != "tsfangjian001" || first.RoomName != "旧扩建一" {
		t.Fatalf("first room template lost: %+v", first)
	}
	if second == nil || second.RoomType != "ptfangjian001" || second.RoomName != "旧扩建二" {
		t.Fatalf("second room was overwritten by a placeholder: %+v", second)
	}
	if first.Link["left"] != "fb319_01" || first.Link["right"] != "fb319_89" {
		t.Fatalf("first room links = %v", first.Link)
	}
	if second.Link["left"] != "fb319_88" {
		t.Fatalf("second room links = %v", second.Link)
	}
}

func TestLegacyHomeMergeOnlySameDeedAndConsumedBranchStaysGone(t *testing.T) {
	doc := defaultRoleDoc()
	uh := doc["_homeland"].(map[string]any)
	uh["homes"] = map[string]any{
		"1": map[string]any{
			"furniture": []any{
				map[string]any{"fid": "keep", "jjId": "zhuozi001", "fjId": "fb319_04", "itype": 0},
				map[string]any{"fid": "gone", "jjId": "zhuozi001", "fjId": "fb319_04", "itype": 0},
			},
			"rooms":   map[string]any{"fb319_04": map[string]any{"roomType": "tsfangjian002", "roomname": "书房"}},
			"affairs": []any{}, "asks": map[string]any{}, "map_extra": map[string]any{}, "fq_id": "yangzhou001",
		},
		"35": map[string]any{
			"furniture": []any{
				map[string]any{"fid": "gone", "jjId": "zhuozi001", "fjId": "fb319_04", "itype": 0},
				map[string]any{"fid": "from35", "jjId": "zhuozi001", "fjId": "fb319_04", "itype": 0},
			},
			"rooms":   map[string]any{"fb319_05": map[string]any{"roomType": "tsfangjian002", "roomname": "扩建"}},
			"affairs": []any{}, "asks": map[string]any{}, "map_extra": map[string]any{}, "fq_id": "yangzhou001",
		},
		"36": map[string]any{
			"furniture": []any{map[string]any{"fid": "other", "jjId": "zhuozi001", "fjId": "fb329_01", "itype": 0}},
			"rooms":     map[string]any{"fb329_01": map[string]any{"roomType": "tsfangjian002"}},
			"affairs":   []any{}, "asks": map[string]any{}, "map_extra": map[string]any{}, "fq_id": "yangzhou002",
		},
	}
	env := newTestEnv(t, doc)
	role := env.role(t)
	st, err := loadState(role)
	if err != nil {
		t.Fatal(err)
	}
	env.service.migrateLegacyHome(role, st)
	if st.Homes["35"] != nil || st.ConsumedMids["35"] != "1" {
		t.Fatalf("source branch not consumed: homes=%v consumed=%v", st.Homes, st.ConsumedMids)
	}
	if st.Homes["36"] == nil {
		t.Fatalf("different deed branch was merged: %v", st.Homes)
	}
	if st.home("1").findFurniture("from35") == nil {
		t.Fatalf("same-deed furniture was not merged: %+v", st.home("1").Furniture)
	}
	// Simulate deleting a furniture and persisting/reloading. The consumed
	// source must not be decoded from raw homes again.
	st.home("1").removeFurniture("gone")
	if err := saveState(role, st); err != nil {
		t.Fatal(err)
	}
	reloaded, err := loadState(role)
	if err != nil {
		t.Fatal(err)
	}
	env.service.migrateLegacyHome(role, reloaded)
	if reloaded.Homes["35"] != nil {
		t.Fatalf("consumed branch resurrected from raw homes: %v", reloaded.Homes)
	}
	if reloaded.home("1").findFurniture("gone") != nil {
		t.Fatalf("deleted furniture was resurrected after reload")
	}
	if reloaded.home("1").findFurniture("from35") == nil || reloaded.Homes["36"] == nil {
		t.Fatalf("valid state lost after reload: %+v", reloaded.Homes)
	}
}

func TestLegacyHomeKeepsExistingMidAndSkipsDifferentDeedBranch(t *testing.T) {
	doc := defaultRoleDoc()
	fq := doc["Homeland"].(map[string]any)["fq"].(map[string]any)
	fq["mid"] = "1001"
	fq["fqId"] = "yangzhou001"
	uh := doc["_homeland"].(map[string]any)
	uh["homes"] = map[string]any{
		"35": map[string]any{
			"fq_id":     "yangzhou002",
			"rooms":     map[string]any{"fb319_04": map[string]any{"roomType": "tsfangjian002"}},
			"furniture": []any{map[string]any{"fid": "other", "jjId": "zhuozi001", "fjId": "fb319_04", "itype": 0}},
			"affairs":   []any{}, "asks": map[string]any{}, "map_extra": map[string]any{},
		},
	}
	env := newTestEnv(t, doc)
	role := env.role(t)
	st, err := loadState(role)
	if err != nil {
		t.Fatal(err)
	}
	env.service.migrateLegacyHome(role, st)
	if got := roleHomelandString(role, "fq", "mid"); got != "1001" {
		t.Fatalf("existing fq.mid was overwritten by unique old branch: %q", got)
	}
	if st.Homes["35"] == nil || st.Homes["35"].FQID != "yangzhou002" {
		t.Fatalf("different deed branch was mutated or consumed: %+v", st.Homes)
	}
	if st.ConsumedMids["35"] != "" {
		t.Fatalf("different deed branch was marked consumed: %v", st.ConsumedMids)
	}
}

func TestLegacyHomeSharedLayoutWithoutFQIDIsNotMerged(t *testing.T) {
	doc := defaultRoleDoc()
	uh := doc["_homeland"].(map[string]any)
	uh["homes"] = map[string]any{
		"1": map[string]any{
			"fq_id": "yangzhou001", "furniture": []any{},
			"rooms":   map[string]any{"fb319_01": map[string]any{"roomType": "tsfangjian002"}},
			"affairs": []any{}, "asks": map[string]any{}, "map_extra": map[string]any{},
		},
		"35": map[string]any{
			// Same ids as the shared huxing001 layout, but no explicit deed id.
			"furniture": []any{map[string]any{"fid": "shared", "jjId": "zhuozi001", "fjId": "fb319_04", "itype": 0}},
			"rooms":     map[string]any{"fb319_04": map[string]any{"roomType": "tsfangjian002"}},
			"affairs":   []any{}, "asks": map[string]any{}, "map_extra": map[string]any{},
		},
	}
	env := newTestEnv(t, doc)
	role := env.role(t)
	st, err := loadState(role)
	if err != nil {
		t.Fatal(err)
	}
	env.service.migrateLegacyHome(role, st)
	if st.Homes["35"] == nil {
		t.Fatalf("shared-layout branch without deed id was merged blindly")
	}
	if st.ConsumedMids["35"] != "" {
		t.Fatalf("shared-layout branch was marked consumed")
	}
	if st.home("1").findFurniture("shared") != nil {
		t.Fatalf("shared-layout branch furniture leaked into current home")
	}
}

func TestLegacyBuiltinFurnitureWithoutFlagsIsRepaired(t *testing.T) {
	doc := defaultRoleDoc()
	fq := doc["Homeland"].(map[string]any)["fq"].(map[string]any)
	fq["mid"] = "1"
	fq["status"] = int64(1)
	homes := map[string]any{
		"1": map[string]any{
			"furniture": []any{
				map[string]any{"fid": "1", "jjId": "chuang001", "fjId": "fb319_04", "paid": false},
			},
			"rooms": map[string]any{}, "affairs": []any{},
			"asks": map[string]any{}, "map_extra": map[string]any{},
		},
	}
	doc["_homeland"].(map[string]any)["homes"] = homes
	env := newTestEnv(t, doc)
	role := env.role(t)
	st, err := loadState(role)
	if err != nil {
		t.Fatalf("loadState: %v", err)
	}
	env.service.migrateLegacyHome(role, st)
	home := st.home("1")
	if len(home.Furniture) != 1 {
		t.Fatalf("furniture = %+v", home.Furniture)
	}
	rec := home.Furniture[0]
	if !rec.Builtin || !home.FurnBuiltin[rec.FID] {
		t.Fatalf("legacy builtin not marked: rec=%+v furnBuiltin=%v", rec, home.FurnBuiltin)
	}
}
