package homeland

import (
	"strconv"
	"sort"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// migrateLegacyHome repairs old saves that predate on_land / numeric fq.status
// or that can have several home snapshots under different mids. It runs on
// read/update paths; the next role update persists the repaired document.
func (s *Service) migrateLegacyHome(role *roledata.Role, st *state) {
	if role == nil || st == nil {
		return
	}
	doc, _ := role.Doc["Homeland"].(map[string]any)
	fq, _ := doc["fq"].(map[string]any)
	if fq == nil {
		fq = map[string]any{}
	}
	hasState := st.OnLand != nil || len(st.Homes) > 0 || len(st.Owned) > 0
	if len(fq) == 0 && !hasState {
		return
	}

	// Pick one canonical mid. Older saves can hold the same deed under a
	// client map mid and a server-generated mid (docs/113). Merge those
	// snapshots into the canonical one so rooms and furniture never vanish
	// after re-entering the home.
	mid := strings.TrimSpace(valueString(fq["mid"]))
	fqMid := mid
	// An existing deed mid is authoritative even before its home row exists.
	// Never replace it with a unique old branch from another deed.
	if mid == "" && st.OnLand != nil && strings.TrimSpace(st.OnLand.Mid) != "" {
		mid = strings.TrimSpace(st.OnLand.Mid)
	}
	if mid == "" && len(st.Homes) == 1 {
		for key := range st.Homes {
			mid = key
		}
	}
	if mid == "" && len(st.Homes) > 0 {
		keys := make([]string, 0, len(st.Homes))
		for key := range st.Homes {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		mid = keys[0]
	}
	currentFQ := strings.TrimSpace(roleFQID(role))
	if mid != "" && fqMid == "" && strings.TrimSpace(valueString(fq["mid"])) != mid {
		if n, err := strconv.ParseInt(mid, 10, 64); err == nil && n >= 0 {
			fq["mid"] = n
		} else {
			fq["mid"] = mid
		}
	}
	if mid != "" && strings.TrimSpace(valueString(fq["mid"])) == mid {
		if n, err := strconv.ParseInt(mid, 10, 64); err == nil && n >= 0 {
			fq["mid"] = n
		}
	}
	if mid != "" && len(st.Homes) > 1 {
		dst := st.home(mid)
		for key, src := range st.Homes {
			if key == mid || src == nil {
				continue
			}
			// Already-consumed branches stay gone even if an old raw copy
			// reappears in a stale save upload.
			if _, consumed := st.ConsumedMids[key]; consumed {
				delete(st.Homes, key)
				continue
			}
			if currentFQ != "" && s.homeHasDeedEvidence(st, key, currentFQ) {
				mergeHomeState(dst, src)
				if st.ConsumedMids == nil {
					st.ConsumedMids = map[string]string{}
				}
				st.ConsumedMids[key] = mid
				delete(st.Homes, key)
			}
		}
	}
	if mid != "" && currentFQ != "" {
		if target := st.Homes[mid]; target != nil && target.FQID == "" {
			// Only stamp the current deed on the authoritative existing fq.mid,
			// an explicitly matching row, or an empty target. A unique branch
			// of unknown deed must not be relabelled as the current house.
			stamp := fqMid != "" && mid == fqMid
			if st.OnLand != nil && strings.TrimSpace(st.OnLand.Mid) == mid {
				stamp = true
			}
			if !stamp {
				stamp = s.homeHasDeedEvidence(st, mid, currentFQ) || (len(target.Rooms) == 0 && len(target.Furniture) == 0)
			}
			if stamp {
				target.FQID = currentFQ
			}
		}
	}
	// Old mapshop.extension_room stored rooms in _mapshop.rooms[mid], outside
	// the home ledger, so expansions vanished on re-entry. Merge them into the
	// canonical home once.
	migrateOldMapshopRooms(role, st, mid)

	// The on_land row is authoritative for a bound home (docs/54). For old
	// saves that only wrote fq.dpId, synthesize it so world-map, tax and
	// moving all use the same source.
	dpID := ""
	location := ""
	if st.OnLand != nil && strings.TrimSpace(st.OnLand.DPID) != "" {
		dpID = strings.TrimSpace(st.OnLand.DPID)
		location = st.OnLand.Location
	}
	if dpID == "" {
		dpID = strings.TrimSpace(valueString(fq["dpId"]))
		location = valueString(fq["location"])
	}
	if dpID == "" && len(st.Owned) == 1 && strings.EqualFold(valueString(fq["isbind"]), "Y") {
		// status=1 alone only means the village house is reachable; it is not
		// proof that an owned deed was already moved into.
		dpID = strings.TrimSpace(st.Owned[0])
	}
	if dpID == "" && strings.TrimSpace(location) != "" {
		for _, land := range s.content.lands {
			full := land.Place + land.Name
			if full == "" {
				continue
			}
			if location == full || (land.Place != "" && land.Name != "" &&
				strings.Contains(location, land.Place) && strings.Contains(location, land.Name)) {
				dpID = land.DPID
				location = full
				break
			}
		}
	}
	if dpID != "" {
		if _, ok := s.content.LandByID(dpID); ok {
			land, _ := s.content.LandByID(dpID)
			if strings.TrimSpace(location) == "" {
				location = land.Place + land.Name
			}
			if st.OnLand == nil {
				st.OnLand = &onLand{DPID: dpID, Location: location, Mid: mid}
				if v, ok := toInt64(fq["moved_at"]); ok {
					st.OnLand.MovedAt = v
				}
			} else {
				if st.OnLand.DPID == "" {
					st.OnLand.DPID = dpID
				}
				if st.OnLand.Location == "" {
					st.OnLand.Location = location
				}
				if st.OnLand.Mid == "" {
					st.OnLand.Mid = mid
				}
				dpID = st.OnLand.DPID
				if st.OnLand.Location != "" {
					location = st.OnLand.Location
				}
			}
			if strings.TrimSpace(valueString(fq["dpId"])) != dpID {
				fq["dpId"] = dpID
			}
			if strings.TrimSpace(valueString(fq["location"])) != location {
				fq["location"] = location
			}
			fq["isbind"] = "Y"
			fq["status"] = int64(1)
			// 已入住的地皮属于当前住所, 不应留在可回收的暂存列表里
			// (MoveHomeLand 对当前地块同样执行 removeString(st.Owned, dpID))。
			if st.OnLand != nil && st.OnLand.DPID != "" {
				st.Owned = removeString(st.Owned, st.OnLand.DPID)
			}
		}
	} else {
		// Unbound village homes are still valid homes; keep the "回家"
		// entry usable instead of trapping the player outside.
		if strings.TrimSpace(valueString(fq["fqId"])) != "" || strings.TrimSpace(valueString(fq["mid"])) != "" {
			fq["status"] = int64(1)
		} else if _, ok := fq["status"]; !ok {
			fq["status"] = int64(0)
		}
		if strings.EqualFold(valueString(fq["isbind"]), "Y") && strings.TrimSpace(valueString(fq["dpId"])) == "" {
			fq["isbind"] = "N"
		}
	}
	if len(fq) > 0 {
		if doc == nil {
			doc = map[string]any{}
		}
		doc["fq"] = fq
		role.Doc["Homeland"] = doc
	}
	s.markLegacyBuiltinFurniture(role, st)
}

// markLegacyBuiltinFurniture repairs old saves that stored initial furniture
// without the builtin flag / furn_builtin entry. A room's neizhiitem without
// furn_paid evidence is an uncollectible/initial fixture.
func (s *Service) markLegacyBuiltinFurniture(role *roledata.Role, st *state) {
	if role == nil || st == nil {
		return
	}
	fqID := roleFQID(role)
	layout, ok := s.content.House(fqID)
	if !ok {
		return
	}
	for _, home := range st.Homes {
		if home == nil {
			continue
		}
		roomTypes := map[string]string{}
		for _, room := range layout.Rooms {
			roomTypes[room.FjID] = room.RoomType
		}
		for rid, room := range home.Rooms {
			if room == nil {
				continue
			}
			if strings.TrimSpace(room.RoomType) != "" {
				roomTypes[rid] = strings.TrimSpace(room.RoomType)
			}
		}
		for i := range home.Furniture {
			record := &home.Furniture[i]
			if record.Builtin || home.FurnBuiltin[record.FID] {
				continue
			}
			if _, paidKnown := home.FurnPaid[record.FID]; paidKnown {
				continue
			}
			roomType := roomTypes[record.FjID]
			if roomType == "" {
				continue
			}
			if containsString(s.builtinItems(roomType), record.JJID) {
				record.Builtin = true
				if home.FurnBuiltin == nil {
					home.FurnBuiltin = map[string]bool{}
				}
				home.FurnBuiltin[record.FID] = true
			}
		}
	}
}

func intEQ(v any, want int64) bool {
	n, ok := toInt64(v)
	return ok && n == want
}

// mergeHomeState unions two snapshots of the same deed. Existing values in
// dst win; src fills empty rooms, furniture, affairs and bookkeeping maps.
func mergeHomeState(dst, src *homeState) {
	if dst == nil || src == nil {
		return
	}
	seenFID := map[string]struct{}{}
	for _, f := range dst.Furniture {
		seenFID[f.FID] = struct{}{}
	}
	for _, f := range src.Furniture {
		if _, ok := seenFID[f.FID]; ok {
			continue
		}
		dst.Furniture = append(dst.Furniture, f)
		seenFID[f.FID] = struct{}{}
	}
	if dst.Rooms == nil {
		dst.Rooms = map[string]*roomState{}
	}
	for rid, room := range src.Rooms {
		if room == nil {
			continue
		}
		existing := dst.Rooms[rid]
		if existing == nil {
			cp := *room
			cp.Attrs = copyAnyMap(room.Attrs)
			dst.Rooms[rid] = &cp
			continue
		}
		if existing.RoomType == "" {
			existing.RoomType = room.RoomType
		}
		if existing.RoomName == "" {
			existing.RoomName = room.RoomName
		}
		if existing.RoomDSC == "" {
			existing.RoomDSC = room.RoomDSC
		}
		if existing.Desc == "" {
			existing.Desc = room.Desc
		}
		if existing.DSC == "" {
			existing.DSC = room.DSC
		}
		if existing.IsDeleted == "" {
			existing.IsDeleted = room.IsDeleted
		}
		if existing.FurnitureLimit == 0 {
			existing.FurnitureLimit = room.FurnitureLimit
		}
		if existing.Ext == 0 {
			existing.Ext = room.Ext
		}
		if existing.Link == nil {
			existing.Link = map[string]string{}
		}
		for k, v := range room.Link {
			if _, ok := existing.Link[k]; !ok {
				existing.Link[k] = v
			}
		}
		if existing.Attrs == nil {
			existing.Attrs = map[string]any{}
		}
		for k, v := range room.Attrs {
			if _, ok := existing.Attrs[k]; !ok {
				existing.Attrs[k] = v
			}
		}
	}
	seenAffair := map[int64]struct{}{}
	for _, a := range dst.Affairs {
		if a != nil {
			seenAffair[a.ID] = struct{}{}
		}
	}
	for _, a := range src.Affairs {
		if a == nil {
			continue
		}
		if _, ok := seenAffair[a.ID]; !ok {
			dst.Affairs = append(dst.Affairs, a)
		}
	}
	dst.Special = appendUnique(dst.Special, src.Special...)
	if dst.IsChangeName == "" {
		dst.IsChangeName = src.IsChangeName
	}
	if dst.MapExtra == nil {
		dst.MapExtra = map[string]any{}
	}
	for k, v := range src.MapExtra {
		if _, ok := dst.MapExtra[k]; !ok {
			dst.MapExtra[k] = v
		}
	}
	if dst.Asks == nil {
		dst.Asks = map[string]*ask{}
	}
	for k, v := range src.Asks {
		if _, ok := dst.Asks[k]; !ok {
			dst.Asks[k] = v
		}
	}
	if dst.Paid == nil {
		dst.Paid = map[string]int64{}
	}
	for k, v := range src.Paid {
		if _, ok := dst.Paid[k]; !ok {
			dst.Paid[k] = v
		}
	}
	if dst.FurnPaid == nil {
		dst.FurnPaid = map[string]bool{}
	}
	for k, v := range src.FurnPaid {
		if _, ok := dst.FurnPaid[k]; !ok {
			dst.FurnPaid[k] = v
		}
	}
	if dst.FurnBuiltin == nil {
		dst.FurnBuiltin = map[string]bool{}
	}
	for k, v := range src.FurnBuiltin {
		if _, ok := dst.FurnBuiltin[k]; !ok {
			dst.FurnBuiltin[k] = v
		}
	}
	if dst.BuiltinRemoved == nil {
		dst.BuiltinRemoved = map[string]int64{}
	}
	for k, v := range src.BuiltinRemoved {
		if _, ok := dst.BuiltinRemoved[k]; !ok {
			dst.BuiltinRemoved[k] = v
		}
	}
	if dst.PrUpdate == nil {
		dst.PrUpdate = map[string]string{}
	}
	for k, v := range src.PrUpdate {
		if _, ok := dst.PrUpdate[k]; !ok {
			dst.PrUpdate[k] = v
		}
	}
}

func copyAnyMap(src map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range src {
		out[k] = v
	}
	return out
}

func appendUnique(dst []string, values ...string) []string {
	seen := map[string]struct{}{}
	for _, v := range dst {
		seen[v] = struct{}{}
	}
	for _, v := range values {
		if _, ok := seen[v]; ok {
			continue
		}
		dst = append(dst, v)
		seen[v] = struct{}{}
	}
	return dst
}

// homeHasDeedEvidence guards multi-mid merging. A branch may only merge into
// the current home when it names the same fqId or its room ids prove it belongs
// to the current fq layout. Unknown branches are left untouched.
func (s *Service) homeHasDeedEvidence(st *state, mid, currentFQ string) bool {
	if st == nil || currentFQ == "" {
		return false
	}
	home := st.Homes[mid]
	if home == nil {
		return false
	}
	// Layout ids are shared by many deeds, so rooms alone cannot prove deed
	// identity. Require an explicit fqId/fq_id match.
	if strings.TrimSpace(home.FQID) != "" {
		return strings.TrimSpace(home.FQID) == currentFQ
	}
	if rawHomes, ok := st.raw["homes"].(map[string]any); ok {
		if rawHome, ok := rawHomes[mid].(map[string]any); ok {
			for _, key := range []string{"fq_id", "fqId", "fqid"} {
				if v := strings.TrimSpace(valueString(rawHome[key])); v != "" {
					return v == currentFQ
				}
			}
		}
	}
	return false
}

func migrateOldMapshopRooms(role *roledata.Role, st *state, mid string) {
	if role == nil || st == nil {
		return
	}
	doc, _ := role.Doc["_mapshop"].(map[string]any)
	roomsRaw, _ := doc["rooms"].(map[string]any)
	if len(roomsRaw) == 0 {
		return
	}
	home := st.home(mid)
	if home.Rooms == nil {
		home.Rooms = map[string]*roomState{}
	}
	for oldMid, rawList := range roomsRaw {
		rows, _ := rawList.([]any)
		if len(rows) == 0 {
			continue
		}
		// Only migrate rows from the canonical home or the client's old map
		// mid. Older saves usually have a single rooms key.
		if oldMid != mid && len(roomsRaw) > 1 {
			continue
		}
		type oldRecord struct {
			fjID   string
			attr   map[string]any
			upload []any
		}
		records := make([]oldRecord, 0, len(rows))
		for _, raw := range rows {
			record, _ := raw.(map[string]any)
			if record == nil {
				continue
			}
			fjID := strings.TrimSpace(valueString(record["fjId"]))
			if fjID == "" {
				continue
			}
			attr, _ := record["attr"].(map[string]any)
			upload, _ := record["upload"].([]any)
			records = append(records, oldRecord{fjID: fjID, attr: attr, upload: upload})
		}
		// Phase 1: materialize every real room before touching links. The old
		// mapshop request attached the whole batch to every record, so linking
		// while iterating created an empty placeholder for a later child and
		// then skipped its actual template.
		for _, rec := range records {
			existing := home.Rooms[rec.fjID]
			if existing != nil && (existing.Ext != 0 || strings.TrimSpace(existing.RoomType) != "") {
				continue
			}
			room := home.room(rec.fjID)
			room.Ext = 1
			room.RoomType = firstNonEmpty(valueString(rec.attr["roomid"]), valueString(rec.attr["roomType"]), "tsfangjian001")
			room.RoomID = room.RoomType
			room.RoomName = firstNonEmpty(valueString(rec.attr["name"]), valueString(rec.attr["roomname"]), "新房间")
			room.RoomDSC = firstNonEmpty(valueString(rec.attr["roomdsc"]), valueString(rec.attr["desc"]), valueString(rec.attr["dsc"]))
			room.Desc = room.RoomDSC
			room.DSC = room.RoomDSC
			room.FurnitureLimit = int64At(rec.attr, "furniturelimit", 4)
			if room.Link == nil {
				room.Link = map[string]string{}
			}
			for dir := range roomDirections {
				if v := strings.TrimSpace(valueString(rec.attr[dir])); v != "" {
					room.Link[dir] = v
				}
			}
		}
		// Phase 2: apply all parent/child links. A child is never created here
		// as an empty placeholder; it must already be a real room or a layout
		// room that the parent points at.
		for _, rec := range records {
			for _, u := range rec.upload {
				cells, _ := u.([]any)
				if len(cells) < 3 {
					continue
				}
				parent := strings.TrimSpace(valueString(cells[0]))
				dir := strings.TrimSpace(valueString(cells[1]))
				child := strings.TrimSpace(valueString(cells[2]))
				inverse, ok := roomDirections[dir]
				if !ok || parent == "" || child == "" {
					continue
				}
				childRoom, childExists := home.Rooms[child]
				if !childExists {
					continue
				}
				if childRoom.Link == nil {
					childRoom.Link = map[string]string{}
				}
				if cur := childRoom.Link[inverse]; cur == "" || cur == parent {
					childRoom.Link[inverse] = parent
				}
				parentRoom := home.room(parent)
				if parentRoom.Link == nil {
					parentRoom.Link = map[string]string{}
				}
				if cur := parentRoom.Link[dir]; cur == "" || cur == child {
					parentRoom.Link[dir] = child
				}
			}
		}
	}
}
