package meridian

import (
	"errors"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// ActivateAllHidden 是 GM「一键开启隐脉」的域内实现: 按官方内嵌配表打开
// 全部玄脉图/窍关与玄络，并写入 `_meridian` 与客户端镜像 hiddenMeridianData。
// 它只动本域拥有的 _meridian/hiddenMeridianData，并设置 `_flags["GM_隐脉全开"]`
// 让客户端删除条件短路。返回客户端需要的摘要。
func ActivateAllHidden(role *roledata.Role, now time.Time) (map[string]any, error) {
	if role == nil {
		return nil, errors.New("meridian: nil role")
	}
	content, err := loadContent()
	if err != nil {
		return nil, err
	}
	state := loadHidden(content, role, now)
	// 最新玄脉图 = class 最大的图 (与客户端默认前进方向一致)。
	maxClass := -1
	chartID := state.ChartID
	for _, chart := range content.charts {
		if chart.Class > maxClass || (chart.Class == maxClass && chart.ID > chartID) {
			maxClass = chart.Class
			chartID = chart.ID
		}
	}
	if chartID != "" {
		state.ChartID = chartID
	}
	already := state.BreakThrough.Active == false && state.Acupoint.Active == false && !state.YuQi && state.YuQiChart == ""
	for _, acupoint := range content.acupoints {
		owner := content.acupointChart[acupoint.ID]
		if owner == "" {
			owner = state.ChartID
		}
		if !containsString(state.Activated[owner], acupoint.ID) {
			already = false
		}
		state.Activated[owner] = appendUnique(state.Activated[owner], acupoint.ID)
	}
	for _, link := range content.links {
		if !containsString(state.Buffs, link.ID) {
			already = false
		}
		state.Buffs = appendUnique(state.Buffs, link.ID)
	}
	if !already {
		state.Version++
	}
	state.BreakThrough = newSlot()
	state.Acupoint = newSlot()
	state.YuQi = false
	state.YuQiChart = ""
	if err := saveHidden(role, state); err != nil {
		return nil, err
	}
	if mirror, ok := role.Doc[clientMirrorKey].(map[string]any); ok {
		delete(mirror, "currAcupointId")
	}
	flags, _ := role.Doc["_flags"].(map[string]any)
	if flags == nil {
		flags = map[string]any{}
		role.Doc["_flags"] = flags
	}
	flags["GM_隐脉全开"] = int64(1)
	mirror, _ := role.Doc[clientMirrorKey].(map[string]any)
	return map[string]any{
		"hiddenMeridianData": mirror,
		"chartId":            state.ChartID,
		"acupoints":          len(content.acupoints),
		"buffs":              len(content.links),
		"version":            state.Version,
		"already":            already,
	}, nil
}
