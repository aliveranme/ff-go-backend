package groupfight

import (
	"context"
	"fmt"
	"maps"
	"strconv"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// JoinRoom adds the saved role to the current room for its segment.
func (s *Service) JoinRoom(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	id := roledata.Identity{AccountID: accountID, UserID: userID}
	now := s.now()
	var out map[string]any
	err := s.roles.InTransaction(ctx, []roledata.Identity{id}, func(tx *roledata.Transaction) error {
		role, st, err := loadRoleState(ctx, tx, id)
		if err != nil {
			return err
		}
		st.prepare(now)
		if !st.Joined {
			applyProfile(&st, role, userID, now)
			st.Joined = true
		}
		st.pruneBuffs(now)
		room, err := s.joinRoom(ctx, tx.SQL, &st, id, now)
		if err != nil {
			return err
		}
		out, err = s.joinPayload(ctx, tx.SQL, &st, room, now)
		if err != nil {
			return err
		}
		return saveRoleState(ctx, tx, role, st)
	})
	if err != nil {
		return nil, err
	}
	s.flushNotices(ctx, id)
	return out, nil
}

// Board returns the current room and ranks its saved members by score.
func (s *Service) Board(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	id := roledata.Identity{AccountID: accountID, UserID: userID}
	now := s.now()
	out := map[string]any{"room": []any{}, "userlist": []any{}}
	err := s.roles.InTransaction(ctx, nil, func(tx *roledata.Transaction) error {
		if _, _, err := loadRoleState(ctx, tx, id); err != nil {
			return err
		}
		room, err := roomForMember(ctx, tx.SQL, sessionCycle(now).Key, id)
		if err != nil || room == nil {
			return err
		}
		entries, err := boardEntries(ctx, tx, room)
		if err != nil {
			return err
		}
		entries = entries[:min(len(entries), boardLimit)]
		userlist := make([]any, 0, len(entries))
		for i, entry := range entries {
			payload := entry.State.userPayload()
			payload["sort"] = i + 1
			payload["buffer"] = entry.State.bufferPayload(now)
			if name := entry.Role.String("name"); name != "" {
				payload["name"] = name
			}
			if level := entry.Role.Int("lv"); level > 0 {
				payload["lv"] = level
			}
			if sex := entry.Role.String("sex"); sex != "" {
				payload["sex"] = sex
			}
			userlist = append(userlist, payload)
		}
		info, err := s.roomInfo(ctx, tx.SQL, room, now)
		if err != nil {
			return err
		}
		out = map[string]any{"room": info, "userlist": userlist, "count_time": countTime(now)}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.flushNotices(ctx, id)
	return out, nil
}

// FightProcess starts a challenge or records its result for two room members.
func (s *Service) FightProcess(ctx context.Context, accountID string, userID int64, req fightRequest) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	id := roledata.Identity{AccountID: accountID, UserID: userID}
	now := s.now()
	switch req.Action {
	case actionStartFight:
		return s.startFight(ctx, id, req, now)
	case actionUploadFight:
		if req.Ret != resultWin && req.Ret != resultLose {
			return nil, failf(nil, "wrong result type")
		}
		return s.uploadFight(ctx, id, req, now)
	default:
		return nil, failf(nil, "went wrong")
	}
}

func (s *Service) startFight(ctx context.Context, id roledata.Identity, req fightRequest, now time.Time) (map[string]any, error) {
	out := map[string]any{}
	err := s.roles.InTransaction(ctx, nil, func(tx *roledata.Transaction) error {
		_, home, err := loadRoleState(ctx, tx, id)
		if err != nil {
			return err
		}
		home.prepare(now)
		if home.HasFirstPromotion == 1 {
			return failf(nil, "你已经晋级了，无法向其它玩家发起挑战")
		}
		room, err := roomForMember(ctx, tx.SQL, home.Cycle, id)
		if err != nil {
			return err
		}
		opp, ok := room.opponent(id, req.Opponent)
		if !ok {
			if isStopFightingTime(now) {
				return failf(nil, "现在是休战时间，不能开战")
			}
			if req.Opponent == memberID(&home) || room == nil {
				return failf(nil, "对手不存在")
			}
			return failf(nil, "获取玩家信息失败")
		}
		role, opponent, err := loadRoleState(ctx, tx, opp.Identity)
		if err != nil {
			return failf(err, "对手不存在")
		}
		opponent.prepare(now)
		if opponent.HasFirstPromotion == 1 {
			return failf(nil, "对方已经成功晋级，无法向它进行挑战")
		}
		if isStopFightingTime(now) {
			return failf(nil, "现在是休战时间，不能开战")
		}
		if !isCurrentMember(&opponent, room, opp) {
			return failf(nil, "对手不存在")
		}
		if home.LastFightUID == opp.UID && now.Unix()-home.LastFightTime < intervalMinutes*60 {
			return failf(nil, "不能频繁挑战同一个对手，请三分钟之后再来")
		}
		if req.OffLine || s.singlePlayer {
			out = staticUserData(role, &opponent, now)
			if role.String("userid") != strconv.FormatInt(opp.UID, 10) {
				out["userid"] = opp.UID
			}
		}
		return nil
	})
	return out, err
}

func (s *Service) uploadFight(ctx context.Context, id roledata.Identity, req fightRequest, now time.Time) (map[string]any, error) {
	key := sessionCycle(now).Key
	var opp roomMember
	// Find the opponent before taking the document locks. The membership is
	// checked again in the write transaction before either role is touched.
	err := s.roles.InTransaction(ctx, nil, func(tx *roledata.Transaction) error {
		room, err := roomForMember(ctx, tx.SQL, key, id)
		if err != nil {
			return err
		}
		var ok bool
		opp, ok = room.opponent(id, req.Opponent)
		if !ok {
			return failf(nil, "上传失败")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	var out map[string]any
	err = s.roles.InTransaction(ctx, []roledata.Identity{id, opp.Identity}, func(tx *roledata.Transaction) error {
		room, err := roomForMember(ctx, tx.SQL, key, id)
		if err != nil {
			return err
		}
		if member, ok := room.opponent(id, req.Opponent); !ok || member != opp {
			return failf(nil, "上传失败")
		}
		homeRole, home, err := loadRoleState(ctx, tx, id)
		if err != nil {
			return err
		}
		opponentRole, opponent, err := loadRoleState(ctx, tx, opp.Identity)
		if err != nil {
			return failf(err, "上传失败")
		}
		home.prepare(now)
		opponent.prepare(now)
		if !home.Joined || home.RoomID != room.wireID() || !isCurrentMember(&opponent, room, opp) {
			return failf(nil, "上传失败")
		}

		sig := strconv.FormatInt(opp.UID, 10) + "|" + req.Ret
		if report, ok := home.Reports[sig]; ok && now.Unix()-report.At < 60 {
			out = reportPayload(&report)
			return nil
		}
		if report := home.LastReport; report != nil && report.Sig == sig && now.Unix()-report.At < 60 {
			out = reportPayload(report)
			return nil
		}

		buffs, err := s.segmentBuffs(ctx, tx.SQL, home.SID, now)
		if err != nil {
			return err
		}
		home.consumeWineItem02(now)
		opponent.consumeWineItem02(now)
		win := req.Ret == resultWin
		var point, jiuchou int64
		if win {
			point, jiuchou = s.applyWin(&home, &opponent, buffs.IDs, room, now)
		} else {
			point, jiuchou = s.applyLose(&home, &opponent, buffs.IDs, now)
		}
		report := reportState{
			Sig: sig, At: now.Unix(), Win: win, Point: point,
			Jiuchou: jiuchou, WinsTimes: boolInt(win), OppName: opponent.UserName,
		}
		home.LastReport = &report
		if home.Reports == nil {
			home.Reports = map[string]reportState{}
		}
		maps.DeleteFunc(home.Reports, func(_ string, prior reportState) bool { return now.Unix()-prior.At >= 60 })
		home.Reports[sig] = report

		if err := saveRoleState(ctx, tx, homeRole, home); err != nil {
			return err
		}
		if err := saveRoleState(ctx, tx, opponentRole, opponent); err != nil {
			return err
		}
		if err := queueBattleResult(ctx, tx.SQL, room.ID, id, &home, opp); err != nil {
			return err
		}
		out = reportPayload(&report)
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.flushNotices(ctx, id)
	return out, nil
}

func isCurrentMember(st *state, room *roomState, member roomMember) bool {
	return st.Joined && st.RoomID == room.wireID() && memberID(st) == member.UID
}

// ChoosePromotion uses the role's ticket and records the room's winner atomically.
func (s *Service) ChoosePromotion(ctx context.Context, accountID string, userID int64) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	id := roledata.Identity{AccountID: accountID, UserID: userID}
	now := s.now()
	err := s.roles.InTransaction(ctx, []roledata.Identity{id}, func(tx *roledata.Transaction) error {
		role, st, err := loadRoleState(ctx, tx, id)
		if err != nil {
			return err
		}
		st.prepare(now)
		if !st.hasPromotionTicket(now) {
			return failf(nil, "您没有直接晋级的机会")
		}
		room, err := roomForMember(ctx, tx.SQL, st.Cycle, id)
		if err != nil {
			return err
		}
		if room != nil {
			if room.WinnerUID != 0 {
				return failf(nil, "该房间已经有直接晋级的玩家，您无法选择晋级")
			}
			if _, err := tx.SQL.ExecContext(ctx, `UPDATE groupfight_rooms SET winner_uid = ?, updated_at = ? WHERE id = ?`,
				memberID(&st), now.Unix(), room.ID); err != nil {
				return fmt.Errorf("groupfight: saving room winner: %w", err)
			}
		}
		st.HasFirstPromotion = 1
		st.PromotionExpiresAt = 0
		return saveRoleState(ctx, tx, role, st)
	})
	if err != nil {
		return nil, err
	}
	return "晋级成功", nil
}

func loadRoleState(ctx context.Context, tx *roledata.Transaction, id roledata.Identity) (*roledata.Role, state, error) {
	role, err := tx.Load(ctx, id)
	if err != nil {
		return nil, state{}, err
	}
	st, err := loadState(role)
	return role, st, err
}

func saveRoleState(ctx context.Context, tx *roledata.Transaction, role *roledata.Role, st state) error {
	if err := saveState(role, st); err != nil {
		return err
	}
	return tx.Save(ctx, role)
}
