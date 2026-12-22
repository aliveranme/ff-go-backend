package contentfill

import "net/url"

// call 是一次官方请求的入参视图 (正文 + query)。
type call struct {
	account string
	userID  int64
	params  map[string]any
	query   url.Values
}

// str 按候选键取第一个非空字符串。
func (c *call) str(keys ...string) string {
	for _, key := range keys {
		if value, ok := c.params[key]; ok {
			if text := asString(value); text != "" {
				return text
			}
		}
	}
	return ""
}

// num 按候选键取第一个非零数字。
func (c *call) num(keys ...string) int64 {
	for _, key := range keys {
		if value, ok := c.params[key]; ok {
			if parsed := asInt(value); parsed != 0 {
				return parsed
			}
		}
	}
	return 0
}

// teacherShopRequest 是 get_teacher_shop 的入参。
type teacherShopRequest struct {
	Menpai string
	Type   string
}

func (c *call) teacherShopRequest() teacherShopRequest {
	menpai := c.str("menpai", "familyId")
	if menpai == "" {
		menpai = "youxia"
	}
	kind := c.str("type")
	if kind == "" {
		kind = "normal"
	}
	return teacherShopRequest{Menpai: menpai, Type: kind}
}

// buyTeacherRequest 是 buy_teacher_good 的入参 (官方只上行 rid)。
type buyTeacherRequest struct {
	Rid int64
}

func (c *call) buyTeacherRequest() buyTeacherRequest {
	return buyTeacherRequest{Rid: c.num("rid", "id")}
}

// zhipaiRequest 是 add_zhipai_task_record 的入参。
type zhipaiRequest struct {
	RecordID   string
	HireUserID string
	Username   string
	TaskName   string
	TaskID     string
	SpendTime  int64
	MyLv       int64
}

func (c *call) zhipaiRequest() zhipaiRequest {
	return zhipaiRequest{
		RecordID:   c.str("record_id"),
		HireUserID: c.str("hire_userid", "userid"),
		Username:   c.str("username"),
		TaskName:   c.str("task_name"),
		TaskID:     c.str("task_id"),
		SpendTime:  c.num("spend_time"),
		MyLv:       c.num("my_lv", "lv"),
	}
}

// activityListRequest 是 get_activity_list 的入参。
type activityListRequest struct {
	Type     int64
	Currency int64
}

func (c *call) activityListRequest() activityListRequest {
	kind := c.num("type")
	if kind == 0 {
		kind = 1
	}
	return activityListRequest{Type: kind, Currency: c.num("currencyVersion")}
}

// festivalMapRequest 是 get_festivalmap_info 的入参。
type festivalMapRequest struct {
	GroupID string
}

func (c *call) festivalMapRequest() festivalMapRequest {
	return festivalMapRequest{GroupID: c.str("groupId")}
}

// receiveFirstRequest 是 receive_first_festival_gift 的入参。
type receiveFirstRequest struct {
	Key     int64
	OrderID string
}

func (c *call) receiveFirstRequest() receiveFirstRequest {
	return receiveFirstRequest{Key: c.num("key"), OrderID: c.str("order_id")}
}

// receiveMultiRequest 是 receive_multi_festival_gift 的入参。
type receiveMultiRequest struct {
	Key     int64
	OrderID string
	ItemID  string
}

func (c *call) receiveMultiRequest() receiveMultiRequest {
	return receiveMultiRequest{
		Key:     c.num("key"),
		OrderID: c.str("order_id"),
		ItemID:  c.str("item_id"),
	}
}

// festivalTestRequest 是 init_test_festival_data 的入参。
type festivalTestRequest struct {
	Key string
}

func (c *call) festivalTestRequest() festivalTestRequest {
	return festivalTestRequest{Key: c.str("key", "productId")}
}

// teacherBuildRequest 是 get_teacherBuild_items 的入参。
type teacherBuildRequest struct {
	FamilyID string
}

func (c *call) teacherBuildRequest() teacherBuildRequest {
	return teacherBuildRequest{FamilyID: c.str("familyId", "menpai")}
}

// featInfoRequest 是 get_teacherFeat_info 的入参。
type featInfoRequest struct {
	FamilyID string
}

func (c *call) featInfoRequest() featInfoRequest {
	return featInfoRequest{FamilyID: c.str("familyId", "menpai")}
}

// featRewardRequest 是 get_teacherFeat_reward 的入参。
type featRewardRequest struct {
	FamilyID string
	FeatID   string
	DataVer  int64
}

func (c *call) featRewardRequest() featRewardRequest {
	return featRewardRequest{
		FamilyID: c.str("familyId", "menpai"),
		FeatID:   c.str("featId", "featid"),
		DataVer:  c.num("dataVer"),
	}
}

// sectInfoRequest 是 get_sectRevitalization_info 的入参。
type sectInfoRequest struct {
	FamilyID string
}

func (c *call) sectInfoRequest() sectInfoRequest {
	return sectInfoRequest{FamilyID: c.str("familyId", "menpai")}
}

// sectRewardRequest 是 get_sectRevitalization_reward 的入参。
type sectRewardRequest struct {
	FamilyID    string
	BuildTypeID string
}

func (c *call) sectRewardRequest() sectRewardRequest {
	return sectRewardRequest{
		FamilyID:    c.str("familyId", "menpai"),
		BuildTypeID: c.str("buildTypeId", "buildtypeid"),
	}
}

// freshTaskRequest 是 fresh_task_by_yuanbao 的入参。
type freshTaskRequest struct {
	Yuanbao int64
}

func (c *call) freshTaskRequest() freshTaskRequest {
	return freshTaskRequest{Yuanbao: c.num("yuanbao")}
}

// speedUpRequest 是 speed_up_teacher_task 的入参。
type speedUpRequest struct {
	Hours int64
}

func (c *call) speedUpRequest() speedUpRequest {
	return speedUpRequest{Hours: c.num("hours")}
}
