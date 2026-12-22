package fight

import (
	"fmt"
	"hash/fnv"
	"strconv"
)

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

// messageTemplates 模拟官方 FightMessage::log 生成战报文案
// (tbl_fight_log). 官方按胜负/逃跑/告辞分支随机挑一句并带颜色标记,
// 这里用固定模板 + 玩家名生成 6 条可读战报, 不依赖数据库。
var messageTemplates = []string{
	"HIY%sNOR 在擂台上连胜数场，台下喝彩声不绝。",
	"%s 一招「飞龙在天」正中对手胸口，围观群雄齐声叫好。",
	"RED%sNOR 与对手鏖战数十回合，最终一记擒拿手锁定胜局。",
	"%s 抱拳环视四周，笑道：“承让了。”",
	"HIG%sNOR 被对手逼到台边，却反手一剑扭转乾坤。",
	"%s 跳下擂台，整了整衣襟，飘然而去。",
}

func hash64(parts ...string) int64 {
	h := fnv.New64a()
	for _, part := range parts {
		_, _ = h.Write([]byte(part))
		_, _ = h.Write([]byte{'|'})
	}
	return int64(h.Sum64() & 0x7fffffffffffffff)
}

// watchCount 对应官方 zSize(fzjh:fight:queue), 少于 50 时随机放大到
// 50..100; 这里用稳定的伪随机, 同一玩家同一天读数一致。
func watchCount(userID int64, day string) int64 {
	return 50 + hash64(strconv.FormatInt(userID, 10), day)%51
}

// watchMessages 生成 get_fight_msg 的 watch_msg 数组。
func watchMessages(name string) []map[string]any {
	out := make([]map[string]any, 0, len(messageTemplates))
	for _, tmpl := range messageTemplates {
		out = append(out, map[string]any{"msg": fmt.Sprintf(tmpl, name)})
	}
	return out
}

func pickName(seed int64) string {
	return opponentNames[int(seed%int64(len(opponentNames)))]
}
