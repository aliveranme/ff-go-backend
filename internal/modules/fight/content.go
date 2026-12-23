package fight

import "hash/fnv"

// opponentNames 是合成对手的名字池。官方对手来自
// fzjh:fight:queue (观战玩家) 或 Robot::generateRobot; 本模块没有真实
// 观战队列, 按 fid/回合稳定挑选一个名字并套用玩家档模板。
var opponentNames = []string{
	"风清扬", "独孤求败", "东方不败", "令狐冲", "任我行",
	"岳不群", "左冷禅", "向问天", "任盈盈", "田伯光",
	"公孙止", "裘千仞", "欧阳锋", "洪七公", "黄药师",
	"一灯大师", "周伯通", "梅超风", "陈玄风", "陆乘风",
}

var opponentSexes = []string{"男", "女"}

var opponentFamilies = []struct {
	ID     string
	Menpai string
}{
	{"huashan", "华山派"},
	{"shaolin", "少林派"},
	{"wudang", "武当派"},
	{"gaibang", "丐帮"},
	{"riyue", "日月神教"},
	{"gumu", "古墓派"},
	{"emei", "峨眉派"},
	{"youxia", "游侠"},
}

func hash64(parts ...string) int64 {
	h := fnv.New64a()
	for _, part := range parts {
		_, _ = h.Write([]byte(part))
		_, _ = h.Write([]byte{'|'})
	}
	return int64(h.Sum64() & 0x7fffffffffffffff)
}

func pickName(seed int64) string {
	return opponentNames[int(seed%int64(len(opponentNames)))]
}
