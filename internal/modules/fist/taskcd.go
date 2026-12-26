package fist

import "time"

// fixedCD 是官方 tasks.lua 里 cd 数组 [3, count, weekday, hour, minute, second]
// 的语义化结果：Fixed(3) 表示在每周 weekday 的 hour:minute:second 刷新，
// 一个周期内最多完成 count 次。
//
// 当前 tasks.json 快照只保留了 cdType/cdSeconds，没有保存 Fixed 的四个参数；
// 下面这张表逐条来自官方客户端 res/script/fistFoot/tasks.lua（base APK 与
// hotupdate 2.1.02 相同），共 51 条 cdType=3 任务，不猜测/补写任何数值。
type fixedCD struct {
	Count   int64
	Weekday int64 // 1=周一 .. 7=周日（官方 PHP date('w')，0 视作 7）
	Hour    int64
	Minute  int64
	Second  int64
}

var fixedCDByTask = map[string]fixedCD{
	"108010101":   {Count: 1, Weekday: 3, Hour: 0, Minute: 0, Second: 0},
	"108010102":   {Count: 1, Weekday: 3, Hour: 0, Minute: 0, Second: 0},
	"108010103":   {Count: 1, Weekday: 3, Hour: 0, Minute: 0, Second: 0},
	"108010201":   {Count: 1, Weekday: 3, Hour: 0, Minute: 0, Second: 0},
	"108010202":   {Count: 1, Weekday: 3, Hour: 0, Minute: 0, Second: 0},
	"108010203":   {Count: 1, Weekday: 3, Hour: 0, Minute: 0, Second: 0},
	"108010301":   {Count: 1, Weekday: 3, Hour: 0, Minute: 0, Second: 0},
	"108010302":   {Count: 1, Weekday: 3, Hour: 0, Minute: 0, Second: 0},
	"108010303":   {Count: 1, Weekday: 3, Hour: 0, Minute: 0, Second: 0},
	"108010401":   {Count: 1, Weekday: 3, Hour: 0, Minute: 0, Second: 0},
	"108010402":   {Count: 1, Weekday: 3, Hour: 0, Minute: 0, Second: 0},
	"108010403":   {Count: 1, Weekday: 3, Hour: 0, Minute: 0, Second: 0},
	"108010501":   {Count: 1, Weekday: 3, Hour: 0, Minute: 0, Second: 0},
	"108010502":   {Count: 1, Weekday: 3, Hour: 0, Minute: 0, Second: 0},
	"108010503":   {Count: 1, Weekday: 3, Hour: 0, Minute: 0, Second: 0},
	"108020101":   {Count: 1, Weekday: 4, Hour: 0, Minute: 0, Second: 0},
	"108020102":   {Count: 1, Weekday: 4, Hour: 0, Minute: 0, Second: 0},
	"108020201":   {Count: 1, Weekday: 4, Hour: 0, Minute: 0, Second: 0},
	"108020202":   {Count: 1, Weekday: 4, Hour: 0, Minute: 0, Second: 0},
	"108020301":   {Count: 1, Weekday: 4, Hour: 0, Minute: 0, Second: 0},
	"108020302":   {Count: 1, Weekday: 4, Hour: 0, Minute: 0, Second: 0},
	"108020401":   {Count: 1, Weekday: 4, Hour: 0, Minute: 0, Second: 0},
	"108020402":   {Count: 1, Weekday: 4, Hour: 0, Minute: 0, Second: 0},
	"108020501":   {Count: 1, Weekday: 4, Hour: 0, Minute: 0, Second: 0},
	"108020502":   {Count: 1, Weekday: 4, Hour: 0, Minute: 0, Second: 0},
	"108020601":   {Count: 1, Weekday: 4, Hour: 0, Minute: 0, Second: 0},
	"50108010101": {Count: 1, Weekday: 1, Hour: 0, Minute: 0, Second: 0},
	"50108010102": {Count: 1, Weekday: 1, Hour: 0, Minute: 0, Second: 0},
	"50108010103": {Count: 9, Weekday: 1, Hour: 0, Minute: 0, Second: 0},
	"50108010201": {Count: 1, Weekday: 1, Hour: 0, Minute: 0, Second: 0},
	"50108010202": {Count: 1, Weekday: 1, Hour: 0, Minute: 0, Second: 0},
	"50108010203": {Count: 9, Weekday: 1, Hour: 0, Minute: 0, Second: 0},
	"50108010301": {Count: 1, Weekday: 1, Hour: 0, Minute: 0, Second: 0},
	"50108010302": {Count: 1, Weekday: 1, Hour: 0, Minute: 0, Second: 0},
	"50108010303": {Count: 9, Weekday: 1, Hour: 0, Minute: 0, Second: 0},
	"50108010401": {Count: 1, Weekday: 1, Hour: 0, Minute: 0, Second: 0},
	"50108010402": {Count: 1, Weekday: 1, Hour: 0, Minute: 0, Second: 0},
	"50108010403": {Count: 9, Weekday: 1, Hour: 0, Minute: 0, Second: 0},
	"50108010501": {Count: 1, Weekday: 1, Hour: 0, Minute: 0, Second: 0},
	"50108010502": {Count: 1, Weekday: 1, Hour: 0, Minute: 0, Second: 0},
	"50108010503": {Count: 9, Weekday: 1, Hour: 0, Minute: 0, Second: 0},
	"60108020001": {Count: 1, Weekday: 1, Hour: 0, Minute: 0, Second: 0},
	"60108020002": {Count: 1, Weekday: 1, Hour: 0, Minute: 0, Second: 0},
	"60108020003": {Count: 12, Weekday: 1, Hour: 0, Minute: 0, Second: 0},
	"60408040101": {Count: 1, Weekday: 1, Hour: 0, Minute: 0, Second: 0},
	"60408040102": {Count: 1, Weekday: 1, Hour: 0, Minute: 0, Second: 0},
	"60408040103": {Count: 1, Weekday: 1, Hour: 0, Minute: 0, Second: 0},
	"60408040104": {Count: 1, Weekday: 1, Hour: 0, Minute: 0, Second: 0},
	"60408040105": {Count: 1, Weekday: 1, Hour: 0, Minute: 0, Second: 0},
	"60408040106": {Count: 1, Weekday: 1, Hour: 0, Minute: 0, Second: 0},
	"60408040107": {Count: 1, Weekday: 1, Hour: 0, Minute: 0, Second: 0},
}

// fixedCDFor 返回任务的 Fixed 冷却配置；非 Fixed 或表中没有时返回 false。
func fixedCDFor(task taskConfig) (fixedCD, bool) {
	if task.CDType != 3 {
		return fixedCD{}, false
	}
	cfg, ok := fixedCDByTask[task.ID]
	return cfg, ok
}

// fixedPeriod 复刻官方 PHP mktime(cd[3],cd[4],cd[5],m,d+cd[2]-currDay,Y) 的
// 周期计算：返回当前 now 所在的 [start, end) 周期（7 天）。
func fixedPeriod(cfg fixedCD, now time.Time) (int64, int64) {
	current := int(now.Weekday())
	if current == 0 {
		current = 7
	}
	year, month, day := now.Date()
	setTime := time.Date(year, month, day+int(cfg.Weekday)-current,
		int(cfg.Hour), int(cfg.Minute), int(cfg.Second), 0, now.Location())
	if now.Before(setTime) {
		return setTime.AddDate(0, 0, -7).Unix(), setTime.Unix()
	}
	return setTime.Unix(), setTime.AddDate(0, 0, 7).Unix()
}

// fixedFinishedInPeriod 统计 record.Finishes 中落在 [start,end) 的完成次数。
func fixedFinishedInPeriod(record *taskRecord, start, end int64) int64 {
	if record == nil {
		return 0
	}
	var count int64
	for _, at := range record.Finishes {
		if at >= start && at < end {
			count++
		}
	}
	return count
}

func trimFinishes(values []int64) []int64 {
	const keep = 64
	if len(values) <= keep {
		return values
	}
	return append([]int64(nil), values[len(values)-keep:]...)
}
