package roledata

// CombatSnapshot returns the public character fields used by local fight opponents.
// Its userid comes from the save row, never from an uploaded document field.
func (r *Role) CombatSnapshot() map[string]any {
	snapshot := map[string]any{"userid": r.UserID}
	for _, field := range []string{
		"int", "con", "dex", "str", "looks", "fuyuan", "lv", "sex", "name", "age", "exp",
		"equips", "items", "skillPrepare", "skills", "secInt", "secDex", "secStr", "family",
		"neiliMax", "neili", "qi", "qiMax", "jiaLi", "shenBingweapon", "portrait", "dsc",
	} {
		if value, ok := r.Doc[field]; ok {
			snapshot[field] = value
		}
	}
	return snapshot
}
