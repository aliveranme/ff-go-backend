package worldmap

import (
	"sort"
	"strings"
	"unicode/utf8"
)

var overviewDirections = []struct {
	key string
	dx  int
	dy  int
}{
	{"up", 0, 1}, {"down", 0, -1}, {"left", -1, 0}, {"right", 1, 0},
	{"leftUp", -1, 1}, {"rightUp", 1, 1}, {"leftDown", -1, -1}, {"rightDown", 1, -1},
}

// rebuildOverview makes the mapAppearance / mapAppearanceIndex grid expected by
// UserMap:initTotalMapUI and TotalMapUI:createRoomGroupNode. Without it the
// client receives an empty grid and renders the player's home as an empty lot.
func rebuildOverview(rows []any, entry string) (appearance, index, entryRoom string) {
	type ovRoom struct {
		id, name, roomType string
		links              map[string]string
	}
	byID := map[string]ovRoom{}
	order := make([]string, 0, len(rows))
	for _, raw := range rows {
		row, _ := raw.(map[string]any)
		if row == nil {
			continue
		}
		id := strings.TrimSpace(stringValue(row["fjId"]))
		if id == "" {
			continue
		}
		if _, dup := byID[id]; dup {
			continue
		}
		links := map[string]string{}
		for _, dir := range overviewDirections {
			if v := strings.TrimSpace(stringValue(row[dir.key])); v != "" {
				links[dir.key] = v
			}
		}
		byID[id] = ovRoom{
			id: id, name: firstNonEmpty(stringValue(row["name"]), "房间"),
			roomType: stringValue(row["roomType"]), links: links,
		}
	}
	if len(byID) == 0 {
		return "", "", ""
	}
	start := strings.TrimSpace(entry)
	if _, ok := byID[start]; !ok {
		start = ""
		for id, room := range byID {
			if room.roomType == "tsfangjian002" {
				start = id
				break
			}
		}
	}
	if start == "" {
		// Stable fallback independent of map iteration order.
		ids := make([]string, 0, len(byID))
		for id := range byID {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		start = ids[0]
	}
	type point struct{ x, y int }
	pos := map[string]point{start: {0, 0}}
	queue := []string{start}
	order = append(order, start)
	occupied := map[point]string{{0, 0}: start}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		room := byID[cur]
		p := pos[cur]
		for _, dir := range overviewDirections {
			next := room.links[dir.key]
			if next == "" || next == cur {
				continue
			}
			if _, exists := byID[next]; !exists {
				continue
			}
			if _, seen := pos[next]; seen {
				continue
			}
			np := point{p.x + dir.dx, p.y + dir.dy}
			if _, clash := occupied[np]; clash {
				continue
			}
			pos[next] = np
			occupied[np] = next
			queue = append(queue, next)
			order = append(order, next)
		}
	}
	// Rooms disconnected by deleted/old links still need a cell.
	missing := make([]string, 0)
	for id := range byID {
		if _, ok := pos[id]; !ok {
			missing = append(missing, id)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		minY := 0
		minX := 0
		first := true
		for _, p := range pos {
			if first || p.y < minY {
				minY = p.y
			}
			if first || p.x < minX {
				minX = p.x
			}
			first = false
		}
		for i, id := range missing {
			p := point{minX + i, minY - 1}
			pos[id] = p
			occupied[p] = id
			order = append(order, id)
		}
	}

	minX, maxX, minY, maxY := 0, 0, 0, 0
	first := true
	for _, p := range pos {
		if first {
			minX, maxX, minY, maxY = p.x, p.x, p.y, p.y
			first = false
			continue
		}
		if p.x < minX {
			minX = p.x
		}
		if p.x > maxX {
			maxX = p.x
		}
		if p.y < minY {
			minY = p.y
		}
		if p.y > maxY {
			maxY = p.y
		}
	}
	width := 2
	for _, room := range byID {
		if n := utf8.RuneCountInString(room.name); n > width {
			width = n
		}
	}
	nameLines := make([]string, 0)
	indexLines := make([]string, 0)
	for y := maxY; y >= minY; y-- {
		type cell struct {
			id string
			x  int
		}
		row := make([]cell, 0)
		for id, p := range pos {
			if p.y == y {
				row = append(row, cell{id: id, x: p.x})
			}
		}
		if len(row) == 0 {
			continue
		}
		sort.Slice(row, func(i, j int) bool { return row[i].x < row[j].x })
		ids := make([]string, len(row))
		cells := map[int]string{}
		for i, c := range row {
			ids[i] = c.id
			cells[c.x] = c.id
		}
		var line strings.Builder
		for x := minX; x <= maxX; x++ {
			id := cells[x]
			name := "房间"
			if id != "" {
				name = byID[id].name
			} else {
				name = ""
			}
			line.WriteString(name)
			for pad := utf8.RuneCountInString(name); pad < width; pad++ {
				line.WriteString("　")
			}
			if x < maxX {
				other := cells[x+1]
				linked := false
				if id != "" && other != "" {
					linked = byID[id].links["right"] == other || byID[other].links["left"] == id
				}
				if linked {
					line.WriteString("—")
				} else {
					line.WriteString("　")
				}
			}
		}
		nameLines = append(nameLines, strings.TrimRight(line.String(), "　"))
		indexLines = append(indexLines, strings.Join(ids, ","))
		if y > minY {
			marks := make([]rune, (maxX-minX+1)*(width+1))
			for i := range marks {
				marks[i] = '　'
			}
			anyMark := false
			for _, c := range row {
				for _, dir := range []struct {
					key    string
					symbol rune
					shift  int
				}{{"down", '▏', 0}, {"leftDown", '╱', -1}, {"rightDown", '╲', 1}} {
					target := byID[c.id].links[dir.key]
					tp, ok := pos[target]
					if !ok || tp.x != c.x+dir.shift || tp.y != y-1 {
						continue
					}
					offset := (c.x-minX)*(width+1) + width/2
					if dir.shift != 0 {
						offset += dir.shift * ((width + 1) / 2)
					}
					if offset >= 0 && offset < len(marks) {
						marks[offset] = dir.symbol
						anyMark = true
					}
				}
			}
			if anyMark {
				nameLines = append(nameLines, strings.TrimRight(string(marks), "　"))
			}
		}
	}
	return strings.Join(nameLines, "\n"), strings.Join(indexLines, "\n"), start
}
