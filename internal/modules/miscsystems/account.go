package miscsystems

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	emailPattern = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	phonePattern = regexp.MustCompile(`^1[3456789][0-9]{9}$`)
)

// 验证码用途；与官方 RedisCache key 的 type 一致。
var verifyPurposes = map[int64]string{1: "bind", 2: "login", 3: "logout", 4: "partition"}

const verifyCodeTTL = 30 * time.Minute

// BindInfo 实现 get_bind_info。
func (s *Service) BindInfo(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	exists, err := s.store.AccountExists(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, failMessage(1, "找不到帐号")
	}
	binding, err := s.store.Get(ctx, accountID)
	if err != nil {
		return nil, err
	}
	email := binding.Email
	if strings.TrimSpace(email) == "" {
		email = "0"
	}
	phone := int64(0)
	if text := strings.TrimSpace(binding.Phone); text != "" {
		phone, _ = strconv.ParseInt(text, 10, 64)
	}
	return map[string]any{
		"email":     email,
		"phone":     phone,
		"is_bind":   binding.IsBind,
		"is_logout": binding.IsLogout,
		"auth":      binding.Auth,
	}, nil
}

// EmailInfo 实现 get_email。
func (s *Service) EmailInfo(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	exists, err := s.store.AccountExists(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, failMessage(1, "找不到帐号")
	}
	binding, err := s.store.Get(ctx, accountID)
	if err != nil {
		return nil, err
	}
	email := binding.Email
	if strings.TrimSpace(email) == "" {
		email = "0"
	}
	return map[string]any{
		"email":     email,
		"is_bind":   binding.IsBind,
		"is_logout": binding.IsLogout,
	}, nil
}

// SendEmail 实现 send_email（官方 UserController::sendEmail）。
func (s *Service) SendEmail(ctx context.Context, accountID string, userID int64, body map[string]any) (map[string]any, error) {
	email := stringParam(body, "email")
	if email == "" || !emailPattern.MatchString(email) {
		return nil, failMessage(1, "邮箱格式不正确，请填写正确的邮箱地址。")
	}
	eventType, present, err := intParam(body, "event_type")
	if err != nil || !present {
		return nil, failMessage(-1, "illegal params")
	}
	purpose, ok := verifyPurposes[eventType]
	if !ok {
		return nil, failMessage(-1, "illegal params")
	}
	code, err := randomCode()
	if err != nil {
		return nil, err
	}
	now := s.nowTime()
	if err := s.store.IssueCode(ctx, purpose, email, code, now.Add(verifyCodeTTL)); err != nil {
		return nil, err
	}
	// 官方走 lib/Email 真发信；本服没有邮件网关，验证码持久化到 misc_verify_codes，
	// 并在应答 data.code 回显，供单机玩家完成绑定（G7-410）。
	return map[string]any{
		"expired_time": now.Add(verifyCodeTTL).Unix(),
		"code":         code,
	}, nil
}

// SendVerifyCode 实现 send_verify_code（官方 LoginController::send）。
func (s *Service) SendVerifyCode(ctx context.Context, accountID string, userID int64, body map[string]any) (map[string]any, error) {
	sendType := stringParam(body, "send_type")
	eventType, present, err := intParam(body, "event_type")
	if err != nil || !present {
		return nil, failMessage(-1, "illegal params")
	}
	purpose, ok := verifyPurposes[eventType]
	if !ok {
		return nil, failMessage(-1, "illegal params")
	}
	var key string
	switch sendType {
	case "email":
		key = stringParam(body, "email")
		if key == "" || !emailPattern.MatchString(key) {
			return nil, failMessage(1, "邮件格式不正确，请填写正确的邮箱地址。")
		}
	case "phone":
		key = stringParam(body, "phone")
		if key == "" || !phonePattern.MatchString(key) {
			return nil, failMessage(1, "号码格式不正确，请填写正确的手机号码。")
		}
	default:
		return nil, failMessage(1, "暂不支持该绑定方式，请重试。")
	}
	code, err := randomCode()
	if err != nil {
		return nil, err
	}
	now := s.nowTime()
	if err := s.store.IssueCode(ctx, purpose, key, code, now.Add(verifyCodeTTL)); err != nil {
		return nil, err
	}
	return map[string]any{
		"expired_time": now.Add(verifyCodeTTL).Unix(),
		"code":         code,
	}, nil
}

// BindDevice 实现 bind_device（second=false，UserController::bind）与
// bind_device_2（second=true，LoginController::bind）。
func (s *Service) BindDevice(ctx context.Context, accountID string, userID int64, second bool, body map[string]any) (map[string]any, error) {
	verifyCode := stringParam(body, "verify_code")
	if verifyCode == "" {
		return nil, failMessage(2, "登录验证码错误")
	}
	sendType := "email"
	key := ""
	if second {
		sendType = stringParam(body, "send_type")
		switch sendType {
		case "email":
			key = stringParam(body, "email")
			if key == "" || !emailPattern.MatchString(key) {
				return nil, failMessage(1, "邮件格式不正确，请填写正确的邮箱地址。")
			}
		case "phone":
			key = stringParam(body, "phone")
			if key == "" || !phonePattern.MatchString(key) {
				return nil, failMessage(1, "号码格式不正确，请填写正确的手机号码。")
			}
		default:
			return nil, failMessage(1, "暂不支持该绑定方式，请重试。")
		}
	} else {
		key = stringParam(body, "email")
		if key == "" || !emailPattern.MatchString(key) {
			return nil, failMessage(1, "邮箱不存在 或 邮箱格式不正确，请填写正确的邮箱地址。")
		}
	}
	exists, err := s.store.AccountExists(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, failMessage(2, "该用户不存在")
	}
	if sendType == "email" {
		bound, err := s.store.EmailBound(ctx, key, accountID)
		if err != nil {
			return nil, err
		}
		if bound {
			return nil, failMessage(1, fmt.Sprintf("当前邮箱[%s]已经被绑定，请不要重复绑定。", key))
		}
	}
	stored, found, err := s.store.Code(ctx, "bind", key, s.nowTime())
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, failMessage(2, "验证码失效，请重新获取再试。")
	}
	if !verifyCodeMatch(stored, verifyCode) {
		return nil, failMessage(1, "验证码输入错误，请重试。")
	}
	firstPhone := false
	_, err = s.store.Mutate(ctx, accountID, func(_ *sql.Tx, b *Binding) error {
		if sendType == "email" {
			if b.IsBind == 1 && strings.TrimSpace(b.Email) != "" && b.Email != "0" {
				return failMessage(1, "一个账户只能绑定一次邮箱，如需变更，请联系客服。")
			}
			b.Email = key
			b.IsBind = 1
			return nil
		}
		if b.Auth == 0 {
			firstPhone = true
		}
		b.Phone = key
		b.Auth = 1
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := s.store.DeleteCode(ctx, "bind", key); err != nil {
		s.log.Warn("deleting used verification code", "key", key, "err", err)
	}
	if sendType == "phone" && firstPhone {
		// 官方首次手机实名赠送 truenamegift1；失败不影响绑定结果。
		if _, err := s.economy.AddItem(ctx, accountID, userID, "truenamegift1", 1); err != nil {
			s.log.Warn("granting phone binding gift", "err", err)
		}
	}
	return map[string]any{}, nil
}

func randomCode() (string, error) {
	max := big.NewInt(1_000_000)
	number, err := rand.Int(rand.Reader, max)
	if err != nil {
		return "", fmt.Errorf("miscsystems: generating verification code: %w", err)
	}
	return fmt.Sprintf("%06d", number.Int64()), nil
}

// verifyCodeMatch 兼容客户端先把验证码 tonumber 再上送（会丢前导零）：
// 字符串相等或数值相等都算通过。
func verifyCodeMatch(stored, input string) bool {
	stored = strings.TrimSpace(stored)
	input = strings.TrimSpace(input)
	if stored == "" || input == "" {
		return false
	}
	if stored == input {
		return true
	}
	left, errLeft := strconv.ParseInt(stored, 10, 64)
	right, errRight := strconv.ParseInt(input, 10, 64)
	return errLeft == nil && errRight == nil && left == right
}
