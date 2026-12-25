package social

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// 每日师门声望上限: 她表里没有数值, Python 用常量 500 (只影响 upper 提示)。
const prestigeDailyCap int64 = 500

var (
	phonePattern  = regexp.MustCompile(`^\d{11}$`)
	idcardPattern = regexp.MustCompile(`^\d{17}[\dXx]$`)
	codePattern   = regexp.MustCompile(`^\d{4,6}$`)
)

// giftRequest 是 send_gift 的上行 (HttpManager.lua:2984)。
type giftRequest struct {
	ToUID       string
	Gift        string
	Num         int64
	AddIntimacy int64
	AddPrestige int64
}

// pendingGifts 读"from 送给我的礼物"。
func (s *Service) pendingGifts(ctx context.Context, accountID string, userID int64, from string) ([]giftItem, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("social: loading role %q/%d: %w", accountID, userID, err)
	}
	st := socialOf(role)
	if from == "" {
		out := []giftItem{}
		for _, gifts := range st.GiftsIn {
			out = append(out, gifts...)
		}
		return out, nil
	}
	gifts := st.GiftsIn[from]
	if gifts == nil {
		// 客户端用 MapIsEmpty 判空: 必须是空数组而不是 null。
		gifts = []giftItem{}
	}
	return gifts, nil
}

// receiveGifts 收下礼物: 物品进档, 待收槽清空 (TeacherFamilyModule.lua:251-268 读 gainGifts)。
//
// 物品在角色锁之外经 economy 落账: economy 自己会拿同一把角色锁, 锁内重入会死锁。
func (s *Service) receiveGifts(ctx context.Context, accountID string, userID int64, from string) (map[string]any, error) {
	var gains []giftItem
	err := s.mutateSocial(ctx, accountID, userID, func(_ *roledata.Role, st *socialState) error {
		if from == "" {
			for key, gifts := range st.GiftsIn {
				gains = append(gains, gifts...)
				st.GiftsIn[key] = []giftItem{}
			}
		} else {
			gains = append(gains, st.GiftsIn[from]...)
			st.GiftsIn[from] = []giftItem{}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, gift := range gains {
		if gift.Gift == "" || gift.Num <= 0 {
			continue
		}
		if err := s.grantItem(ctx, accountID, userID, gift.Gift, gift.Num); err != nil {
			// 发不出去就把这一份放回待收槽, 客户端重试即可再领。
			_ = s.mutateSocial(ctx, accountID, userID, func(_ *roledata.Role, st *socialState) error {
				st.GiftsIn[gift.From] = append(st.GiftsIn[gift.From], gift)
				return nil
			})
			return nil, err
		}
	}
	rows := make([]map[string]any, 0, len(gains))
	for _, gift := range gains {
		rows = append(rows, map[string]any{
			"gift": gift.Gift, "num": gift.Num, "from_uid": gift.From,
		})
	}
	return map[string]any{"gainGifts": rows}, nil
}

// grantItem 落物品: 优先走 economy (本仓库的物品账入口), 未注入时直接写角色档。
func (s *Service) grantItem(ctx context.Context, accountID string, userID int64, itemID string, num int64) error {
	if num <= 0 {
		return nil
	}
	if s.economy != nil {
		if _, err := s.economy.AddItem(ctx, accountID, userID, itemID, num); err != nil {
			return fmt.Errorf("social: granting item %s x%d: %w", itemID, num, err)
		}
		return nil
	}
	if err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		role.AddItem(itemID, num)
		return nil
	}); err != nil {
		return fmt.Errorf("social: granting item %s x%d: %w", itemID, num, err)
	}
	return nil
}

// SendGift 实现 send_gift: 每日每个对象一次, 礼物进对方待收槽, 亲密度/声望按上行记账。
func (s *Service) SendGift(ctx context.Context, accountID string, userID int64, req giftRequest) (map[string]any, error) {
	to := strings.TrimSpace(req.ToUID)
	gift := strings.TrimSpace(req.Gift)
	if to == "" {
		return nil, fail("收礼人不存在")
	}
	if gift == "" {
		return nil, fail("礼物不存在")
	}
	if !s.content.giftKnown(gift) {
		return nil, fail("没有这件礼物")
	}
	num := req.Num
	if num < 1 {
		num = 1
	}
	recipientAccount, recipientID, ok := s.recipient(ctx, accountID, to)
	if !ok {
		return nil, fail("对方不在本服")
	}
	if _, err := s.roles.Load(ctx, recipientAccount, recipientID); err != nil {
		return nil, fail("对方不在本服")
	}

	today := s.today()
	uid := strconv.FormatInt(userID, 10)
	var total int64
	err := s.mutateSocial(ctx, accountID, userID, func(_ *roledata.Role, st *socialState) error {
		if st.SentGiftDay[to] == today {
			return failCode(2, "您今日已对TA送过一次礼物了。")
		}
		st.SentGiftDay[to] = today
		if req.AddIntimacy != 0 {
			total = st.Intimacy[to] + req.AddIntimacy
			if total < 0 {
				total = 0
			}
			st.Intimacy[to] = total
		} else {
			total = st.Intimacy[to]
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// 对方的待收槽 + 双向亲密度 (同一本账)。
	if err := s.mutateSocial(ctx, recipientAccount, recipientID, func(_ *roledata.Role, st *socialState) error {
		st.GiftsIn[uid] = append(st.GiftsIn[uid], giftItem{
			Gift: gift, Num: num, From: uid, TS: s.now().Unix(),
		})
		if req.AddIntimacy != 0 {
			st.Intimacy[uid] = total
		}
		return nil
	}); err != nil {
		return nil, err
	}

	// 声望: 客户端算好 addPrestige 上行 (期望礼物 +20 / 非期望 +5), 服务端只落账。
	balance, err := s.applyPrestige(ctx, accountID, userID, req.AddPrestige, "gift-"+to+"-"+today)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"addIntimacy":   req.AddIntimacy,
		"addPrestige":   req.AddPrestige,
		"totalIntimacy": total,
		"intimacy":      total,
		"prestige":      balance,
	}, nil
}

// applyPrestige 增减师门声望 (唯一账本是钱包), 返回落账后的余额。
func (s *Service) applyPrestige(ctx context.Context, accountID string, userID int64, delta int64, tag string) (int64, error) {
	if delta > 0 {
		if err := s.credit(ctx, "prestige-"+tag, accountID, userID, "prestige", delta, "social"); err != nil {
			return 0, err
		}
	} else if delta < 0 {
		if err := s.debit(ctx, "prestige-"+tag, accountID, userID, "prestige", -delta, "social"); err != nil {
			return 0, err
		}
	}
	return s.balance(ctx, accountID, userID, "prestige")
}

// roleFamily 读角色师门名 (读不到返回空, 头衔按全门派下发)。
func (s *Service) roleFamily(ctx context.Context, accountID string, userID int64) string {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return ""
	}
	return familyName(role)
}

// UserIntimacy 实现 get_user_intimacy (TeacherFamilyModule:509 读 intimacyList[userid])。
func (s *Service) UserIntimacy(ctx context.Context, accountID string, userID int64, to string) (map[string]any, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("social: loading role: %w", err)
	}
	st := socialOf(role)
	value := st.Intimacy[to]
	return map[string]any{"userid": to, "intimacy": value, "total": value}, nil
}

// UpdateIntimacy 实现 update_user_intimacy: 双向累加 (对方不可解析时只记本角色)。
func (s *Service) UpdateIntimacy(ctx context.Context, accountID string, userID int64, to string, delta int64, event string) (map[string]any, error) {
	to = strings.TrimSpace(to)
	if to == "" {
		return nil, fail("目标不存在")
	}
	uid := strconv.FormatInt(userID, 10)
	var total int64
	if err := s.mutateSocial(ctx, accountID, userID, func(_ *roledata.Role, st *socialState) error {
		total = st.Intimacy[to] + delta
		if total < 0 {
			total = 0
		}
		st.Intimacy[to] = total
		return nil
	}); err != nil {
		return nil, err
	}
	if recipientAccount, recipientID, ok := s.recipient(ctx, accountID, to); ok {
		if err := s.mutateSocial(ctx, recipientAccount, recipientID, func(_ *roledata.Role, st *socialState) error {
			st.Intimacy[uid] = total
			return nil
		}); err != nil {
			s.log.Warn("social: reciprocal intimacy write failed", "to", to, "err", err)
		}
	}
	return map[string]any{
		"userid": to, "intimacy": total, "total": total,
		"add": delta, "event": event, "clientIntimacy": total,
	}, nil
}

// Prestige 实现 get_user_prestige (FamilyPrestige / TeacherLayer:refreshPrestige 读 total/title)。
func (s *Service) Prestige(ctx context.Context, accountID string, userID int64, menpai string) (map[string]any, error) {
	total, err := s.balance(ctx, accountID, userID, "prestige")
	if err != nil {
		return nil, err
	}
	if menpai == "" {
		menpai = s.roleFamily(ctx, accountID, userID)
	}
	titles := s.content.titlesFor(total, menpai)
	return map[string]any{
		"total": total, "prestige": total, "num": 0,
		"title": titles, "menpai": menpai, "rank": 1,
		"weiwang": 0, "list": []any{},
	}, nil
}

// AddPrestige 实现 add_user_prestige: 每日上限只影响 upper 提示 (官方行为)。
func (s *Service) AddPrestige(ctx context.Context, accountID string, userID int64, add int64, event, menpai string) (map[string]any, error) {
	today := s.today()
	var got int64
	var upper bool
	if err := s.mutateSocial(ctx, accountID, userID, func(_ *roledata.Role, st *socialState) error {
		if st.PrestigeDay != today {
			st.PrestigeDay = today
			st.PrestigeGot = 0
		}
		if add > 0 {
			st.PrestigeGot += add
		}
		got = st.PrestigeGot
		upper = got >= prestigeDailyCap
		return nil
	}); err != nil {
		return nil, err
	}
	previous := got
	if add > 0 {
		previous = got - add
	}
	balance, err := s.applyPrestige(ctx, accountID, userID, add, idKey("add", today, previous))
	if err != nil {
		return nil, err
	}
	if menpai == "" {
		menpai = s.roleFamily(ctx, accountID, userID)
	}
	return map[string]any{
		"num": add, "total": balance, "title": s.content.titlesFor(balance, menpai),
		"upper": upper, "event": event, "todayGet": got,
	}, nil
}

// GroupRank 实现 get_group_rank: 同门名单缺失时只回自己一条 (data 必须是数组)。
func (s *Service) GroupRank(ctx context.Context, accountID string, userID int64) ([]any, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("social: loading role: %w", err)
	}
	total, err := s.balance(ctx, accountID, userID, "prestige")
	if err != nil {
		return nil, err
	}
	return []any{map[string]any{
		"userid":   strconv.FormatInt(userID, 10),
		"name":     roleName(role, userID),
		"kongfu":   0,
		"prestige": strconv.FormatInt(total, 10),
		"total":    total,
		"rank":     1,
	}}, nil
}

// UserGroup 实现 get_user_group: 裸数组, 元素 {userid,name,sex,lv}。
func (s *Service) UserGroup(ctx context.Context, accountID string, userID int64) ([]any, error) {
	var rows []any
	err := s.mutateSocial(ctx, accountID, userID, func(role *roledata.Role, st *socialState) error {
		s.ensureGroup(role, st)
		rows = make([]any, 0, len(st.Group))
		for _, member := range st.Group {
			looks, age := member.Looks, member.Age
			if looks <= 0 || age <= 0 {
				if npc, ok := s.content.NPCByName(member.Name); ok {
					if looks <= 0 {
						looks = npc.Looks
					}
					if age <= 0 {
						age = npc.Age
					}
				}
			}
			rows = append(rows, map[string]any{
				"userid": member.UserID, "name": member.Name,
				"sex": member.Sex, "lv": member.Lv,
				"looks": looks, "age": age,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// AllIntimacy 实现 get_all_intimacy: 裸数组, 每个同门一条 (缺一条客户端会 assert)。
func (s *Service) AllIntimacy(ctx context.Context, accountID string, userID int64) ([]any, error) {
	var rows []any
	err := s.mutateSocial(ctx, accountID, userID, func(role *roledata.Role, st *socialState) error {
		s.ensureGroup(role, st)
		rows = make([]any, 0, len(st.Group))
		for _, member := range st.Group {
			key := strconv.FormatInt(member.UserID, 10)
			value := member.Intimacy
			if recorded, ok := st.Intimacy[key]; ok {
				value = recorded
			}
			rows = append(rows, map[string]any{"userid": member.UserID, "intimacy": value})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// WishList 实现 get_wish_list/{type}: type=2 是"查看别人的愿", 其余是自己的。
//
// 别人的愿需要全局 uid → 角色索引; 没有索引时回空数组 (面板显示"暂时没有祈福"),
// 见 doc.go 的缺口清单。
func (s *Service) WishList(ctx context.Context, accountID string, userID int64, which string) ([]any, error) {
	if which == "2" {
		return []any{}, nil
	}
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("social: loading role: %w", err)
	}
	st := socialOf(role)
	rows := make([]any, 0, len(st.Wishes))
	for _, wish := range st.Wishes {
		rows = append(rows, map[string]any{
			"record_id":    wish.RecordID,
			"wish_type":    wish.WishType,
			"wish_id":      wish.WishID,
			"create_time":  formatTime(wish.CreateTS),
			"wished_times": wish.WishedTimes,
			"total_wish":   wish.TotalWish,
			"userid":       strconv.FormatInt(userID, 10),
		})
	}
	return rows, nil
}

// wishRequest 是 upload_wish_data 的上行 (PrayTreeLayer.lua:170-172)。
type wishRequest struct {
	WishID    string
	WishType  string
	WishValue int64
	Menpai    string
	Lv        int64
	Sex       string
	Looks     int64
	Portrait  string
	Yueka     bool
}

// UploadWish 实现 upload_wish_data: 客户端表里没有的 wish_id 直接拒绝 (改包防护)。
func (s *Service) UploadWish(ctx context.Context, accountID string, userID int64, req wishRequest) (map[string]any, error) {
	wishID := strings.TrimSpace(req.WishID)
	known, ok := s.content.prayItem(wishID)
	if !ok {
		return nil, fail("祈福物品不存在")
	}
	wishType := strings.TrimSpace(req.WishType)
	if wishType == "" {
		wishType = known.Type
	}
	value := req.WishValue
	if value <= 0 {
		value = known.Value
	}
	uid := strconv.FormatInt(userID, 10)
	now := s.now().Unix()
	var recordID, total int64
	err := s.mutateSocial(ctx, accountID, userID, func(role *roledata.Role, st *socialState) error {
		recordID = (now%1000000)*1000 + randomSuffix()
		total = int64(len(st.Wishes)) + 1
		st.Wishes = append(st.Wishes, wishRecord{
			RecordID:    recordID,
			WishID:      wishID,
			WishType:    wishType,
			Value:       value,
			Tape:        known.Tape,
			CreateTS:    now,
			WishedUsers: []string{},
			TotalWish:   total,
			UserID:      uid,
			Name:        roleName(role, userID),
			RealMenpai:  req.Menpai,
			Lv:          req.Lv,
			Sex:         defaultSex(req.Sex),
			Looks:       req.Looks,
			Portrait:    req.Portrait,
			Yueka:       req.Yueka,
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"total_wish": total, "record_id": recordID, "wish_type": wishType}, nil
}

// RecordWish 实现 record_wished_data: 同一 uid 只能祝福一次。
func (s *Service) RecordWish(ctx context.Context, accountID string, userID int64, recordID int64, owner string) (map[string]any, error) {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return nil, fail("该祈福已不存在")
	}
	ownerAccount, ownerID, ok := s.recipient(ctx, accountID, owner)
	if !ok {
		return nil, fail("该祈福已不存在")
	}
	uid := strconv.FormatInt(userID, 10)
	var times int64
	err := s.mutateSocial(ctx, ownerAccount, ownerID, func(_ *roledata.Role, st *socialState) error {
		for i := range st.Wishes {
			wish := &st.Wishes[i]
			if wish.RecordID != recordID {
				continue
			}
			for _, wished := range wish.WishedUsers {
				if wished == uid {
					return fail("你已经祝福过TA了")
				}
			}
			wish.WishedUsers = append(wish.WishedUsers, uid)
			wish.WishedTimes++
			times = wish.WishedTimes
			return nil
		}
		return fail("该祈福已不存在")
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"record_id": recordID, "wished_times": times, "userid": owner}, nil
}

// AddQixiRecord 实现 add_qixi_record: uploadStr 是"天数;左npc;右npc;等级;文本键"整串。
func (s *Service) AddQixiRecord(ctx context.Context, accountID string, userID int64, uploadStr string, ratio int64) (map[string]any, error) {
	parts := make([]string, 0, 6)
	for _, part := range strings.Split(uploadStr, ";") {
		if part != "" {
			parts = append(parts, part)
		}
	}
	if len(parts) < 5 {
		return nil, fail("数据格式有误")
	}
	day, err := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
	if err != nil || day <= 0 {
		day = 1
	}
	if ratio <= 0 {
		ratio = 1
	}
	row := qixiRecord{Day: day, Info: strings.Join(parts[:5], ";"), Ratio: ratio}
	var total int64
	if err := s.mutateSocial(ctx, accountID, userID, func(_ *roledata.Role, st *socialState) error {
		for int64(len(st.Qixi)) < day {
			st.Qixi = append(st.Qixi, []qixiRecord{})
		}
		st.Qixi[day-1] = append(st.Qixi[day-1], row)
		for _, entries := range st.Qixi {
			total += int64(len(entries))
		}
		return nil
	}); err != nil {
		return nil, err
	}
	levels, _ := strconv.ParseInt(strings.TrimSpace(parts[3]), 10, 64)
	return map[string]any{
		"day": day, "levels": levels, "record": row, "total": total,
	}, nil
}

// QixiRecords 实现 get_qixi_record: 按天分页的二维数组 (QiXiUtil:createResultDataList)。
func (s *Service) QixiRecords(ctx context.Context, accountID string, userID int64) ([][]qixiRecord, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("social: loading role: %w", err)
	}
	st := socialOf(role)
	if st.Qixi == nil {
		return [][]qixiRecord{}, nil
	}
	return st.Qixi, nil
}

// RealnameSend 实现 realname_send: 安全桩, 不真的发短信, 只回 60 秒有效期。
func (s *Service) RealnameSend(phone string) (map[string]any, error) {
	phone = strings.TrimSpace(phone)
	if !phonePattern.MatchString(phone) {
		return nil, fail("手机号格式有误")
	}
	return map[string]any{
		"expired_time": s.now().Unix() + 60,
		"phone":        phone,
	}, nil
}

// RealnameAuth 实现 realname_auth: 只做格式/生日校验, 不接公安实名接口 (安全桩)。
func (s *Service) RealnameAuth(ctx context.Context, accountID string, userID int64, name, idcard, phone, code string) (map[string]any, error) {
	name = strings.TrimSpace(name)
	idcard = strings.TrimSpace(idcard)
	phone = strings.TrimSpace(phone)
	code = strings.TrimSpace(code)
	if name == "" {
		return nil, fail("请填写正确的姓名")
	}
	if !idcardPattern.MatchString(idcard) {
		return nil, fail("请填写正确的身份证号码")
	}
	if !phonePattern.MatchString(phone) {
		return nil, fail("请填写正确的手机号码")
	}
	if !codePattern.MatchString(code) {
		return nil, fail("请填写正确的验证码")
	}
	adult, ok := adultFromIDCard(idcard, s.now())
	if !ok {
		return nil, fail("请填写正确的身份证号码")
	}
	record := realnameRecord{
		Name: name, IDCard: idcard, Phone: phone, IsAdult: adult, TS: s.now().Unix(),
	}
	if err := s.mutateSocial(ctx, accountID, userID, func(_ *roledata.Role, st *socialState) error {
		st.Realname = &record
		return nil
	}); err != nil {
		return nil, err
	}
	label := "未成年"
	if adult {
		label = "成年"
	}
	return map[string]any{"isadult": label, "adult": adult, "name": name}, nil
}

// adultFromIDCard 按身份证出生日期判断是否成年; 生日段非法时 ok=false。
func adultFromIDCard(idcard string, now time.Time) (bool, bool) {
	year, err := strconv.Atoi(idcard[6:10])
	if err != nil {
		return false, false
	}
	month, err := strconv.Atoi(idcard[10:12])
	if err != nil {
		return false, false
	}
	day, err := strconv.Atoi(idcard[12:14])
	if err != nil {
		return false, false
	}
	birth := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if birth.Year() != year || int(birth.Month()) != month || birth.Day() != day {
		return false, false
	}
	now = now.UTC()
	age := now.Year() - birth.Year()
	if now.Month() < birth.Month() || (now.Month() == birth.Month() && now.Day() < birth.Day()) {
		age--
	}
	return age >= 18, true
}

// formatTime 回带空格的时间串: 客户端 string.split(create_time," ")[1] 会崩在纯数字上。
func formatTime(unix int64) string {
	return time.Unix(unix, 0).Format("2006-01-02 15:04:05")
}

func defaultSex(sex string) string {
	sex = strings.TrimSpace(sex)
	if sex == "" {
		return "男"
	}
	return sex
}
