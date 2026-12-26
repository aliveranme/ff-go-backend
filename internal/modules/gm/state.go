package gm

import (
	"encoding/json"
	"fmt"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// objectDocument 读取以 JSON 对象形态保存在角色档里的模块子档
// (_social / _teacherBuild / _contentFill / _misc)。兼容历史字符串形态,
// 缺失时返回空对象。返回值可原地修改, 修改后需调用 storeObjectDocument。
func objectDocument(role *roledata.Role, key string) (map[string]any, error) {
	if role == nil {
		return map[string]any{}, nil
	}
	raw, ok := role.Doc[key]
	if !ok || raw == nil {
		return map[string]any{}, nil
	}
	if object, ok := raw.(map[string]any); ok && object != nil {
		return object, nil
	}
	if text, ok := raw.(string); ok {
		if strings.TrimSpace(text) == "" {
			return map[string]any{}, nil
		}
		out, err := decodeObject([]byte(text))
		if err != nil {
			return nil, fmt.Errorf("gm: decoding role field %s: %w", key, err)
		}
		return out, nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil, fmt.Errorf("gm: encoding role field %s: %w", key, err)
	}
	out, err := decodeObject(encoded)
	if err != nil {
		return nil, fmt.Errorf("gm: decoding role field %s: %w", key, err)
	}
	return out, nil
}

// storeObjectDocument 把子档写回角色档的对象形态。下游模块用
// json.Marshal/Unmarshal 读角色档, 对象与字符串两种形态都兼容; 这里保持
// 与 owner 模块一致的入档形态 (对象)。
func storeObjectDocument(role *roledata.Role, key string, value map[string]any) error {
	if role == nil {
		return fmt.Errorf("%w: nil role", errBadRequest)
	}
	if value == nil {
		value = map[string]any{}
	}
	role.Doc[key] = value
	return nil
}
