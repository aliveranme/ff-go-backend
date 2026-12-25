package homeland

import (
	"net/http"
	"testing"
)

func TestExtensionRoomPersistsLinksAndChargesServerPrice(t *testing.T) {
	env := newTestEnv(t, nil)
	before := env.role(t).Currency("yinpiao")
	resp := mustData(t, env.call(t, http.MethodPost, "/api/v5/extension_room", map[string]any{
		"mid":   testMid,
		"point": 1, // client-supplied cheap price must be ignored
		"attr": []any{map[string]any{
			"fjId": "fb319_99", "roomid": "tsfangjian001", "name": "新书房",
			"roomdsc": "扩建的新房间", "furniturelimit": 4, "left": "fb319_01",
		}},
		"upload": []any{[]any{"fb319_01", "right", "fb319_99"}},
	}))
	if got := intAt(resp, "remove_point"); got != enlargeRoomPrice {
		t.Fatalf("remove_point = %d, want %d", got, enlargeRoomPrice)
	}
	if got := env.role(t).Currency("yinpiao"); got != before-enlargeRoomPrice {
		t.Fatalf("yinpiao = %d, want %d", got, before-enlargeRoomPrice)
	}
	st, err := loadState(env.role(t))
	if err != nil {
		t.Fatal(err)
	}
	home := st.home(testMid)
	if room := home.Rooms["fb319_99"]; room == nil || room.Ext != 1 || room.Link["left"] != "fb319_01" {
		t.Fatalf("new room not persisted: %+v", room)
	}
	if parent := home.Rooms["fb319_01"]; parent == nil || parent.Link["right"] != "fb319_99" {
		t.Fatalf("parent link not persisted: %+v", parent)
	}
	rooms := env.service.houseRooms(env.role(t), st, testMid)
	seen := false
	for _, room := range rooms {
		if room.FjID == "fb319_99" {
			seen = true
			if room.Link("left") != "fb319_01" {
				t.Fatalf("room link not exposed: %+v", room.Links)
			}
		}
	}
	if !seen {
		t.Fatalf("extended room missing from effective rooms: %+v", rooms)
	}
}

func TestExtensionRoomRejectsOccupiedDirectionAndRollsBack(t *testing.T) {
	env := newTestEnv(t, nil)
	before := env.role(t).Currency("yinpiao")
	// fb319_01 already has up=fb319_02 in the house layout.
	code, _ := mustFail(t, env.call(t, http.MethodPost, "/api/v5/extension_room", map[string]any{
		"mid": testMid,
		"attr": []any{map[string]any{
			"fjId": "fb319_100", "roomid": "tsfangjian001", "name": "冲突房", "down": "fb319_01",
		}},
		"upload": []any{[]any{"fb319_01", "up", "fb319_100"}},
	}))
	if code != 1 {
		t.Fatalf("errcode = %d, want 1", code)
	}
	if got := env.role(t).Currency("yinpiao"); got != before {
		t.Fatalf("failed extension charged yinpiao: %d -> %d", before, got)
	}
	st, _ := loadState(env.role(t))
	if st.home(testMid).Rooms["fb319_100"] != nil {
		t.Fatalf("failed extension persisted a room")
	}
}
