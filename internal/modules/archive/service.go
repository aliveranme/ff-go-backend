package archive

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// LoginError 携带官方登录契约的 errcode（550/551/552/1）。
type LoginError struct {
	Code    int
	Message string
}

func (e *LoginError) Error() string {
	return fmt.Sprintf("archive: login rejected (%d): %s", e.Code, e.Message)
}

// LoginResult 是一次成功登录的角色投影。
type LoginResult struct {
	UserID      int64
	YuekaExpire int64
}

// SlotMeta 是 ArchiveLayer 渲染一行存档位所需的字段。
type SlotMeta struct {
	Index  int
	Name   string
	Menpai string
	Exp    int64
	Lv     int64
	Year   string
	Time   string
	UserID int64
	Extra  map[string]any
}

// Map 把 SlotMeta 转成客户端 JSON 形状；空位的 userid 必须缺席。
func (m SlotMeta) Map() map[string]any {
	out := map[string]any{
		"index":  m.Index,
		"name":   m.Name,
		"menpai": m.Menpai,
		"exp":    m.Exp,
		"lv":     m.Lv,
		"year":   m.Year,
		"time":   m.Time,
	}
	for key, value := range m.Extra {
		out[key] = value
	}
	if m.UserID > 0 {
		out["userid"] = m.UserID
	}
	return out
}

// Service 实现存档位列表、切换、购买与登录校验。
type Service struct {
	store *Store
	roles *roledata.Service
	log   *slog.Logger
}

// NewService 构造领域服务。
func NewService(store *Store, roles *roledata.Service, log *slog.Logger) *Service {
	return &Service{store: store, roles: roles, log: log}
}

// Slots 返回 1..已购位数的存档面板，并报告是否应走"只有 1 位"的单对象分支。
func (s *Service) Slots(ctx context.Context, accountID string) ([]SlotMeta, bool, error) {
	state, err := s.store.Slots(ctx, accountID)
	if err != nil {
		return nil, false, err
	}
	now := time.Now()
	out := make([]SlotMeta, 0, state.SlotsBought)
	occupied := 0
	for index := 1; index <= state.SlotsBought; index++ {
		row, ok := state.Rows[index]
		if !ok {
			row = SlotRow{SlotIndex: index}
		}
		meta := s.slotMeta(ctx, accountID, row, now)
		if row.HasSave && meta.UserID > 0 {
			occupied++
		}
		out = append(out, meta)
	}
	single := state.SlotsBought <= 1 && occupied <= 1
	return out, single, nil
}

func (s *Service) slotMeta(ctx context.Context, accountID string, row SlotRow, now time.Time) SlotMeta {
	meta := SlotMeta{
		Index: row.SlotIndex,
		Year:  now.Format("2006"),
		Time:  now.Format("2006-01-02 15:04"),
	}
	created := now
	if !row.UpdatedAt.IsZero() {
		created = row.UpdatedAt
	}
	saved := created
	if !row.SaveAt.IsZero() {
		saved = row.SaveAt
	}
	if row.UserID > 0 && row.HasSave && s.roles != nil {
		role, err := s.roles.Load(ctx, accountID, row.UserID)
		switch {
		case err == nil:
			meta.Name = role.String("name")
			meta.Exp = role.Int("exp")
			meta.Lv = role.Int("lv")
			meta.UserID = row.UserID
			if family, ok := role.Doc["family"].(map[string]any); ok {
				meta.Menpai = menpaiName(stringValue(family["name"]))
			}
			if createTime := role.Int("createTime"); createTime > 0 {
				created = time.Unix(createTime, 0)
			}
			meta.Extra = make(map[string]any)
			for _, key := range []string{"sex", "looks", "head", "portrait", "polymorph"} {
				if value, ok := role.Doc[key]; ok {
					meta.Extra[key] = value
				}
			}
		case errors.Is(err, roledata.ErrNotFound):
			meta.UserID = row.UserID
		default:
			s.log.Warn("reading slot role", "account", accountID, "userid", row.UserID, "err", err)
			meta.UserID = row.UserID
		}
	}
	meta.Year = created.Format("2006")
	meta.Time = saved.Format("2006-01-02 15:04")
	return meta
}

// Switch 原子切换存档位。
func (s *Service) Switch(ctx context.Context, accountID string, slot int) (SwitchResult, error) {
	return s.store.SwitchSlot(ctx, accountID, slot)
}

// Purchase 开启下一个存档位；扣款由商店模块在同一请求内完成。
func (s *Service) Purchase(ctx context.Context, accountID string) (PurchaseResult, error) {
	return s.store.PurchaseSlot(ctx, accountID)
}

// Login 实现 login 接口的业务校验。
func (s *Service) Login(ctx context.Context, accountID string, headerUserID int64) (LoginResult, error) {
	state, err := s.store.Slots(ctx, accountID)
	if err != nil {
		return LoginResult{}, err
	}
	account, err := s.store.AccountState(ctx, accountID)
	if err != nil {
		return LoginResult{}, err
	}

	userID := headerUserID
	if userID <= 0 {
		if row, ok := state.Rows[state.ActiveSlot]; ok && state.ActiveSlot > 0 {
			if row.UserID <= 0 {
				// 切到空位后客户端会重置本地 userid 再发 login(0)；
				// 不能回退到其他已占用位，否则会静默登回旧角色。
				return LoginResult{}, &LoginError{Code: 552, Message: "该存档位尚未创建角色"}
			}
			userID = row.UserID
		} else {
			userID = state.ActiveUser
			if userID <= 0 {
				for index := 1; index <= state.SlotsBought; index++ {
					if row, ok := state.Rows[index]; ok && row.UserID > 0 {
						userID = row.UserID
						break
					}
				}
			}
		}
	}
	if userID <= 0 {
		return LoginResult{}, &LoginError{Code: 550, Message: "invalid userid"}
	}
	if account.Blacklisted {
		return LoginResult{}, &LoginError{Code: 1, Message: "blacklist"}
	}

	known := state.ActiveUser == userID
	for _, row := range state.Rows {
		if row.UserID == userID {
			known = true
			break
		}
	}
	if !known {
		hasSave, err := s.store.HasRoleSave(ctx, accountID, userID)
		if err != nil {
			return LoginResult{}, err
		}
		known = hasSave
	}
	if !known {
		return LoginResult{}, &LoginError{Code: 552, Message: "userid not exists"}
	}

	if headerUserID > 0 {
		if _, _, err := s.store.SwitchToUser(ctx, accountID, headerUserID); err != nil {
			s.log.Warn("switching archive for login", "account", accountID, "userid", headerUserID, "err", err)
			return LoginResult{}, &LoginError{Code: 1, Message: "用户数据异常"}
		}
	}

	var result LoginResult
	result.UserID = userID
	if s.roles != nil {
		role, err := s.roles.Load(ctx, accountID, userID)
		switch {
		case err == nil:
			result.YuekaExpire = loginYuekaExpiry(role)
		case errors.Is(err, roledata.ErrNotFound):
		default:
			s.log.Warn("loading login role", "account", accountID, "userid", userID, "err", err)
		}
	}
	if err := s.store.RecordLogin(ctx, accountID, userID, time.Now().Format("20060102")); err != nil {
		return LoginResult{}, err
	}
	return result, nil
}

var menpaiNames = map[string]string{
	"baituoshan":    "鸩羽山",
	"dali":          "天龙寺",
	"emei":          "峨眉派",
	"gaibang":       "丐帮",
	"guanfu":        "官府",
	"gumu":          "问情宫",
	"haijing":       "海鲸帮",
	"huashan":       "华山",
	"jinqianbang":   "财神帮",
	"kongtong":      "崆峒派",
	"kunlun":        "昆仑派",
	"luoyue":        "落月山庄",
	"mingjiao":      "明教",
	"mizong":        "雪山寺",
	"murong":        "燕氏皇族",
	"quanzhen":      "全真教",
	"riyueshenjiao": "拜日教",
	"seclusion":     "归隐",
	"shaolin":       "少林派",
	"tangmen":       "唐门",
	"taohuadao":     "蓬莱岛",
	"tianjingmen":   "天竞门",
	"tianshan":      "虚渺宫",
	"tiezhang":      "伏龙山",
	"wudang":        "武当派",
	"wudu":          "万灵谷",
	"xingxiu":       "天狼教",
	"yongyelou":     "永夜楼",
	"youming":       "幽冥教",
	"youxia":        "散人",
}

func menpaiName(id string) string {
	if id == "" {
		return ""
	}
	if name, ok := menpaiNames[id]; ok {
		return name
	}
	return id
}

func stringValue(value any) string {
	if s, ok := value.(string); ok {
		return s
	}
	return ""
}

// loginYuekaExpiry 优先读商城权威账 _shop.privilege.yueka_expired_time。
func loginYuekaExpiry(role *roledata.Role) int64 {
	if shop, ok := role.Doc["_shop"].(map[string]any); ok {
		if privilege, ok := shop["privilege"].(map[string]any); ok {
			switch value := privilege["yueka_expired_time"].(type) {
			case int64:
				if value > 0 {
					return value
				}
			case int:
				if value > 0 {
					return int64(value)
				}
			case float64:
				if value > 0 {
					return int64(value)
				}
			}
		}
	}
	return role.Int("yuekaTime")
}
