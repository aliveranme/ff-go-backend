package battle

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/account"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
)

// defaultUploadSources 复现官方 BattleController::uploadFightResult 的 IP
// 白名单 (PVP 服务器出口 IP), 另加本机回环供本地部署/测试。生产环境可以用
// WithUploadSources 覆盖。
var defaultUploadSources = []string{
	"183.11.128.226",
	"192.168.1.48",
	"192.168.1.136",
	"120.76.20.14",
	"119.23.215.99",
	"127.0.0.1",
	"::1",
}

// Service 是 BattleController 的领域入口。
//
// 用户存在性以角色存档 (saves: account_id + userid) 为准, 等价于官方
// tbl_user JOIN tbl_game_user; 上传结果按角色写进存档的 _battle。官方
// tbl_pvp_fight_attr 的逐属性快照不落库: 本服拿不到 PVP 回放文件, 也
// 不在请求线程里拉取外部 URL, 不伪造属性行。
type Service struct {
	roles      *roledata.Service
	accounts   *account.Store
	versions   *dataver.Counter
	now        func() time.Time
	sources    map[string]struct{}
	signingKey []byte
}

// NewService 构造领域服务; 依赖必须非空。
func NewService(roles *roledata.Service, accounts *account.Store, versions *dataver.Counter) (*Service, error) {
	if roles == nil {
		return nil, errors.New("battle: roledata service is required")
	}
	if accounts == nil {
		return nil, errors.New("battle: account store is required")
	}
	if versions == nil {
		return nil, errors.New("battle: dataver counter is required")
	}
	sources := make(map[string]struct{}, len(defaultUploadSources))
	for _, ip := range defaultUploadSources {
		sources[ip] = struct{}{}
	}
	return &Service{
		roles:    roles,
		accounts: accounts,
		versions: versions,
		now:      time.Now,
		sources:  sources,
	}, nil
}

// Verify 实现 verify_user / verify_user_2。
//
// second=true 时复现 verifyUser2 的额外规则: isChangeName == "D" 的角色
// 不允许被偶遇, 回官方文案; 用户不存在用 errcode 4。
func (s *Service) Verify(ctx context.Context, req verifyRequest, second bool) (map[string]any, error) {
	if !knownPlatform(req.Platform) {
		return nil, fail(codeBusiness, "platform not exists")
	}
	role, err := s.roles.Load(ctx, req.UUID, req.UserID)
	if err != nil {
		if errors.Is(err, roledata.ErrNotFound) {
			if second {
				return nil, fail(codeUpload, "user not exists")
			}
			return nil, fail(codeNotFound, "user not exists")
		}
		return nil, wrapf("battle: loading user", err)
	}
	if second && strings.EqualFold(strings.TrimSpace(role.String("isChangeName")), "D") {
		return nil, fail(codeNotFound, "目前少侠名字异常，无法偶遇其他玩家")
	}
	return s.userView(ctx, role), nil
}

// Upload 实现 upload_fight_result。
//
// 幂等键: 非空 fightKey, 否则 filePath。重放同一内容返回成功且不重复写档;
// 同一键但内容不同一律拒绝, 防止用重放覆盖历史结果。
func (s *Service) Upload(ctx context.Context, req uploadRequest) error {
	if !s.sourceAllowed(req.SourceIP) {
		return fail(codeInvalid, "Forbidden")
	}
	if err := s.verifySignature(req); err != nil {
		return err
	}
	accountID, err := s.accounts.RoleAccount(ctx, req.RoleID)
	if err != nil {
		if errors.Is(err, account.ErrRoleNotFound) {
			return fail(codeNotFound, "user not exists")
		}
		return wrapf("battle: resolving role account", err)
	}
	err = s.roles.Update(ctx, accountID, req.RoleID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if prev := st.replay(req); prev != nil {
			if sameFight(prev, req) {
				return nil
			}
			return fail(codeInvalid, "战斗结果重复且内容不一致")
		}
		st.append(req, s.now().Unix())
		return saveState(role, st)
	})
	if err != nil {
		if _, _, ok := faultInfo(err); ok {
			return err
		}
		if errors.Is(err, roledata.ErrNotFound) {
			return fail(codeNotFound, "user not exists")
		}
		return wrapf("battle: uploading fight result", err)
	}
	return nil
}

// NextDataVer 返回进程级单调 dataVer。
func (s *Service) NextDataVer() int64 { return s.versions.Next() }

// Now 返回服务时钟 (测试可见)。
func (s *Service) Now() time.Time { return s.now() }

func (s *Service) verifySignature(req uploadRequest) error {
	if len(s.signingKey) == 0 {
		return nil
	}
	if req.Signature == "" {
		return fail(codeInvalid, "parameter error")
	}
	if hasControl(req.Signature) || len(req.Signature) > maxFightKeyLen {
		return fail(codeInvalid, "parameter error")
	}
	provided, err := hex.DecodeString(strings.TrimSpace(req.Signature))
	if err != nil {
		return fail(codeInvalid, "parameter error")
	}
	mac := hmac.New(sha256.New, s.signingKey)
	mac.Write([]byte(signaturePayload(req)))
	if !hmac.Equal(provided, mac.Sum(nil)) {
		return fail(codeInvalid, "parameter error")
	}
	return nil
}

// signaturePayload 是可选 HMAC 的规范串。官方没有这个字段; 配置了
// WithResultSignatureKey 的部署用它确认上传结果确实来自可信 PVP 侧。
func signaturePayload(req uploadRequest) string {
	return fmt.Sprintf("%d|%d|%s|%s|%s|%d",
		req.RoleID, req.TargetID, req.FightKey, req.Result, req.FilePath, req.Version)
}

func (s *Service) sourceAllowed(ip string) bool {
	if len(s.sources) == 0 {
		return true
	}
	ip = strings.TrimSpace(ip)
	if ip == "" {
		return false
	}
	if host, _, err := net.SplitHostPort(ip); err == nil {
		ip = host
	}
	ip = strings.Trim(ip, "[]")
	_, ok := s.sources[ip]
	return ok
}

func knownPlatform(platform string) bool {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "android", "ios", "windows", "test":
		return true
	default:
		return false
	}
}

// userView 复现 Game::getUserInfoForBattle 的字段集合。角色档是权威来源;
// 缺失的账号级字段 (cid/yuanbao/...) 回退为 0/空串, 不编造余额或在线状态。
func (s *Service) userView(ctx context.Context, role *roledata.Role) map[string]any {
	doc := role.Doc
	name := strings.TrimSpace(role.String("name"))
	if name == "" {
		if owner, err := s.accounts.RoleAccount(ctx, role.UserID); err == nil && owner == role.AccountID {
			if stored, err := s.accounts.RoleName(ctx, role.UserID); err == nil {
				name = stored
			}
		}
	}
	view := map[string]any{
		"userid":       role.UserID,
		"name":         name,
		"sex":          docValue(doc, "sex"),
		"age":          docInt(doc, "age"),
		"inserttm":     docInt(doc, "inserttm"),
		"updatetm":     docInt(doc, "updatetm"),
		"isChangeName": docTextDefault(doc, "isChangeName", "N"),
		"kongfu":       docText(doc, "kongfu"),
		"looks":        docInt(doc, "looks"),
		"luck":         docInt(doc, "luck"),
		"str":          docInt(doc, "str"),
		"int":          docInt(doc, "int"),
		"con":          docInt(doc, "con"),
		"dex":          docInt(doc, "dex"),
		"jing":         docInt(doc, "jing"),
		"jingMax":      docInt(doc, "jingMax"),
		"qi":           docInt(doc, "qi"),
		"qiMax":        docInt(doc, "qiMax"),
		"exp":          docInt(doc, "exp"),
		"pot":          docInt(doc, "pot"),
		"money":        docInt(doc, "money"),
		"lv":           docInt(doc, "lv"),
		"jiali":        docInt(doc, "jiali"),
		"zhengqi":      docInt(doc, "zhengqi"),
		"yueli":        docInt(doc, "yueli"),
		"familyName":   familyText(doc, "name", "familyName"),
		"familyLevel":  familyInt(doc, "level", "familyLevel"),
		"ver":          docInt(doc, "ver"),
		"hotver":       docInt(doc, "hotver"),
		"cid":          docInt(doc, "cid"),
		"yuanbao":      docInt(doc, "yuanbao"),
		"isBind":       docTextDefault(doc, "isBind", "N"),
		"email":        docText(doc, "email"),
		"create_time":  docText(doc, "create_time"),
		"game_ver":     docText(doc, "game_ver"),
		"hot_ver":      docInt(doc, "hot_ver"),
		"is_logout":    docInt(doc, "is_logout"),
		"uuid":         role.AccountID,
	}
	return view
}

func docValue(doc map[string]any, key string) any {
	value, ok := doc[key]
	if !ok || value == nil {
		return ""
	}
	switch v := value.(type) {
	case string:
		return v
	case bool:
		return v
	default:
		if text, ok := scalarText(value); ok {
			return text
		}
		return ""
	}
}

func docInt(doc map[string]any, key string) int64 {
	value, ok := doc[key]
	if !ok {
		return 0
	}
	n, _ := toInt64(value)
	return n
}

func docText(doc map[string]any, key string) string {
	return strings.TrimSpace(docTextDefault(doc, key, ""))
}

func docTextDefault(doc map[string]any, key, fallback string) string {
	value, ok := doc[key]
	if !ok || value == nil {
		return fallback
	}
	text, ok := scalarText(value)
	if !ok {
		return fallback
	}
	if strings.TrimSpace(text) == "" {
		return fallback
	}
	return text
}

func familyText(doc map[string]any, key, direct string) string {
	if value := docText(doc, direct); value != "" {
		return value
	}
	family, _ := doc["family"].(map[string]any)
	if family == nil {
		return ""
	}
	return docText(family, key)
}

func familyInt(doc map[string]any, key, direct string) int64 {
	if _, ok := doc[direct]; ok {
		return docInt(doc, direct)
	}
	family, _ := doc["family"].(map[string]any)
	if family == nil {
		return 0
	}
	return docInt(family, key)
}
