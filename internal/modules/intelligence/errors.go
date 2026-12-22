package intelligence

import (
	"errors"
	"fmt"
)

// 官方 errcode (IntelligenceSystemController):
//
//	0  成功 / 今日情报已购买 (get_intelligence_data 带 intelligence_list)
//	1  普通业务失败; get_intelligence_data 用它表示"已上传待购买" (带 price/currency_type)
//	2  get_intelligence_data 专用: 今日还没有上传情报 (带已购买列表)
//	3  内部错误 (官方未映射异常; 对外只给通用文案)
const (
	codeBusiness = 1
	codeInternal = 3

	// codeNotUploaded 是 get_intelligence_data 的"今日未上传"业务码,
	// 客户端据此现场抽情报并调用 upload_intelligence_data。
	codeNotUploaded = 2
)

var (
	// ErrCorruptState 表示角色档里的 _intelligence 无法解析或是未来版本。
	ErrCorruptState = errors.New("intelligence: corrupt role state")
)

// fault 是一次可对外说明的业务失败, 带官方 errcode 与客户端直接显示的中文。
type fault struct {
	code    int
	message string
}

func (f *fault) Error() string { return f.message }

func fail(code int, message string) error { return &fault{code: code, message: message} }

// faultInfo 拆出官方 errcode 与文案; 不是业务错误时 ok=false。
func faultInfo(err error) (code int, message string, ok bool) {
	var rejection *fault
	if errors.As(err, &rejection) {
		return rejection.code, rejection.message, true
	}
	return 0, "", false
}

// wrapf 给内部错误附加上下文, 保留 underlying (roledata/wallet 错误用 errors.Is 匹配)。
func wrapf(prefix string, err error) error {
	return fmt.Errorf("%s: %w", prefix, err)
}
