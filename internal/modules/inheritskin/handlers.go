package inheritskin

import (
	"net/http"
)

// handleCanInherit 实现 POST /api/v5/canInherit。
func (m *Module) handleCanInherit(w http.ResponseWriter, r *http.Request) {
	req, err := m.parseRequest(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	currencyVersion, _ := intParam(req.Body, "currencyVersion")
	data, err := m.service.CanInherit(r.Context(), req.AccountID, req.UserID, currencyVersion)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, data)
}

// handleCreateNextRoleTask 实现 POST /api/v5/createNextRoleTask。
func (m *Module) handleCreateNextRoleTask(w http.ResponseWriter, r *http.Request) {
	req, err := m.parseRequest(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	data, err := m.service.CreateNextRole(r.Context(), req.AccountID, req.UserID, stringParam(req.Body, "name"))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, data)
}

// handleFinishNextRoleTask 实现 POST /api/v5/finishNextRoleTask。
func (m *Module) handleFinishNextRoleTask(w http.ResponseWriter, r *http.Request) {
	req, err := m.parseRequest(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	dataVer, _ := intParam(req.Body, "dataVer")
	currencyVersion, _ := intParam(req.Body, "currencyVersion")
	var roleData any
	if req.Body != nil {
		roleData = req.Body["roleData"]
	}
	result, err := m.service.FinishNextRole(r.Context(), req.AccountID, req.UserID, FinishRequest{
		RoleData:        roleData,
		DataVer:         dataVer,
		CurrencyVersion: currencyVersion,
	})
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{
		"inheritCount": result.InheritCount,
		"userid":       result.UserID,
		"repeat":       result.Idempotent,
	})
}

// handleChuanchenInfo 实现 POST /api/v5/get_chuanchen_user_info。
func (m *Module) handleChuanchenInfo(w http.ResponseWriter, r *http.Request) {
	req, err := m.parseRequest(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	keys, err := keysParam(req.Raw)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	rows, err := m.service.AncestorAttributes(r.Context(), req.AccountID, keys)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, rows)
}

// handleOtherSkills 实现 POST /api/v5/get_other_skills。
func (m *Module) handleOtherSkills(w http.ResponseWriter, r *http.Request) {
	req, err := m.parseRequest(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	index, ok := intParam(req.Body, "inheritIndex")
	if !ok {
		index = 1
	}
	data, err := m.service.OtherSkills(r.Context(), req.AccountID, index)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, data)
}

// handleStudyOtherSkill 实现 POST /api/v5/study_other_skill。
func (m *Module) handleStudyOtherSkill(w http.ResponseWriter, r *http.Request) {
	req, err := m.parseRequest(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	ancestorID, _ := anyIDParam(req.Body, "userid")
	data, err := m.service.StudyOtherSkill(r.Context(), req.AccountID, req.UserID, ancestorID, stringParam(req.Body, "skill"))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, data)
}

// handleThemeList 实现 GET /api/v5/get_ui_theme_list。
func (m *Module) handleThemeList(w http.ResponseWriter, r *http.Request) {
	req, err := m.parseRequest(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	data, err := m.service.ThemeList(r.Context(), req.AccountID, req.UserID)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, data)
}

// handleBuyUITheme 实现 GET /api/v5/buy_ui_theme/{uiId}。
func (m *Module) handleBuyUITheme(w http.ResponseWriter, r *http.Request) {
	req, err := m.parseRequest(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	data, err := m.service.BuyUITheme(r.Context(), req.AccountID, req.UserID, req.Path("uiId"))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, data)
}

// handleUseUITheme 实现 GET /api/v5/use_ui_theme/{uiId}。
func (m *Module) handleUseUITheme(w http.ResponseWriter, r *http.Request) {
	req, err := m.parseRequest(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	data, err := m.service.UseUITheme(r.Context(), req.AccountID, req.Path("uiId"))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, data)
}

// handleAttributeTimes 实现 POST /api/v5/get_attribute_times。
func (m *Module) handleAttributeTimes(w http.ResponseWriter, r *http.Request) {
	req, err := m.parseRequest(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	info, err := m.service.WashTimes(r.Context(), req.AccountID, req.UserID)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, info.Payload())
}

// handleRemoveAttributePoint 实现 POST /api/v5/remove_attribute_point。
func (m *Module) handleRemoveAttributePoint(w http.ResponseWriter, r *http.Request) {
	req, err := m.parseRequest(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	info, err := m.service.RemoveAttributePoint(r.Context(), req.AccountID, req.UserID)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, info.Payload())
}

// handleUploadWashRecord 实现 POST /api/v5/upload_wash_attribute_record。
func (m *Module) handleUploadWashRecord(w http.ResponseWriter, r *http.Request) {
	req, err := m.parseRequest(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	var record map[string]any
	if req.Body != nil {
		record = objectOf(req.Body["record"])
	}
	total, err := m.service.UploadWashRecord(r.Context(), req.AccountID, req.UserID, record)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"count": total})
}

// handlePropList 实现 GET /api/v5/get_propList/{propType}。
func (m *Module) handlePropList(w http.ResponseWriter, r *http.Request) {
	req, err := m.parseRequest(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	propType := req.pathInt("propType", 1)
	entries, err := m.service.PropList(r.Context(), req.AccountID, req.UserID, propType)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, propEntriesPayload(entries))
}

// handleUseCreateProp 实现 POST /api/v5/use_create_prop。
func (m *Module) handleUseCreateProp(w http.ResponseWriter, r *http.Request) {
	req, err := m.parseRequest(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	level, _ := intParam(req.Body, "lv")
	data, err := m.service.UseCreateProp(r.Context(), req.AccountID, req.UserID,
		stringParam(req.Body, "prop"), level)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, data)
}

// handleUseImproveProp 实现 POST /api/v5/use_improve_prop。
func (m *Module) handleUseImproveProp(w http.ResponseWriter, r *http.Request) {
	req, err := m.parseRequest(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	level, _ := intParam(req.Body, "lv")
	zhaoIndex, _ := intParam(req.Body, "zhaoIndex")
	data, err := m.service.UseImproveProp(r.Context(), req.AccountID, req.UserID,
		stringParam(req.Body, "prop"), stringParam(req.Body, "skillId"), zhaoIndex, level)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, data)
}

// handleRecordSkills 实现 GET /api/v5/get_record_skills。
func (m *Module) handleRecordSkills(w http.ResponseWriter, r *http.Request) {
	req, err := m.parseRequest(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	info, err := m.service.RecordSkillInfo(r.Context(), req.AccountID, req.UserID)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, info.Payload())
}

// handleRecordSkill 实现 POST /api/v5/record_skill。
func (m *Module) handleRecordSkill(w http.ResponseWriter, r *http.Request) {
	req, err := m.parseRequest(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	skillType, _ := intParam(req.Body, "skill_type")
	info, err := m.service.RecordSkill(r.Context(), req.AccountID, req.UserID,
		stringParam(req.Body, "skill_id"), skillType)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, costPayload(info))
}

// handleLearnSkill 实现 POST /api/v5/learn_skill。
func (m *Module) handleLearnSkill(w http.ResponseWriter, r *http.Request) {
	req, err := m.parseRequest(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	info, err := m.service.LearnSkill(r.Context(), req.AccountID, req.UserID,
		stringParam(req.Body, "skill_id"))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, costPayload(info))
}

// handleTaskInfo 实现 POST /api/v5/get_task_info。
func (m *Module) handleTaskInfo(w http.ResponseWriter, r *http.Request) {
	req, err := m.parseRequest(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	if err := m.checkTaskID(req.Body); err != nil {
		m.fail(w, r, err)
		return
	}
	reply, err := m.service.TaskInfo(r.Context(), req.AccountID, req.UserID)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.okCode(w, r, reply.Code, reply.Data)
}

// handleAcceptTask 实现 POST /api/v5/accept_task。
func (m *Module) handleAcceptTask(w http.ResponseWriter, r *http.Request) {
	req, err := m.parseRequest(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	if err := m.checkTaskID(req.Body); err != nil {
		m.fail(w, r, err)
		return
	}
	reply, err := m.service.AcceptTask(r.Context(), req.AccountID, req.UserID, parseExtra(req.Body))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.okCode(w, r, reply.Code, reply.Data)
}

// handleFinishTask 实现 POST /api/v5/finish_task。
func (m *Module) handleFinishTask(w http.ResponseWriter, r *http.Request) {
	req, err := m.parseRequest(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	if err := m.checkTaskID(req.Body); err != nil {
		m.fail(w, r, err)
		return
	}
	reply, err := m.service.FinishTask(r.Context(), req.AccountID, req.UserID, parseExtra(req.Body))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.okCode(w, r, reply.Code, reply.Data)
}

// handleResetTask 实现 POST /api/v5/reset_task。
func (m *Module) handleResetTask(w http.ResponseWriter, r *http.Request) {
	req, err := m.parseRequest(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	if err := m.checkTaskID(req.Body); err != nil {
		m.fail(w, r, err)
		return
	}
	reply, err := m.service.ResetTask(r.Context(), req.AccountID, req.UserID)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.okCode(w, r, reply.Code, reply.Data)
}

// handleSubmitTask 实现 POST /api/v5/submit_task。
func (m *Module) handleSubmitTask(w http.ResponseWriter, r *http.Request) {
	req, err := m.parseRequest(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	if err := m.checkTaskID(req.Body); err != nil {
		m.fail(w, r, err)
		return
	}
	reply, err := m.service.SubmitTask(r.Context(), req.AccountID, req.UserID)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.okCode(w, r, reply.Code, reply.Data)
}

// checkTaskID 拒绝非 task22 的任务 id (官方 TaskFactory 只认 task22)。
func (m *Module) checkTaskID(body map[string]any) error {
	if taskIDFromBody(body) != m.service.content.Task.ID {
		return fail("参数错误")
	}
	return nil
}

// costPayload 生成 record_skill / learn_skill 的官方应答 {record, learn}。
func costPayload(info RecordSkillsInfo) map[string]any {
	return map[string]any{
		"record": info.Record.Payload(),
		"learn":  info.Learn.Payload(),
	}
}
