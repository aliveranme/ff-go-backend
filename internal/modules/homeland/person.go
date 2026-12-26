package homeland

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"sort"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

var fidelityLevels = []struct {
	Value float64
	Level int64
}{
	{0, 1}, {200, 2}, {500, 3}, {800, 4}, {1200, 5}, {1800, 6}, {2700, 7},
}

var menkeSpecialMobans = map[string]struct{}{
	"moban150": {}, "moban151": {}, "moban152": {},
	"moban153": {}, "moban154": {}, "moban155": {},
	"moban156": {}, "moban157": {}, "moban158": {},
}

var guaikeConf = [][3]int64{{1, 25, 0}, {1, 40, 5}, {2, 60, 10}}
var menkeConf = [][3]int64{{1, 30, 0}, {1, 50, 5}, {2, 75, 10}}

const (
	menkeNpc         = "mkzmnpc"
	guaikeDailyLimit = 3
	menkeDailyLimit  = 2
)

func fidelityLevel(zc float64) int64 {
	level := int64(1)
	for _, row := range fidelityLevels {
		if zc >= row.Value {
			level = row.Level
		}
	}
	return level
}

func product(a, b float64) float64 {
	if a <= 0 {
		a = 1
	}
	if b <= 0 {
		b = 1
	}
	return a * b
}

func sortedKeys[T any](rows map[string]T) []string {
	out := make([]string, 0, len(rows))
	for key := range rows {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func randomOf(values []string, fallback string) string {
	if len(values) == 0 {
		return fallback
	}
	return values[rand.IntN(len(values))]
}

func randomInt64(low, high int64) int64 {
	if low > high {
		low, high = high, low
	}
	if high == low {
		return low
	}
	return low + int64(rand.IntN(int(high-low+1)))
}

func parseRange(text string, low, high int64) (int64, int64) {
	parts := strings.Split(text, ";")
	values := make([]int64, 0, len(parts))
	for _, part := range parts {
		if n, ok := toInt64(strings.TrimSpace(part)); ok {
			values = append(values, n)
		}
	}
	if len(values) >= 2 {
		return values[0], values[1]
	}
	if len(values) == 1 {
		return values[0], values[0]
	}
	return low, high
}

func (s *Service) randomName(job, sex string) string {
	names := s.content.names
	if job == "guanjia001" || job == "menke001" {
		given := names.Male
		if sex == "女" {
			given = names.Female
		}
		if len(names.Surnames) > 0 && len(given) > 0 {
			return randomOf(names.Surnames, "") + randomOf(given, "")
		}
	} else {
		if sex == "男" {
			if len(names.PurenMaleSurnames) > 0 && len(names.PurenMaleNames) > 0 {
				return randomOf(names.PurenMaleSurnames, "") + randomOf(names.PurenMaleNames, "")
			}
		} else if len(names.PurenFemaleSurname) > 0 && len(names.PurenFemaleNames) > 0 {
			return randomOf(names.PurenFemaleSurname, "") + randomOf(names.PurenFemaleNames, "")
		}
		if len(names.PurenMaleSurnames) > 0 && len(names.PurenMaleNames) > 0 {
			return randomOf(names.PurenMaleSurnames, "") + randomOf(names.PurenMaleNames, "")
		}
	}
	return s.content.JobName(job)
}

func (s *Service) pickMoban(job string, zc float64, sex string) Moban {
	mobans := make([]Moban, 0, len(s.content.mobans))
	for _, moban := range s.content.mobans {
		mobans = append(mobans, moban)
	}
	sort.Slice(mobans, func(i, j int) bool { return mobans[i].ID < mobans[j].ID })
	if len(mobans) == 0 {
		return Moban{Skills: map[string]int64{}}
	}
	switch job {
	case "xiunv001":
		return pickMobanFrom(mobans, "moban150", "moban151", "moban152")
	case "shutong001":
		return pickMobanFrom(mobans, "moban153", "moban154", "moban155")
	case "tiejiang001":
		return pickMobanFrom(mobans, "moban156", "moban157", "moban158")
	case "menke001":
		line := weightedLine()
		low, high := int64(67), int64(75)
		if line == 2 {
			low, high = 76, 85
		} else if line == 3 {
			low, high = 86, 115
		}
		wanted := map[string]struct{}{}
		for n := low; n <= high; n++ {
			wanted[mobanID(n)] = struct{}{}
		}
		candidates := make([]Moban, 0)
		for _, moban := range mobans {
			if _, ok := wanted[moban.ID]; ok {
				candidates = append(candidates, moban)
			}
		}
		if len(candidates) > 0 {
			return candidates[rand.IntN(len(candidates))]
		}
	case "guanjia001":
		limit := int64(53)
		if sex == "女" {
			limit = 40
		}
		start := int64(10)
		if sex != "女" {
			start = 1
		}
		n := randomInt64(start, limit)
		if moban, ok := s.content.Moban(mobanID(n)); ok {
			return moban
		}
	}
	level := randomInt64(1, maxInt64(1, minInt64(int64(zc)/9, 111)))
	candidates := make([]Moban, 0)
	for _, moban := range mobans {
		if _, skip := menkeSpecialMobans[moban.ID]; skip {
			continue
		}
		if moban.LoyalLv == level {
			candidates = append(candidates, moban)
		}
	}
	if len(candidates) == 0 {
		best := mobans[0]
		bestDelta := math.MaxFloat64
		for _, moban := range mobans {
			if _, skip := menkeSpecialMobans[moban.ID]; skip {
				continue
			}
			delta := math.Abs(float64(moban.LoyalLv - level))
			if delta < bestDelta {
				best, bestDelta = moban, delta
			}
		}
		return best
	}
	return candidates[rand.IntN(len(candidates))]
}

func mobanID(n int64) string {
	if n < 10 {
		return "moban00" + strconv.FormatInt(n, 10)
	}
	if n < 100 {
		return "moban0" + strconv.FormatInt(n, 10)
	}
	return "moban" + strconv.FormatInt(n, 10)
}

func pickMobanFrom(mobans []Moban, ids ...string) Moban {
	candidates := make([]Moban, 0, len(ids))
	for _, moban := range mobans {
		for _, id := range ids {
			if moban.ID == id {
				candidates = append(candidates, moban)
			}
		}
	}
	if len(candidates) > 0 {
		return candidates[rand.IntN(len(candidates))]
	}
	return mobans[rand.IntN(len(mobans))]
}

func weightedLine() int64 {
	roll := rand.IntN(100)
	if roll < 75 {
		return 1
	}
	if roll < 95 {
		return 2
	}
	return 3
}

func (s *Service) traitsFor(value float64, job string) []string {
	spec := map[string]struct{}{}
	if jobRow, ok := s.content.Job(job); ok {
		for _, part := range strings.Split(jobRow.SpecialRand, ";") {
			if part = strings.TrimSpace(part); part != "" {
				spec[part] = struct{}{}
			}
		}
	}
	out := make([]string, 0)
	for id, trait := range s.content.traits {
		if trait.Value <= 0 || trait.Characteristic > value {
			continue
		}
		if len(spec) > 0 {
			if _, ok := spec[id]; !ok {
				continue
			}
		}
		out = append(out, id)
	}
	if len(out) == 0 && len(spec) > 0 {
		for id, trait := range s.content.traits {
			if trait.Value > 0 && trait.Characteristic <= value {
				out = append(out, id)
			}
		}
	}
	sort.Strings(out)
	return out
}

func (s *Service) rollTraits(value float64, job string) []string {
	pool := s.traitsFor(value, job)
	if len(pool) == 0 {
		return nil
	}
	count := 0
	if rand.IntN(1000000) <= 125 {
		count = 3
	} else if rand.IntN(10000) <= 25 {
		count = 2
	} else if rand.IntN(100) <= 5 {
		count = 1
	}
	out := make([]string, 0, count)
	for range count {
		if len(pool) == 0 {
			break
		}
		index := rand.IntN(len(pool))
		out = append(out, pool[index])
		pool = append(pool[:index], pool[index+1:]...)
	}
	return out
}

func (s *Service) mobanSkills(mobanID string) map[string]any {
	out := map[string]any{}
	if moban, ok := s.content.Moban(mobanID); ok {
		for name, level := range moban.Skills {
			out[name] = level
		}
	}
	return out
}

func (s *Service) pricePuren(zc float64, loyalLv int64, job string, traitSum float64) (int64, string) {
	unit := "yinpiao"
	if rand.IntN(100) < 20 {
		unit = "yuanbao"
	}
	k3 := int64(60)
	if jobRow, ok := s.content.Job(job); ok && jobRow.HireValue > 0 {
		k3 = jobRow.HireValue
	}
	base := float64(loyalLv)*0.5 + float64(k3)*0.4 + math.Min(traitSum, 300)*0.5
	if base > 200 {
		base = 200
	}
	if unit == "yuanbao" {
		value := math.Min(base*0.35, 50)
		if value < 0 {
			value = 0
		}
		return int64(value) * 14, unit
	}
	if base < 0 {
		base = 0
	}
	return int64(base) * 14, unit
}

func (s *Service) makeCandidate(job string, zc float64) map[string]any {
	if _, ok := s.content.Job(job); !ok {
		job = "puren001"
	}
	jobRow, _ := s.content.Job(job)
	sexs := splitNonEmpty(jobRow.Sexs)
	sex := randomOf(sexs, "男")
	if sex != "男" && sex != "女" {
		sex = "男"
	}
	ageLow, ageHigh := parseRange(jobRow.Ages, 20, 40)
	lookLow, lookHigh := parseRange(jobRow.Looks, 15, 25)
	lives := splitNonEmpty(jobRow.RandLife)
	for _, life := range lives {
		if _, ok := s.content.Life(life); !ok {
			lives = nil
			break
		}
	}
	if len(lives) == 0 {
		lives = sortedKeys(s.content.lives)
	}
	characterIDs := sortedKeys(s.content.characters)
	character := randomOf(characterIDs, "xingge004")

	var zc0 float64
	var price int64
	unit := "yinpiao"
	var traitVal float64
	shenshi := ""
	switch job {
	case "guanjia001":
		if sex == "女" {
			zc0 = float64(randomInt64(50, 230))
			price = randomInt64(1800, 2400)
		} else {
			zc0 = float64(randomInt64(1, 200))
			price = randomInt64(1500, 2000)
		}
		traitVal = float64(randomInt64(1, 500))
	case "menke001":
		zc0 = float64(randomInt64(1, 100))
		price = randomInt64(90, 180) * 14
		switch weightedTraitValue() {
		case 1:
			traitVal = float64(randomInt64(1, 99))
		case 2:
			traitVal = float64(randomInt64(100, 199))
		case 3:
			traitVal = float64(randomInt64(200, 299))
		case 4:
			traitVal = float64(randomInt64(300, 499))
		default:
			traitVal = 500
		}
		shenshi = randomOf(lives, "")
	default:
		base := zc
		if base <= 0 {
			base = 100
		}
		zc0 = float64(randomInt64(50+int64(base)/20, 100+int64(base)/4))
		traitVal = float64(int64(base) / 7)
		shenshi = randomOf(lives, "")
	}

	moban := s.pickMoban(job, zc0, sex)
	traitIDs := s.rollTraits(traitVal, job)
	career, _ := s.content.Career(job)
	characterRow, _ := s.content.Character(character)
	speed := product(career.DailyUp, characterRow.DailyUp)
	leave := product(career.Leave, characterRow.Leave)
	if job != "guanjia001" && job != "menke001" {
		traitSum := 0.0
		for _, id := range traitIDs {
			if trait, ok := s.content.Trait(id); ok {
				traitSum += trait.Value
			}
		}
		price, unit = s.pricePuren(zc0, moban.LoyalLv, job, traitSum)
	}
	traits := [3]string{}
	for i, id := range traitIDs {
		if i >= 3 {
			break
		}
		traits[i] = id
	}
	return map[string]any{
		"name":              s.randomName(job, sex),
		"sex":               sex,
		"age":               randomInt64(ageLow, ageHigh),
		"looks":             randomInt64(lookLow, lookHigh),
		"shenShi":           shenshi,
		"jobType":           job,
		"character":         character,
		"defaultZhongCheng": int64(zc0),
		"speedZhongCheng":   int64(speed),
		"price":             price,
		"price_unit":        unit,
		"traitVal":          int64(traitVal),
		"modal":             moban.ID,
		"leave_day":         int64(leave),
		"mobanSkill":        s.mobanSkills(moban.ID),
		"trait1":            traits[0],
		"trait2":            traits[1],
		"trait3":            traits[2],
	}
}

func weightedTraitValue() int64 {
	roll := rand.IntN(100)
	switch {
	case roll < 25:
		return 1
	case roll < 60:
		return 2
	case roll < 88:
		return 3
	case roll < 99:
		return 4
	default:
		return 5
	}
}

func splitNonEmpty(text string) []string {
	out := make([]string, 0)
	for _, part := range strings.Split(text, ";") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func copyMap(src map[string]any) map[string]any {
	out := make(map[string]any, len(src))
	for key, value := range src {
		out[key] = value
	}
	return out
}

// fixPerson normalises a person record into the exact shape the client's
// initHomelandMapRole accepts.
func (s *Service) fixPerson(src map[string]any, jobHint string) map[string]any {
	out := copyMap(src)
	job := empString(out, "jobType", "job")
	if _, ok := s.content.Job(job); !ok {
		job = jobHint
	}
	if _, ok := s.content.Job(job); !ok {
		job = "puren001"
	}
	out["jobType"] = job
	out["job"] = job
	sex := empString(out, "sex")
	if sex != "男" && sex != "女" {
		sex = "男"
	}
	out["sex"] = sex
	if empString(out, "name") == "" {
		out["name"] = s.content.JobName(job)
	}
	age, _ := toInt64(out["age"])
	if age <= 0 {
		age = 30
	}
	out["age"] = age
	looks, _ := toInt64(out["looks"])
	if looks <= 0 {
		looks = 20
	}
	out["looks"] = looks
	modal := empString(out, "modal")
	if _, ok := s.content.Moban(modal); !ok {
		out["modal"] = s.pickMoban(job, float64(empInt(out, "defaultZhongCheng")), sex).ID
	}
	character := empString(out, "character")
	if _, ok := s.content.Character(character); !ok {
		out["character"] = randomOf(sortedKeys(s.content.characters), "xingge004")
	}
	zc := float64(empInt(out, "defaultZhongCheng"))
	if zc < 0 {
		zc = 0
	}
	if zc > zhongChengMax {
		zc = zhongChengMax
	}
	out["defaultZhongCheng"] = int64(zc)
	speed, _ := toInt64(out["speedZhongCheng"])
	if speed <= 0 {
		speed = 1
	}
	out["speedZhongCheng"] = speed
	price, _ := toInt64(out["price"])
	if price <= 0 {
		price = 140
	}
	out["price"] = price
	unit := empString(out, "price_unit")
	if unit != "yinpiao" && unit != "yuanbao" {
		unit = "yinpiao"
	}
	out["price_unit"] = unit
	traitVal, _ := toInt64(out["traitVal"])
	if traitVal < 0 {
		traitVal = 0
	}
	out["traitVal"] = traitVal
	if job == "guanjia001" {
		out["shenShi"] = ""
	} else {
		shenshi := empString(out, "shenShi")
		if _, ok := s.content.Life(shenshi); !ok {
			jobRow, _ := s.content.Job(job)
			candidates := splitNonEmpty(jobRow.RandLife)
			valid := make([]string, 0, len(candidates))
			for _, id := range candidates {
				if _, ok := s.content.Life(id); ok {
					valid = append(valid, id)
				}
			}
			if len(valid) == 0 {
				valid = sortedKeys(s.content.lives)
			}
			out["shenShi"] = randomOf(valid, "")
		}
	}
	for i := 1; i <= 3; i++ {
		key := "trait" + strconv.Itoa(i)
		id := empString(out, key)
		if _, ok := s.content.Trait(id); !ok {
			out[key] = ""
		}
	}
	if _, ok := out["mobanSkill"].(map[string]any); !ok {
		out["mobanSkill"] = s.mobanSkills(empString(out, "modal"))
	}
	if _, ok := out["extra"].(map[string]any); !ok {
		out["extra"] = map[string]any{}
	}
	if _, ok := out["pay_base"].(map[string]any); !ok {
		price := empInt(out, "price")
		unit := empString(out, "price_unit")
		if unit != "yuanbao" {
			unit = "yinpiao"
		}
		out["pay_base"] = map[string]any{"unit": unit, "val": price / 14}
	}
	out["pay_time"] = empInt(out, "pay_time")
	out["leave_day"] = empInt(out, "leave_day")
	if job == "guanjia001" {
		out["objId"] = "guanjia1001"
		out["rwId"] = "guanjia1001"
	} else {
		if empString(out, "objId") == "" {
			out["objId"] = empString(out, "rwId")
		}
		if empString(out, "rwId") == "" {
			out["rwId"] = empString(out, "objId")
		}
	}
	delete(out, "hid")
	delete(out, "state")
	return out
}

func payBaseOf(employee map[string]any) map[string]any {
	if value, ok := employee["pay_base"].(map[string]any); ok && len(value) > 0 {
		return value
	}
	price := empInt(employee, "price")
	unit := empString(employee, "price_unit")
	if unit != "yuanbao" {
		unit = "yinpiao"
	}
	return map[string]any{"unit": unit, "val": price / 14}
}

func (s *Service) personPayload(employee map[string]any) map[string]any {
	p := s.fixPerson(employee, "")
	extra, _ := p["extra"].(map[string]any)
	if extra == nil {
		extra = map[string]any{}
	}
	skills, _ := p["mobanSkill"].(map[string]any)
	if skills == nil {
		skills = map[string]any{}
	}
	return map[string]any{
		"rwId":              empString(p, "rwId"),
		"objId":             firstNonEmpty(empString(p, "objId"), empString(p, "rwId")),
		"fjId":              empString(employee, "fjId"),
		"job":               empString(p, "jobType"),
		"jobType":           empString(p, "jobType"),
		"name":              empString(p, "name"),
		"sex":               empString(p, "sex"),
		"age":               empInt(p, "age"),
		"looks":             empInt(p, "looks"),
		"modal":             empString(p, "modal"),
		"character":         empString(p, "character"),
		"defaultZhongCheng": empInt(p, "defaultZhongCheng"),
		"speedZhongCheng":   empInt(p, "speedZhongCheng"),
		"price":             empInt(p, "price"),
		"price_unit":        empString(p, "price_unit"),
		"traitVal":          empInt(p, "traitVal"),
		"trait1":            empString(p, "trait1"),
		"trait2":            empString(p, "trait2"),
		"trait3":            empString(p, "trait3"),
		"shenShi":           empString(p, "shenShi"),
		"leave_day":         empInt(p, "leave_day"),
		"mobanSkill":        skills,
		"extra":             extra,
		"pay_base":          payBaseOf(p),
		"pay_time":          empInt(p, "pay_time"),
	}
}

func employeeListKey(npcID, mid string) string {
	if npcID == "" {
		npcID = "-"
	}
	if mid == "" {
		mid = "-"
	}
	return npcID + "|" + mid
}

func (s *Service) usedShenshi(st *state) []string {
	out := make([]string, 0)
	seen := map[string]struct{}{}
	for _, rec := range st.Lists {
		if rec == nil {
			continue
		}
		for _, candidate := range rec.Cands {
			id := empString(candidate, "shenShi")
			if id == "" {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	for _, employee := range st.Employees {
		id := empString(employee, "shenShi")
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func (s *Service) genBatch(st *state, job, mid string, count int) []map[string]any {
	used := map[string]struct{}{}
	for _, id := range s.usedShenshi(st) {
		used[id] = struct{}{}
	}
	zc := 100.0
	for _, employee := range st.Employees {
		if empString(employee, "jobType") == "guanjia001" {
			zc = float64(empInt(employee, "defaultZhongCheng"))
			break
		}
	}
	capacity := int(maxInt64(int64(count), 0))
	out := make([]map[string]any, 0, capacity)
	for range count {
		candidate := s.makeCandidate(job, zc)
		if job != "guanjia001" {
			jobRow, _ := s.content.Job(job)
			lives := make([]string, 0)
			for _, id := range splitNonEmpty(jobRow.RandLife) {
				if _, ok := s.content.Life(id); !ok {
					continue
				}
				if _, taken := used[id]; taken {
					continue
				}
				lives = append(lives, id)
			}
			if len(lives) == 0 {
				for _, id := range sortedKeys(s.content.lives) {
					if _, taken := used[id]; !taken {
						lives = append(lives, id)
					}
				}
			}
			if len(lives) > 0 {
				chosen := randomOf(lives, "")
				candidate["shenShi"] = chosen
				used[chosen] = struct{}{}
			}
		}
		if job == "menke001" {
			candidate["defaultZhongCheng"] = int64(zhongChengMax)
			candidate["speedZhongCheng"] = int64(5)
			if looks := empInt(candidate, "looks"); looks < 95 {
				candidate["looks"] = int64(95)
			}
			if traitVal := empInt(candidate, "traitVal"); traitVal < 3 {
				candidate["traitVal"] = int64(3)
			}
			if price := empInt(candidate, "price"); price < 4000 {
				candidate["price"] = int64(4000)
			}
			candidate["price_unit"] = "yinpiao"
		}
		out = append(out, candidate)
	}
	return out
}

func (s *Service) storeBatch(st *state, key, job, mid string, candidates []map[string]any, paid int64) *candidateList {
	stamp := s.nowUnix() % 100000
	for index, candidate := range candidates {
		candidate["hid"] = "h" + strconv.FormatInt(stamp, 10) + "_" +
			strings.ReplaceAll(key, "|", "_") + "_" + strconv.Itoa(index+1)
		candidate["state"] = int64(0)
		parts := strings.SplitN(key, "|", 2)
		if len(parts) > 0 {
			candidate["npcId"] = parts[0]
		}
	}
	rec := &candidateList{
		JobType: job, Mid: mid, At: s.nowUnix(), Day: s.today(),
		Paid: paid, Cands: candidates,
	}
	st.Lists[key] = rec
	return rec
}

func (s *Service) today() string { return s.now().Format("2006-01-02") }

func (s *Service) serveList(st *state, key, job, mid string) *candidateList {
	rec := st.Lists[key]
	if rec != nil && rec.Day != "" && rec.Day != s.today() {
		rec = nil
	}
	// 官方 getEmployeeList 只读取当日记录；即使候选全部已雇佣 (state=1)
	// 也不会重新生成，必须由 save_employee_list type=2 付费刷新。
	if rec != nil {
		return rec
	}
	count := 3
	if job == "menke001" {
		count = 3
	} else if job != "guanjia001" {
		zc := float64(100)
		for _, employee := range st.Employees {
			if empString(employee, "jobType") == "guanjia001" {
				zc = float64(empInt(employee, "defaultZhongCheng"))
				break
			}
		}
		level := fidelityLevel(zc)
		k := int64(0)
		if level <= 4 {
			k = int64(math.Min(1000/float64((level+3)*(level+3)), 20))
		}
		if k < int64(rand.IntN(100)+1) {
			count = int(math.Min(float64(int64(zc)/1000+1), 5))
		} else {
			count = 0
		}
	}
	return s.storeBatch(st, key, job, mid, s.genBatch(st, job, mid, count), 0)
}

func (s *Service) curMid(role *roledata.Role, requested string) string {
	mid := resolveMid(role, requested)
	return mid
}

// EmployeeList implements get_employee_list/{npcId}/{mid}.
func (s *Service) EmployeeList(ctx context.Context, accountID string, userID int64, npcID, mid string) (map[string]any, error) {
	if npcID == "" {
		return nil, failf(1, "invalid param")
	}
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		resolvedMid := s.curMid(role, mid)
		if isMenkeNPC(npcID) && st.MenkeOpenDay != s.today() {
			// 官方只在当日还没打开过门客列表时检查沧浪帖与客房;
			// save_employee_list 成功后写当日标记。
			if role.ItemCount("menkecard1") < 1 {
				return failf(1, "你需要拥有沧浪帖！")
			}
			if !s.hasRoomType(role, st, resolvedMid, "tsfangjian012") {
				return failf(1, "你没有客房可以进行招募")
			}
		}
		key := employeeListKey(npcID, resolvedMid)
		rec := st.Lists[key]
		if npcID == "" {
			rec = s.serveList(st, key, "puren001", resolvedMid)
		} else if rec != nil && len(rec.Cands) > 0 {
			rec = s.serveList(st, key, rec.JobType, resolvedMid)
		}
		if rec == nil || len(rec.Cands) == 0 {
			if hint := npcJobHint(npcID); hint != "" {
				rec = s.serveList(st, key, hint, resolvedMid)
			}
		}
		if rec == nil || len(rec.Cands) == 0 {
			result = map[string]any{"list": []any{}, "shenshi": s.usedShenshi(st)}
			return nil
		}
		list := make([]any, 0, len(rec.Cands))
		for _, candidate := range rec.Cands {
			list = append(list, candidate)
		}
		result = map[string]any{"list": list, "shenshi": s.usedShenshi(st)}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func npcJobHint(npcID string) string {
	if isMenkeNPC(npcID) {
		return "menke001"
	}
	return ""
}

// isMenkeNPC 同时认官方门客 NPC (mkzmnpc) 与地图门客入口 (fb301zm*)。
func isMenkeNPC(npcID string) bool {
	if npcID == menkeNpc {
		return true
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(npcID)), "fb301zm")
}

// SaveEmployeeList implements save_employee_list. type=2 refreshes the batch
// for 50 元宝. 空名单保留为空名单 (不再造 1 个候选); 刷新费与角色档同事务,
// 可选 ver 乐观锁与 30 秒幂等回放。
func (s *Service) SaveEmployeeList(ctx context.Context, accountID string, userID int64, npcID, mid string, typ int64, raw []map[string]any, ver string) ([]any, error) {
	var result []any
	now := s.nowUnix()
	replay := requestReplayKey("save_employee_list", npcID, mid, typ, raw, strings.TrimSpace(ver))
	err := s.updateTx(ctx, accountID, userID, func(tx *roledata.Transaction, role *roledata.Role, st *state) error {
		resolvedMid := s.curMid(role, mid)
		key := employeeListKey(npcID, resolvedMid)
		old := st.Lists[key]
		if typ == 1 && old != nil && old.Day == s.today() {
			return failf(1, "列表已存在")
		}
		if cached := st.lookupReplay(replay, now); cached != nil {
			if list, ok := cached["list"].([]any); ok {
				result = list
				return nil
			}
			return nil
		}
		if !checkVersionParam(ver, st) {
			result = nil
			return failf(-1, "版本不一致")
		}
		charge := int64(0)
		if typ == 2 {
			charge = 50
			if err := s.walletDebitInTxKey(ctx, tx.SQL, accountID, userID, charge,
				fmt.Sprintf("homeland:save-employee-list:%s:%d:%s", accountID, userID, replay)); err != nil {
				if errors.Is(err, wallet.ErrInsufficientFunds) {
					return failf(1, "元宝不足")
				}
				return err
			}
		}
		if isMenkeNPC(npcID) && st.MenkeOpenDay != s.today() {
			// 沧浪帖每日只扣一次 (当日已开启后刷新/重存不再扣)。
			if role.ItemCount("menkecard1") < 1 {
				return failf(1, "你需要拥有沧浪帖！")
			}
			if _, err := role.SpendItem("menkecard1", 1); err != nil {
				return failf(1, "你需要拥有沧浪帖！")
			}
			st.MenkeOpenDay = s.today()
		}
		job := ""
		if len(raw) > 0 {
			job = empString(raw[0], "jobType")
		}
		if _, ok := s.content.Job(job); !ok && old != nil {
			job = old.JobType
		}
		if _, ok := s.content.Job(job); !ok {
			job = "puren001"
		}
		candidates := make([]map[string]any, 0, len(raw))
		for _, row := range raw {
			candidates = append(candidates, s.fixPerson(row, job))
		}
		rec := s.storeBatch(st, key, job, resolvedMid, candidates, charge)
		list := make([]any, 0, len(rec.Cands))
		for _, candidate := range rec.Cands {
			list = append(list, candidate)
		}
		result = list
		st.bumpVer()
		st.rememberReplay(replay, now, map[string]any{"list": result, "ver": st.Ver})
		return nil
	})
	if err != nil {
		return result, err
	}
	return result, nil
}

// AddEmployee implements add_employee.
//
// 私服加固: 接受可选 ver 乐观锁; 同一请求 30 秒内幂等回放, 元宝首付与角色档
// 写入在同一 SQLite 事务提交 (不再先扣后写)。
func (s *Service) AddEmployee(ctx context.Context, accountID string, userID int64, hid, objID, mid, npcID string, push map[string]any, ver string) (map[string]any, error) {
	if hid == "" || objID == "" || mid == "" || npcID == "" {
		return nil, failf(1, "invalid param")
	}
	if hid == "0" && len(push) == 0 {
		return nil, failf(1, "invalid param")
	}
	now := s.nowUnix()
	replay := requestReplayKey("add_employee", mid, hid, objID, npcID, push, strings.TrimSpace(ver))
	var result map[string]any
	err := s.updateTx(ctx, accountID, userID, func(tx *roledata.Transaction, role *roledata.Role, st *state) error {
		if cached := st.lookupReplay(replay, now); cached != nil {
			result = cached
			return nil
		}
		if !checkVersionParam(ver, st) {
			result = map[string]any{"ver": st.Ver}
			return failf(-1, "版本不一致")
		}
		resolvedMid := s.curMid(role, mid)
		var source map[string]any
		var candKey string
		var candRec *candidateList
		var candidate map[string]any
		if hid == "0" {
			source = s.fixPerson(push, "")
		} else {
			candKey, candRec, candidate = findCandidate(st, hid, npcID, s.today())
			if candidate == nil {
				return failf(1, "雇佣信息不存在，请重新进入雇佣页面")
			}
			source = s.fixPerson(candidate, "")
		}
		if source == nil {
			key := employeeListKey(npcID, resolvedMid)
			if rec := st.Lists[key]; rec != nil {
				for _, row := range rec.Cands {
					if empInt(row, "state") == 0 {
						candKey, candRec, candidate = key, rec, row
						source = s.fixPerson(row, "")
						break
					}
				}
			}
		}
		if source == nil {
			job := "puren001"
			if _, ok := s.content.Job(npcID); ok {
				job = npcID
			}
			source = s.fixPerson(s.genBatch(st, job, resolvedMid, 1)[0], job)
		}
		job := empString(source, "jobType")
		if _, ok := s.content.Job(job); !ok {
			job = "puren001"
			source["jobType"] = job
		}
		if hid == "0" && job == "menke001" && s.managerCount(st) == 0 {
			return failf(1, "需要先招募管家，才能招募门客！")
		}
		if job != "guanjia001" && empString(source, "shenShi") != "" {
			for _, existing := range st.Employees {
				if empString(existing, "shenShi") == empString(source, "shenShi") {
					return failf(1, "无法招募相同类型的门客。")
				}
			}
		}
		rw := firstNonEmpty(objID, empString(source, "objId"))
		if job == "guanjia001" {
			rw = "guanjia1001"
			kept := st.Employees[:0]
			for _, employee := range st.Employees {
				if empString(employee, "jobType") != "guanjia001" {
					kept = append(kept, employee)
				}
			}
			st.Employees = kept
		}
		if rw == "" || (job != "guanjia001" && !strings.Contains(rw, "_")) {
			rw = "pr_" + strconv.FormatInt(st.nextEmployeeIndex(), 10)
		}
		if job == "guanjia001" {
			rw = "guanjia1001"
		}
		if existing := st.findEmployee(objID); existing != nil && job != "guanjia001" {
			return failf(1, "无法重复雇佣")
		}
		if st.findEmployee(rw) != nil {
			kept := st.Employees[:0]
			for _, employee := range st.Employees {
				if empString(employee, "rwId") != rw {
					kept = append(kept, employee)
				}
			}
			st.Employees = kept
		}
		source["rwId"] = rw
		source["objId"] = rw
		source["mid"] = resolvedMid
		source["fjId"] = ""
		if empInt(source, "pay_time") == 0 {
			source["pay_time"] = s.nowUnix()
		}
		source["pay_base"] = payBaseOf(source)
		extra, _ := source["extra"].(map[string]any)
		if extra == nil {
			extra = map[string]any{}
		}
		if candidate != nil {
			extra["hid"] = empString(candidate, "hid")
		}
		if npcID != "" {
			extra["npcId"] = npcID
		}
		source["extra"] = extra
		if job == "guanjia001" && len(push) > 0 && npcID == "" {
			if roomID := empString(push, "fjId"); roomID != "" {
				for _, room := range s.houseRooms(role, st, resolvedMid) {
					if room.FjID == roomID {
						source["fjId"] = roomID
						break
					}
				}
			}
		}

		if job == "menke001" {
			if err := s.checkMenkeDemand(role, source); err != nil {
				return err
			}
		}
		if job != "guanjia001" && job != "menke001" {
			rate := s.serveRate(st)
			if rate <= 0 {
				return failf(1, "管家的忠诚还不够，暂时无法招募仆人。")
			}
			if int64(rand.IntN(100)) >= rate {
				return failf(1, "%s婉拒了你的招募，改日再来吧。", empString(source, "name"))
			}
		}
		price := empInt(source, "price")
		unit := empString(source, "price_unit")
		if unit != "yinpiao" && unit != "yuanbao" {
			unit = "yinpiao"
		}
		if price > 0 {
			if unit == "yuanbao" {
				if err := s.walletDebitInTxKey(ctx, tx.SQL, accountID, userID, price,
					requestReplayKey("add-employee-yuanbao", accountID, userID, replay)); err != nil {
					if errors.Is(err, wallet.ErrInsufficientFunds) {
						return failf(1, "元宝不足")
					}
					return err
				}
			} else if err := spendRoleCurrency(role, unit, price); err != nil {
				return err
			}
		}
		st.Employees = append(st.Employees, source)
		if candRec != nil && candidate != nil {
			candidate["state"] = int64(1)
			if job == "menke001" {
				for _, row := range candRec.Cands {
					row["state"] = int64(1)
				}
			}
			_ = candKey
		}
		s.assignRooms(role, st, resolvedMid)
		if job == "guanjia001" {
			st.GuanjiaLimit = int64(len(s.houseRooms(role, st, resolvedMid))) * 80
		}
		st.bumpVer()
		result = s.personPayload(source)
		st.rememberReplay(replay, now, result)
		return nil
	})
	if err != nil {
		return result, err
	}
	return result, nil
}

// findCandidate 复刻官方 EmployeeList::getEmployeeListRecord:
// 只认当天的、未失效 (state=0)、属于请求 npcId 的候选记录。
func findCandidate(st *state, hid, npcID, today string) (string, *candidateList, map[string]any) {
	for key, rec := range st.Lists {
		if rec == nil {
			continue
		}
		if rec.Day != "" && today != "" && rec.Day != today {
			continue
		}
		for _, candidate := range rec.Cands {
			if empString(candidate, "hid") != hid || empInt(candidate, "state") != 0 {
				continue
			}
			if npcID != "" && empString(candidate, "npcId") != "" && empString(candidate, "npcId") != npcID {
				continue
			}
			return key, rec, candidate
		}
	}
	return "", nil, nil
}

func (s *Service) checkMenkeDemand(role *roledata.Role, source map[string]any) error {
	demand, ok := s.content.MenkeDemand(empString(source, "modal"))
	if !ok {
		return nil
	}
	zhengqi, _ := toInt64(role.Doc["zhengqi"])
	level, _ := toInt64(role.Doc["lv"])
	kongfu, _ := toInt64(role.Doc["kongfu"])
	money, _ := toInt64(role.Doc["money"])
	demandText := strings.TrimSpace(demand.ZhengShen.String())
	if demandText != "" && demandText != "0" {
		parts := strings.Split(demandText, ";")
		low, high := int64(0), int64(0)
		if len(parts) > 0 {
			low, _ = toInt64(strings.TrimSpace(parts[0]))
		}
		if len(parts) > 1 {
			high, _ = toInt64(strings.TrimSpace(parts[1]))
		}
		if (low != 0 && zhengqi <= low) || (high != 0 && zhengqi >= high) {
			return failf(1, "%s", defaultString(demand.ExplainText1, "你的侠义值不符，对方不愿成为你的门客。"))
		}
	}
	if demand.LevelDemand != 0 && level <= demand.LevelDemand {
		return failf(1, "%s", defaultString(demand.ExplainText2, "你的等级太低，对方不愿成为你的门客。"))
	}
	if demand.GongfuDemand != 0 && kongfu <= demand.GongfuDemand {
		return failf(1, "%s", defaultString(demand.ExplainText3, "你的武功太弱，对方不愿成为你的门客。"))
	}
	if demand.MoneyDemand != 0 && money <= demand.MoneyDemand {
		return failf(1, "%s", defaultString(demand.ExplainText4, "你的碎银不足，对方不愿成为你的门客。"))
	}
	return nil
}

func (s *Service) serveRate(st *state) int64 {
	for _, employee := range st.Employees {
		if empString(employee, "jobType") != "guanjia001" {
			continue
		}
		level := fidelityLevel(float64(empInt(employee, "defaultZhongCheng")))
		switch level {
		case 3, 4:
			return 80
		case 5, 6, 7:
			return 100
		}
	}
	return 0
}

// DeleteEmployee implements delete_employee.
func (s *Service) DeleteEmployee(ctx context.Context, accountID string, userID int64, mid, objID string) (map[string]any, error) {
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		employee := st.findEmployeeIn(mid, objID)
		if employee == nil {
			return failf(1, "府上没有这个人。")
		}
		rw := empString(employee, "rwId")
		kept := st.Employees[:0]
		for _, row := range st.Employees {
			if empString(row, "rwId") != rw {
				kept = append(kept, row)
			}
		}
		st.Employees = kept
		home := st.home(resolveMid(role, mid))
		impacted := make([]*affair, 0)
		for _, row := range home.Affairs {
			if row != nil && (row.ObjID == rw || stringParam(row.AffairVal, "rwId") == rw) {
				continue
			}
			impacted = append(impacted, row)
		}
		home.Affairs = impacted
		st.bumpVer()
		result = map[string]any{}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// EmployeeData implements get_employee_data.
func (s *Service) EmployeeData(ctx context.Context, accountID string, userID int64, mid, objID string) (map[string]any, error) {
	if mid == "" || objID == "" {
		return nil, failf(1, "invalid param")
	}
	role, err := s.readRole(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	employee := st.findEmployeeIn(mid, objID)
	if employee == nil {
		return nil, failf(1, "没有这个人的信息。")
	}
	return s.personPayload(employee), nil
}

// AllPersons implements get_all_persons.
func (s *Service) AllPersons(ctx context.Context, accountID string, userID int64, mid, job string) ([]any, error) {
	if mid == "" || job == "" {
		return nil, failf(1, "invalid param")
	}
	role, err := s.readRole(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	resolvedMid := s.curMid(role, mid)
	out := make([]any, 0)
	for _, employee := range st.employeesForMid(resolvedMid) {
		payload := s.personPayload(employee)
		if job != "" && valueString(payload["job"]) != job {
			continue
		}
		payload["id"] = payload["rwId"]
		out = append(out, payload)
	}
	return out, nil
}

// UpdateEmployeeExtra implements update_employee_extra
// (HomelandController::updateEmployeeExtraData → Person::updatePersonPosition).
// Only fjId, stay_room_time and the extra merge are writable; loyalty and
// jobType stay under update_employee_data / server rules.
func (s *Service) UpdateEmployeeExtra(ctx context.Context, accountID string, userID int64, mid string, up []map[string]any) (map[string]any, error) {
	mid = strings.TrimSpace(mid)
	if mid == "" {
		return nil, failf(1, "invalid param")
	}
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		if !s.ownsHome(role, mid) {
			return failf(1, "副本异常")
		}
		resolvedMid := s.curMid(role, mid)
		if up == nil {
			return failf(1, "invalid param")
		}
		touched := make([]string, 0)
		for _, item := range up {
			rw := empString(item, "rwId")
			employee := st.findEmployeeIn(resolvedMid, rw)
			if employee == nil {
				continue
			}
			if extra, ok := item["extra"].(map[string]any); ok {
				dst, _ := employee["extra"].(map[string]any)
				if dst == nil {
					dst = map[string]any{}
					employee["extra"] = dst
				}
				for key, value := range extra {
					dst[key] = value
				}
				touched = append(touched, rw)
			}
			if value, ok := item["fjId"]; ok && value != nil {
				employee["fjId"] = valueString(value)
			}
			if value, ok := toInt64(item["stay_room_time"]); ok {
				employee["stay_room_time"] = value
			}
		}
		st.bumpVer()
		result = map[string]any{"touched": touched}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// UpdateEmployeeData implements update_employee_data (chat, rewards and any
// other loyalty change).
func (s *Service) UpdateEmployeeData(ctx context.Context, accountID string, userID int64, mid, objID, zcType string, zcVal float64, currency int64) (map[string]any, error) {
	kind := strings.TrimSpace(zcType)
	if kind != "chat" && kind != "give" && kind != "spent" && kind != "free" {
		return nil, failf(1, "invalid param")
	}
	if currency < 0 {
		return nil, failf(1, "invalid param")
	}
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		employee := st.findEmployeeIn(mid, objID)
		if employee == nil {
			return failf(1, "没有这个人的信息。")
		}
		zcOld := float64(empInt(employee, "defaultZhongCheng"))
		loyalLimit := st.loyaltyLimitFor(employee)
		if zcOld >= float64(loyalLimit) {
			return failf(3, "%s如今已同你生死与共，忠诚度无法再提升了。", empString(employee, "name"))
		}
		job := empString(employee, "jobType")
		career, _ := s.content.Career(job)
		character, _ := s.content.Character(empString(employee, "character"))
		today := s.today()
		day := st.Daily[today]
		if day == nil {
			day = map[string]*dailyUse{}
			st.Daily[today] = day
		}
		rw := empString(employee, "rwId")
		use := day[rw]
		if use == nil {
			use = &dailyUse{}
			day[rw] = use
		}
		dayLimit := int64(0)
		// 官方 updatePersonLoyal 对所有 zc_type 都按 currency 扣银票。
		if currency > 0 {
			if role.Currency("yinpiao") < currency {
				return failf(1, "银票不足，当前只有%d银票。", role.Currency("yinpiao"))
			}
			if err := spendRoleCurrency(role, "yinpiao", currency); err != nil {
				return err
			}
		}
		if kind == "chat" {
			limit := product(career.GossipLimit, character.GossipLimit)
			if limit > 0 && use.Chat >= limit {
				return failf(2, "今日%s已经与你聊得够多了，还是明日再来吧。", empString(employee, "name"))
			}
			if zcVal < 0 {
				zcVal = 0
			}
			// 官方 Personal::updatePerson 把闲聊加成裁剪到今日上限内。
			if limit > 0 {
				if left := limit - use.Chat; zcVal >= left {
					zcVal = left
					dayLimit = 1
				}
			}
			use.Chat += zcVal
		} else if kind == "give" || kind == "spent" {
			// 官方只对 chat/give 检查每日上限; spent 是付费加忠诚度,
			// 不占用赏赐次数。
			if kind == "give" {
				limit := product(career.RewardTimes, character.RewardTimes)
				if limit > 0 && float64(use.Give) >= limit {
					return failf(2, "你今日已经赏赐够多了，还是明日再说吧。")
				}
				use.Give++
			}
			if zcVal <= 0 {
				zcVal = 1
			}
		} else if zcVal < 0 {
			zcVal = 0
		}
		zcNew := math.Min(float64(loyalLimit), zcOld+zcVal)
		if zcNew < 0 {
			zcNew = 0
		}
		employee["defaultZhongCheng"] = int64(zcNew)
		levelUp := fidelityLevel(zcNew) > fidelityLevel(zcOld)
		traits := map[string]any{}
		if levelUp {
			for _, id := range s.rollTraits(float64(empInt(employee, "traitVal")), job) {
				for slot := 1; slot <= 3; slot++ {
					key := "trait" + strconv.Itoa(slot)
					if empString(employee, key) == "" {
						employee[key] = id
						traits[key] = id
						break
					}
				}
				if len(traits) >= 3 {
					break
				}
			}
		}
		st.bumpVer()
		result = map[string]any{
			"defaultZhongCheng": int64(zcNew),
			"level_up":          levelUp,
			"trait":             traits,
			"day_limit":         dayLimit,
			"activity":          map[string]any{},
			"rwId":              rw,
			"jobType":           job,
			"level":             fidelityLevel(zcNew),
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// homebwZhongCheng 是官方珍宝 (Items.lua type=珍宝) 对应的忠诚度增长,
// 与客户端 ServantRewardLayer.lua:131-136 的 baowuAddZhongCheng 一致。
var homebwZhongCheng = map[string]float64{
	"homebw1": 50,
	"homebw2": 35,
	"homebw3": 25,
	"homebw4": 15,
}

// UseHomebw implements use_homebw (treasure reward).
func (s *Service) UseHomebw(ctx context.Context, accountID string, userID int64, mid, prID, bwID string, zcVal float64) (map[string]any, error) {
	if mid == "" || prID == "" || bwID == "" || zcVal < 0 {
		return nil, failf(1, "invalid param")
	}
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		if !s.ownsHome(role, mid) {
			return failf(1, "副本异常")
		}
		employee := st.findEmployeeIn(mid, prID)
		if employee == nil {
			return failf(1, "玩家没有此类型仆人")
		}
		rw := empString(employee, "rwId")
		day := st.Daily[s.today()]
		if day == nil {
			day = map[string]*dailyUse{}
			st.Daily[s.today()] = day
		}
		use := day[rw]
		if use == nil {
			use = &dailyUse{}
			day[rw] = use
		}
		// 官方 useHomebw: 先查每日一次 (errcode 3), 再查忠诚上限 (2)。
		if use.Bw >= 1 {
			return failf(3, "每个仆人每日仅可赏赐一次银票")
		}
		zcOld := float64(empInt(employee, "defaultZhongCheng"))
		loyalLimit := st.loyaltyLimitFor(employee)
		if zcOld >= float64(loyalLimit) {
			return failf(2, "该门客忠诚度已达到上限")
		}
		// 官方 getbwnum 只认 Redis hometreasure:<bwid> 里登记的珍宝
		// (homebw1..4)；不能拿任意背包物品冒充珍宝。
		gain, isTreasure := homebwZhongCheng[bwID]
		if !isTreasure {
			return failf(1, "需拥有珍宝才能赏赐")
		}
		owned := role.ItemCount(bwID)
		if owned < 1 {
			return failf(1, "需拥有珍宝才能赏赐")
		}
		if _, err := role.SpendItem(bwID, 1); err != nil {
			return failf(1, "需拥有珍宝才能赏赐")
		}
		if zcVal <= 0 {
			zcVal = gain
		}
		zcNew := math.Min(float64(loyalLimit), zcOld+zcVal)
		employee["defaultZhongCheng"] = int64(zcNew)
		levelUp := fidelityLevel(zcNew) > fidelityLevel(zcOld)
		traits := map[string]any{}
		if levelUp {
			for _, id := range s.rollTraits(float64(empInt(employee, "traitVal")), empString(employee, "jobType")) {
				for slot := 1; slot <= 3; slot++ {
					key := "trait" + strconv.Itoa(slot)
					if empString(employee, key) == "" {
						employee[key] = id
						traits[key] = id
						break
					}
				}
				if len(traits) >= 3 {
					break
				}
			}
		}
		use.Bw++
		st.bumpVer()
		result = map[string]any{
			"bwnum":             owned - 1,
			"defaultZhongCheng": int64(zcNew),
			"trait":             traits,
			"level_up":          levelUp,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// GuaikeReward implements get_guaike_reward aligned with the official
// HomelandController::getGuaikeReward reward table.
func (s *Service) GuaikeReward(ctx context.Context, accountID string, userID int64, isMenke int64, menkeID, mid string, _ int64) (map[string]any, error) {
	if isMenke != 0 && isMenke != 1 {
		return nil, failf(1, "参数有误")
	}
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		day := s.gameDay()
		if st.Guaike == nil || st.Guaike.Day != day {
			st.Guaike = &guaikeDaily{Day: day}
		}
		if st.Guaike.Count >= guaikeDailyLimit {
			return failf(1, "今日任务次数已达到上限")
		}
		out := map[string]any{
			"yinpiao": int64(0), "yueli": int64(0), "weiwang": int64(0),
			"activityItems": []any{}, "defaultZhongCheng": int64(0),
			"level_up": false, "trait": map[string]any{},
		}
		atLimit := true
		if isMenke == 1 {
			if menkeID == "" || mid == "" {
				return failf(1, "invalid param")
			}
			employee := st.findEmployeeIn(mid, menkeID)
			if employee == nil {
				return failf(1, "玩家没有此类型仆人")
			}
			if st.Guaike.Menke >= menkeDailyLimit {
				return failf(1, "今日门客代打次数已达到上限")
			}
			zcOld := float64(empInt(employee, "defaultZhongCheng"))
			zcNew := zcOld
			levelUp := false
			traits := map[string]any{}
			if zcOld < zhongChengMax {
				zcNew = math.Min(zhongChengMax, zcOld+float64(randomInt64(5, 10)))
				employee["defaultZhongCheng"] = int64(zcNew)
				levelUp = fidelityLevel(zcNew) > fidelityLevel(zcOld)
				if levelUp {
					for _, id := range s.rollTraits(float64(empInt(employee, "traitVal")), empString(employee, "jobType")) {
						for slot := 1; slot <= 3; slot++ {
							key := "trait" + strconv.Itoa(slot)
							if empString(employee, key) == "" {
								employee[key] = id
								traits[key] = id
								break
							}
						}
					}
				}
				atLimit = false
			}
			st.Guaike.Menke++
			out["defaultZhongCheng"] = int64(zcNew)
			out["level_up"] = levelUp
			out["trait"] = traits
		}
		conf := guaikeConf
		if isMenke == 1 {
			conf = menkeConf
		}
		index := st.Guaike.Count
		if index > int64(len(conf)-1) {
			index = int64(len(conf) - 1)
		}
		row := conf[index]
		addRoleCurrency(role, "yinpiao", row[1])
		out["yinpiao"] = row[1]
		out["weiwang"] = row[0]
		out["yueli"] = row[2]
		st.Guaike.Count++
		st.bumpVer()
		result = out
		_ = atLimit
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// gameDay mirrors the game's 05:00 local day boundary.
func (s *Service) gameDay() int64 {
	now := s.now().In(time.Local)
	start := time.Date(now.Year(), now.Month(), now.Day(), 5, 0, 0, 0, time.Local)
	if now.Before(start) {
		start = start.AddDate(0, 0, -1)
	}
	return start.Unix()
}

// GMListEmployees is the GM "view all servants" extension.
func (s *Service) GMListEmployees(ctx context.Context, accountID string, userID int64) ([]any, error) {
	role, err := s.readRole(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(st.Employees))
	for _, employee := range st.Employees {
		payload := s.personPayload(employee)
		out = append(out, map[string]any{
			"rwId": payload["rwId"], "objId": payload["objId"],
			"mid": empString(employee, "mid"), "name": payload["name"],
			"jobType": payload["jobType"], "trait1": payload["trait1"],
			"trait2": payload["trait2"], "trait3": payload["trait3"],
			"defaultZhongCheng": payload["defaultZhongCheng"],
		})
	}
	return out, nil
}

// GMSetPersonTrait is the GM trait editor extension.
func (s *Service) GMSetPersonTrait(ctx context.Context, accountID string, userID int64, mid, objID string, slot int64, traitID string) (map[string]any, error) {
	if slot < 1 || slot > 3 {
		return nil, failf(1, "槽位必须是 1/2/3")
	}
	if traitID != "" {
		if _, ok := s.content.Trait(traitID); !ok {
			return nil, failf(1, "特质 id 不存在：%s", traitID)
		}
	}
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		employee := st.findEmployeeIn(mid, objID)
		if employee == nil {
			return failf(1, "未找到该仆人（objId=%s mid=%s）", objID, mid)
		}
		employee["trait"+strconv.FormatInt(slot, 10)] = traitID
		payload := s.personPayload(employee)
		for i := 1; i <= 3; i++ {
			key := "trait" + strconv.Itoa(i)
			employee[key] = payload[key]
		}
		st.bumpVer()
		result = payload
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Service) managerCount(st *state) int {
	count := 0
	for _, employee := range st.Employees {
		if empString(employee, "jobType") == "guanjia001" {
			count++
		}
	}
	return count
}

func (s *Service) hasRoomType(role *roledata.Role, st *state, mid, roomType string) bool {
	for _, room := range s.houseRooms(role, st, mid) {
		if room.RoomType == roomType {
			return true
		}
	}
	return false
}

// assignRooms gives every employee a room that exists in the current layout.
func (s *Service) assignRooms(role *roledata.Role, st *state, mid string) bool {
	employees := st.employeesForMid(mid)
	if len(employees) == 0 {
		return false
	}
	rooms := s.houseRooms(role, st, mid)
	if len(rooms) == 0 {
		// 拿不到房间集合时清空 fjId，避免把旧房型房间号继续下发（G7-407）。
		changed := false
		for _, employee := range employees {
			if empString(employee, "fjId") != "" {
				employee["fjId"] = ""
				changed = true
			}
		}
		return changed
	}
	ids := map[string]struct{}{}
	for _, room := range rooms {
		ids[room.FjID] = struct{}{}
	}
	used := map[string]int{}
	changed := false
	for _, employee := range employees {
		fjid := empString(employee, "fjId")
		if fjid != "" {
			if _, ok := ids[fjid]; ok {
				used[fjid]++
				continue
			}
		}
		fjid = s.pickRoom(rooms, empString(employee, "jobType"), used)
		if fjid != "" {
			employee["fjId"] = fjid
			used[fjid]++
			changed = true
		}
	}
	return changed
}

func (s *Service) pickRoom(rooms []HouseRoom, job string, used map[string]int) string {
	if len(rooms) == 0 {
		return ""
	}
	want := doorRoomType
	if job != "guanjia001" {
		if jobRow, ok := s.content.Job(job); ok {
			want = jobRow.RoomType
		}
	}
	indoor := make([]HouseRoom, 0, len(rooms))
	for _, room := range rooms {
		switch room.RoomType {
		case "tsfangjian001", "tsfangjian002", "tsfangjian003":
			continue
		}
		indoor = append(indoor, room)
	}
	candidates := make([]HouseRoom, 0)
	if want != "" {
		for _, room := range rooms {
			if room.RoomType == want {
				candidates = append(candidates, room)
			}
		}
	}
	if len(candidates) == 0 {
		for _, room := range indoor {
			if room.RoomType != doorRoomType {
				candidates = append(candidates, room)
			}
		}
	}
	if len(candidates) == 0 {
		candidates = indoor
	}
	if len(candidates) == 0 {
		candidates = rooms
	}
	for _, room := range candidates {
		if used[room.FjID] == 0 {
			return room.FjID
		}
	}
	return candidates[0].FjID
}
