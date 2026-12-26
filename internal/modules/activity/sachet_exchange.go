package activity

import (
	"context"
	"strconv"

	"aliveranme.io/ff-go-backend/internal/modules/mailbox"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// SachetExchange 实现官方 POST /api/v5/exchange_award_to_sachet_new。
//
// 参数: activity_id(string) / reward_id(number) / is_email(bool) /
// dataVer/currencyVersion(>0)。官方用后两个版本号做客户端并发校验; 本服
// 的角色写入本身是串行的, 这里只校验形状。is_email 只影响官方发货通道,
// 本服统一直接入包 (邮箱通道在 mailbox 模块, 不在活动结算里伪造邮件)。
func (s *Service) SachetExchange(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	activityID, _ := params["activity_id"].(string)
	rewardID := number(params["reward_id"])
	isEmail, emailOK := params["is_email"].(bool)
	dataOK := number(params["dataVer"]) > 0
	currencyOK := number(params["currencyVersion"]) > 0
	if activityID == "" || rewardID <= 0 || !emailOK || !dataOK || !currencyOK {
		return nil, failf(codeBusiness, ErrInvalidRequest, "参数错误")
	}
	gift, ok := s.sachetGift(rewardID)
	if !ok {
		return nil, failf(codeBusiness, ErrInvalidRequest, "参数异常")
	}
	levels := s.sachetActiveLevels()
	idx := -1
	for i, level := range levels {
		if level.Level == gift.Level {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil, failf(codeBusiness, ErrConfig, "活动未开启或者已结束")
	}

	return s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		switch sachetStatus(st, levels, idx) {
		case 1:
			return nil, failf(codeBusiness, ErrInvalidRequest, "兑换物品不存在")
		case 2:
			return nil, failf(codeBusiness, ErrInvalidRequest, "兑换物品不存在")
		}
		if gift.Price > 0 {
			if _, err := s.spendCurrency(ctx, role, accountID, userID, "xiangnang", gift.Price,
				"activity:sachet:"+accountID+":"+strconv.FormatInt(userID, 10)+":"+strconv.FormatInt(rewardID, 10),
				"activity:sachet"); err != nil {
				return nil, err
			}
		}
		rows := make([]any, 0, len(gift.Rewards))
		mailed := make([]mailbox.SystemItem, 0, len(gift.Rewards))
		for i, raw := range gift.Rewards {
			gid, num, ok := pair(raw)
			if !ok {
				continue
			}
			entry := s.shopReward(gid, num)
			if entry == nil {
				return nil, failf(codeBusiness, ErrUnknownGoods, "奖励商品不存在")
			}
			direct := s.sachetDirectGrant(gid)
			if isEmail && s.mail != nil && !direct {
				mailed = append(mailed, mailbox.SystemItem{ID: entry["itemId"].(string), Num: num})
				continue
			}
			rows = append(rows, entry)
			key := "activity:sachet:" + accountID + ":" + strconv.FormatInt(userID, 10) + ":" +
				strconv.FormatInt(rewardID, 10) + ":" + strconv.Itoa(i)
			if err := s.grantGood(ctx, role, accountID, userID, gid, num, key, "activity:sachet"); err != nil {
				return nil, err
			}
		}
		msg := "兑换成功"
		if len(mailed) > 0 {
			if _, err := s.mail.Deliver(ctx, accountID, userID, "香囊秘阁",
				"物品已达上限，已发放至邮箱，请及时领取。", mailed); err != nil {
				return nil, err
			}
			msg = "物品已达上限，已发放至邮箱，请及时领取。"
		}
		levelKey := strconv.FormatInt(gift.Level, 10)
		st.Sachet.Got[levelKey] = 1
		st.Sachet.Selected[levelKey] = rewardID
		return map[string]any{
			"reward":          rows,
			"msg":             msg,
			"dataVer":         0,
			"currencyVersion": 0,
		}, nil
	})
}

func (s *Service) sachetGift(id int64) (SachetGift, bool) {
	for _, gift := range s.content.Sachet.Gifts {
		if gift.ID == id {
			return gift, true
		}
	}
	return SachetGift{}, false
}

// sachetDirectGrant 判断商品是否必须直接入账 (货币/属性/月卡类不走邮件).
func (s *Service) sachetDirectGrant(gid string) bool {
	switch gid {
	case "400017", "400003", "400008":
		return true
	}
	good, ok := s.content.storeGood(gid)
	if !ok {
		return true
	}
	if _, currency := currencyItems[good.ItemID]; currency {
		return true
	}
	switch good.ItemID {
	case "yxjianghuling1", "accpoint", "characterPoint":
		return true
	}
	return good.IType == 8
}
