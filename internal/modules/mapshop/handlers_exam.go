package mapshop

import (
	"context"
	"fmt"
	"net/http"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// examPaperID is the 殿试 question id. Official exam_conf stores a random list
// (exam_con_id) per week in tbl_exam_time; that option row is not archived, so
// the client table's first paper is used.
const examPaperID = 1

func (m *Module) handleCheckWhetherExam(w http.ResponseWriter, r *http.Request) {
	level, err := parsePathInt(r.PathValue("type"))
	if err != nil {
		m.fail(w, r, failf(3, "请求的参数为空"))
		return
	}
	account, user := m.account(r)
	data, err := m.service.CheckWhetherExam(r.Context(), account, user, level)
	m.respond(w, r, data, err)
}

// CheckWhetherExam mirrors ExamController::checkWetherExam and the per-level
// _canExam implementations (XiangExam/ShengExam/DianExam).
func (s *Service) CheckWhetherExam(ctx context.Context, accountID string, userID, level int64) (map[string]any, error) {
	if level < 0 || level > 2 {
		return nil, failf(1, "考试类型错误")
	}
	if !s.canExamTime(level) {
		return nil, failf(4, "现在不能答题")
	}
	role, st, err := s.load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	_ = role
	record := st.Exam.Records[fmt.Sprintf("%d", level)]
	week := weekKey(s.now())
	if record != nil && record.Week == week {
		switch level {
		case 1:
			return nil, failf(3, "你本周已经参加过省试了")
		case 2:
			return nil, failf(3, "你本周已经参加过殿试了")
		default:
			return nil, failf(3, "你本周已经参加过考试了")
		}
	}
	if level == 2 {
		province := st.Exam.Records["1"]
		if province == nil || province.Week != week || province.Flag != 1 {
			return nil, failf(4, "你本周省试没有通过，不能参加殿试")
		}
		return map[string]any{"id": examPaperID}, nil
	}
	// Official _canExam returns only errcode 0 for 乡试/省试.
	return map[string]any{}, nil
}

func (m *Module) handleUploadExamPoint(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	level, present, err := paramInt(body, "type")
	if err != nil || !present {
		m.fail(w, r, failf(3, "请求的参数为空"))
		return
	}
	point, hasPoint, err := paramInt(body, "point")
	if err != nil {
		m.fail(w, r, failf(1, "请求的参数为空"))
		return
	}
	duration, hasTime, err := paramInt(body, "time")
	if err != nil {
		m.fail(w, r, failf(1, "请求的参数为空"))
		return
	}
	skillExp, hasSkill, err := paramInt(body, "skillExp", "skillexp")
	if err != nil {
		m.fail(w, r, failf(1, "请求的参数为空"))
		return
	}
	rightCount, hasRight, err := paramInt(body, "rightCount", "rightcount")
	if err != nil {
		m.fail(w, r, failf(1, "请求的参数为空"))
		return
	}
	cheat, hasCheat, err := paramInt(body, "cheat")
	if err != nil {
		m.fail(w, r, failf(1, "请求的参数为空"))
		return
	}
	req := examUpload{
		Level: level, Point: point, Time: duration, SkillExp: skillExp,
		RightCount: rightCount, Cheat: cheat,
		HasPoint: hasPoint, HasTime: hasTime, HasSkill: hasSkill,
		HasRight: hasRight, HasCheat: hasCheat,
	}
	account, user := m.account(r)
	data, err := m.service.UploadExamPoint(r.Context(), account, user, req)
	m.respond(w, r, data, err)
}

type examUpload struct {
	Level      int64
	Point      int64
	RightCount int64
	Time       int64
	SkillExp   int64
	Cheat      int64
	HasPoint   bool
	HasRight   bool
	HasTime    bool
	HasSkill   bool
	HasCheat   bool
}

// UploadExamPoint mirrors ExamController::uploadExamPoint plus the three
// official level implementations. 乡试 has an empty upload body; 殿试 ignores
// rightCount/cheat; 省试 zeroes the point when cheat=1.
func (s *Service) UploadExamPoint(ctx context.Context, accountID string, userID int64, req examUpload) (map[string]any, error) {
	if req.Level < 0 || req.Level > 2 {
		return nil, failf(1, "考试类型错误")
	}
	if !s.canExamTime(req.Level) {
		return nil, failf(4, "本周答题时间已到，您的答题无效")
	}
	switch req.Level {
	case 1:
		if !req.HasPoint || !req.HasRight || !req.HasTime || !req.HasSkill || !req.HasCheat {
			return nil, failf(1, "请求的参数为空")
		}
	case 2:
		if !req.HasPoint || !req.HasTime || !req.HasSkill {
			return nil, failf(1, "请求的参数为空")
		}
	}
	out, err := s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) (any, error) {
		if req.Level == 0 {
			// XiangExam::uploadExamPoint is an empty method in the official code.
			return map[string]any{}, nil
		}
		week := weekKey(s.now())
		record := &examRecord{
			Week:       week,
			Point:      req.Point,
			RightCount: req.RightCount,
			Time:       req.Time,
			SkillExp:   req.SkillExp,
			Cheat:      req.Cheat,
		}
		if req.Level == 2 {
			record.RightCount = 0
			record.Cheat = 0
		}
		if record.Cheat != 0 {
			record.Point = 0
		}
		// flag/rank are written by the official ExamReward crontab after it
		// ranks tbl_exam_record; that job is not part of this build, so they
		// stay zero instead of inventing a pass threshold.
		st.Exam.Records[fmt.Sprintf("%d", req.Level)] = record
		return map[string]any{"point": record.Point}, nil
	})
	if err != nil {
		return nil, err
	}
	return out.(map[string]any), nil
}

func (m *Module) handleGetExamPoint(w http.ResponseWriter, r *http.Request) {
	level, err := parsePathInt(r.PathValue("type"))
	if err != nil {
		m.fail(w, r, failf(3, "请求的参数为空"))
		return
	}
	account, user := m.account(r)
	data, err := m.service.GetExamPoint(r.Context(), account, user, level)
	m.respond(w, r, data, err)
}

// GetExamPoint mirrors ExamController::getExamStatus: the board only opens in
// the view_area window, and the response carries rank/flag/point/time/
// rightCount/cheat from the reward join.
func (s *Service) GetExamPoint(ctx context.Context, accountID string, userID, level int64) (map[string]any, error) {
	if level != 1 && level != 2 {
		return nil, failf(4, "请到放榜时间再来查看")
	}
	if !s.canLookBoard(level) {
		left := formatLeft(s.examBoardDeadline(level).Sub(s.now()))
		return nil, failf(1, "距离发榜时间还有%s", left)
	}
	_, st, err := s.load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	record := st.Exam.Records[fmt.Sprintf("%d", level)]
	if record == nil {
		return nil, failf(1, "没有您的考试结果")
	}
	if level == 1 && record.Week != weekKey(s.now()) {
		return nil, failf(1, "没有您的考试结果")
	}
	data := map[string]any{
		"flag":  record.Flag,
		"point": record.Point,
		"time":  record.Time,
		"rank":  record.Rank,
		"cheat": record.Cheat,
		"msg":   "",
	}
	if level == 1 {
		data["rightCount"] = record.RightCount
	} else {
		data["guanzhi"] = 0
	}
	return data, nil
}
