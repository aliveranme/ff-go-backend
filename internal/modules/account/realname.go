package account

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// 身份证规则按 GB 11643-1999: 17 位数字 + 校验位 (数字或 X)。
// 官方 UserController::newRealNameAuth 把数据转给国家新闻出版署防沉迷接口;
// 本服没有接入资质 (appId/bizId/白名单出口 IP), 所以这里只做本地格式、
// 校验位与年龄校验, 不冒充国家系统返回"认证通过"以外的结果。
var idCardPattern = regexp.MustCompile(`^\d{17}[\dXx]$`)

var idCardWeights = [17]int{7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2}

const idCardCheckCodes = "10X98765432"

type idCardInfo struct {
	Adult bool
	Age   int
}

// parseChineseID 校验 18 位身份证的格式、出生日期与校验位。
func parseChineseID(id string, now time.Time) (idCardInfo, bool) {
	id = strings.TrimSpace(id)
	if !idCardPattern.MatchString(id) {
		return idCardInfo{}, false
	}
	sum := 0
	for i, weight := range idCardWeights {
		sum += int(id[i]-'0') * weight
	}
	expected := idCardCheckCodes[sum%11]
	last := id[17]
	if last == 'x' {
		last = 'X'
	}
	if last != expected {
		return idCardInfo{}, false
	}

	year, err := strconv.Atoi(id[6:10])
	if err != nil {
		return idCardInfo{}, false
	}
	month, err := strconv.Atoi(id[10:12])
	if err != nil {
		return idCardInfo{}, false
	}
	day, err := strconv.Atoi(id[12:14])
	if err != nil {
		return idCardInfo{}, false
	}
	birth := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.Local)
	if birth.Year() != year || int(birth.Month()) != month || birth.Day() != day {
		return idCardInfo{}, false
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	if birth.After(today) {
		return idCardInfo{}, false
	}
	age := today.Year() - birth.Year()
	if today.Month() < birth.Month() || (today.Month() == birth.Month() && today.Day() < birth.Day()) {
		age--
	}
	if age < 0 || age > 120 {
		return idCardInfo{}, false
	}
	return idCardInfo{Adult: age >= 18, Age: age}, true
}

// maskName 保留姓, 名全部打码 (最多三个星)。
func maskName(name string) string {
	runes := []rune(strings.TrimSpace(name))
	switch len(runes) {
	case 0:
		return ""
	case 1:
		return "*"
	}
	stars := len(runes) - 1
	if stars > 3 {
		stars = 3
	}
	return string(runes[0]) + strings.Repeat("*", stars)
}

// maskIDCard 保留前 6 位地区码与后 4 位, 中间打码。
func maskIDCard(id string) string {
	id = strings.TrimSpace(id)
	if len(id) <= 10 {
		return strings.Repeat("*", len(id))
	}
	return id[:6] + strings.Repeat("*", len(id)-10) + id[len(id)-4:]
}

// adultLabel 是客户端实名面板显示的成年/未成年文本。
func adultLabel(adult bool) string {
	if adult {
		return "成年"
	}
	return "未成年"
}
