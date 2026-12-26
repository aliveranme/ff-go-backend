package tasksystem

import (
	"encoding/json"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// stateKey 是任务系统在角色档里的字段名 (JSON 字符串)。
//
// 与 _activity/_shop 同一取舍: 状态放角色档, 与物品/货币同一次
// roledata.Update 落盘; 客户端上传存档会整体替换该字段, 服务端权威账以最后
// 一次上传为准。
const stateKey = "_tasksystem"

const weeklyTaskID = "task22"

// 官方 DigongYiji 的任务状态机。
const (
	weeklyOpen   = 3
	weeklyTaken  = 6
	weeklyDone   = 7
	weeklySubmit = 9
)

// state 是任务系统全部面板状态。
type state struct {
	Weekly          map[string]*weeklyState   `json:"weekly"`
	Training        map[string]*trainingState `json:"training"`
	TrainingCurrent string                    `json:"trainingCurrent,omitempty"`
	Menpai          menpaiState               `json:"menpai"`
	Zhipai          zhipaiState               `json:"zhipai"`
}

// weeklyState 是 tbl_weekly_task_record 一行的等价物 (按 role 隔离)。
type weeklyState struct {
	TaskID     string         `json:"taskId"`
	UID        int64          `json:"uid"`
	StartTime  int64          `json:"startTime"`
	FinishTime int64          `json:"finishTime"`
	EndTime    int64          `json:"endTime"`
	State      int64          `json:"state"`
	DCount     int64          `json:"dcount"`
	ZCount     int64          `json:"zcount"`
	Extra      map[string]any `json:"extra"`
}

// trainingState 是一次历练活动的用户账:
// 历练分/完成标记跨天保留, 当日任务列表与完成次数按天重置。
type trainingState struct {
	Point           int64            `json:"point"`
	Claimed         map[string]int64 `json:"claimed"`
	Selected        []int64          `json:"selected"`
	Done            map[string]int64 `json:"done"`
	Progress        map[string]int64 `json:"progress"`
	CompletionTimes int64            `json:"completionTimes"`
	Finished        []int64          `json:"finished"`
	Day             string           `json:"day"`
	Seq             int64            `json:"seq"`
}

// menpaiUser 是缓存下来的一条可指派同门。
type menpaiUser struct {
	UserID     int64   `json:"userid"`
	AccountID  string  `json:"accountId,omitempty"`
	Username   string  `json:"username"`
	DSC        int64   `json:"dsc"`
	Level      int64   `json:"lv"`
	RewardKey  string  `json:"rewardKey"`
	RewardNum  int64   `json:"rewardNum"`
	SpendTime  float64 `json:"spendTime"`
	TaskLevel  int64   `json:"taskLevel"`
	TaskName   string  `json:"taskName"`
	TaskID     string  `json:"taskId"`
	FamilyName string  `json:"familyName"`
}

// menpaiState 是师门指派面板的当日缓存。
type menpaiState struct {
	Users        []menpaiUser `json:"users"`
	Day          string       `json:"day"`
	RefreshCount int64        `json:"refreshCount"`
}

// zhipaiRecord 是 tbl_task_record 一行的等价物。
type zhipaiRecord struct {
	RewardID     string           `json:"rewardId"`
	UserID       int64            `json:"userid"`
	Username     string           `json:"username"`
	TaskID       string           `json:"taskId"`
	TaskName     string           `json:"taskName"`
	FromUserID   int64            `json:"fromUserid"`
	FromUsername string           `json:"fromUsername"`
	Reward       map[string]int64 `json:"reward"`
	IsDone       bool             `json:"isDone"`
	IsGet        bool             `json:"isGet"`
	UpdateTime   int64            `json:"updateTime"`
	CreateTime   int64            `json:"createTime"`
}

// zhipaiState 是师门指派的唯一指派账 (add/get/reward 共用)。
type zhipaiState struct {
	Records      map[string]*zhipaiRecord `json:"records"`
	ClaimCount   int64                    `json:"claimCount"`
	PublishCount int64                    `json:"publishCount"`
	Seq          int64                    `json:"seq,omitempty"`
	Day          string                   `json:"day"`
}

// loadState 从角色档解析状态; 缺字段时补空容器。
func loadState(role *roledata.Role) state {
	var st state
	if raw := role.String(stateKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &st)
	}
	st.ensure()
	return st
}

// saveState 把状态写回角色档。
func saveState(role *roledata.Role, st state) error {
	st.ensure()
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	role.SetString(stateKey, string(raw))
	return nil
}

func (st *state) ensure() {
	if st.Weekly == nil {
		st.Weekly = map[string]*weeklyState{}
	}
	if st.Training == nil {
		st.Training = map[string]*trainingState{}
	}
	if st.Menpai.Users == nil {
		st.Menpai.Users = []menpaiUser{}
	}
	if st.Zhipai.Records == nil {
		st.Zhipai.Records = map[string]*zhipaiRecord{}
	}
}

// training 取 (或创建) 某活动的历练账。
func (st *state) training(activityID string) *trainingState {
	item := st.Training[activityID]
	if item == nil {
		item = &trainingState{}
		st.Training[activityID] = item
	}
	if item.Claimed == nil {
		item.Claimed = map[string]int64{}
	}
	if item.Done == nil {
		item.Done = map[string]int64{}
	}
	if item.Progress == nil {
		item.Progress = map[string]int64{}
	}
	return item
}

// rollover 在跨天时清空当日任务列表、完成次数与进度。
func (t *trainingState) rollover(day string) {
	if t.Day == day {
		return
	}
	t.Day = day
	t.Selected = nil
	t.Done = map[string]int64{}
	t.Progress = map[string]int64{}
	t.CompletionTimes = 0
	t.Finished = nil
}
