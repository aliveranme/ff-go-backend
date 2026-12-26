package miscextra

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// boardMeta 是 MyBoard::_getBoardInfo 的一张榜配置 (标题/类型串/表头/排序口径)。
type boardMeta struct {
	Title  string
	Type   string
	Header []string
}

// boardMetaFor 按客户端的 board_type 选择榜单。
// 官方常量将 4 用于阅历榜，客户端用 3 请求名人堂、用 4 请求自己的门派榜。
func boardMetaFor(boardType int64) (boardMeta, bool) {
	switch boardType {
	case 1:
		return boardMeta{Title: "高手榜", Type: "kongfu_board", Header: []string{"名次", "昵称", "武学造诣"}}, true
	case 2:
		return boardMeta{Title: "财富榜", Type: "money_board", Header: []string{"名次", "昵称", "财富描述"}}, true
	case 3:
		return boardMeta{Title: "名人堂", Type: "yueli_board", Header: []string{"名次", "昵称", "江湖阅历"}}, true
	case 4:
		return boardMeta{Title: "门派榜", Type: "menpai_board", Header: []string{"名次", "昵称", "武学造诣"}}, true
	case 5:
		return boardMeta{Title: "藏书榜", Type: "shuji_board", Header: []string{"名次", "昵称", "藏书评价"}}, true
	case 8:
		return boardMeta{Title: "武藏榜", Type: "wuzang_board", Header: []string{"名次", "昵称", "武藏评价"}}, true
	case 9:
		return boardMeta{Title: "神兵榜", Type: "shenbing_board", Header: []string{"名次", "昵称", "神兵评价"}}, true
	}
	return boardMeta{}, false
}

type boardRole struct {
	role     *roledata.Role
	familyID string
}

type boardPool struct {
	mine  boardRole
	roles []boardRole
}

type boardPage struct {
	number int64
	size   int64
	limit  int64
	full   bool
}

type boardScore struct {
	count    uint64
	kongfu   float64
	hasValue bool
}

func (s boardScore) compare(other boardScore) int {
	return cmp.Or(cmp.Compare(s.count, other.count), cmp.Compare(s.kongfu, other.kongfu))
}

func (s boardScore) ratingValue() float64 {
	return cmp.Or(float64(s.count), s.kongfu)
}

func scoreCount(role *roledata.Role, key string) boardScore {
	value := strings.TrimSpace(role.String(key))
	if count, err := strconv.ParseInt(value, 10, 64); err == nil && count >= 0 {
		return boardScore{count: uint64(count), hasValue: true}
	}
	count, err := strconv.ParseFloat(value, 64)
	if err == nil && count >= 0 && count < 0x1p63 && count == math.Trunc(count) {
		return boardScore{count: uint64(count), hasValue: true}
	}
	return boardScore{}
}

func bookScore(role *roledata.Role) boardScore {
	book := scoreCount(role, "book_point")
	legacy := scoreCount(role, "literaryBoxNum")
	if book.count == 0 && legacy.hasValue {
		return legacy
	}
	return book
}

func rankScore(role *roledata.Role, boardType int64) boardScore {
	switch boardType {
	case 2:
		return scoreCount(role, "money")
	case 3:
		return scoreCount(role, "yueli")
	case 5:
		return bookScore(role)
	case 8:
		collect := scoreCount(role, "collectScore")
		if collect.count != 0 {
			return collect
		}
		weapon := scoreCount(role, "weaponScore")
		armor := scoreCount(role, "armorScore")
		return boardScore{
			count:    weapon.count + armor.count,
			hasValue: collect.hasValue || weapon.hasValue || armor.hasValue,
		}
	case 9:
		return scoreCount(role, "shenBingItemsNum")
	default:
		value := strings.TrimSpace(role.String("kongfu"))
		kongfu, err := strconv.ParseFloat(value, 64)
		if err == nil && kongfu >= 0 && !math.IsInf(kongfu, 0) {
			return boardScore{kongfu: kongfu, hasValue: true}
		}
		return boardScore{}
	}
}

// ratingTier 返回该榜使用的评价档位表。
func (s *Service) ratingTier(boardType int64) []descTier {
	switch boardType {
	case 2:
		return s.content.moneyDesc
	case 3:
		return s.content.yueliDesc
	}
	return s.content.kongfuDesc
}

// pickRating 取"不超过 value 的最高档"。
func pickRating(tiers []descTier, value float64) string {
	picked := ""
	for _, tier := range tiers {
		if value >= float64(tier.Score) {
			picked = tier.Text
		} else {
			break
		}
	}
	return picked
}

// grade 复刻客户端 RankingUI:createListView 的 gradeCast。
var gradeNames = []string{"壹", "贰", "叁", "肆", "伍", "陆", "柒", "捌", "玖", "拾"}

func grade(rank int64) string {
	if rank >= 1 && rank <= int64(len(gradeNames)) {
		return gradeNames[rank-1]
	}
	if rank > 9999 {
		return "9999+"
	}
	return strconv.FormatInt(rank, 10)
}

func (s *Service) boardRow(entry boardRole) map[string]any {
	role := entry.role
	menpai := cmp.Or(s.content.familyName(entry.familyID), "江湖散人")
	name := cmp.Or(strings.TrimSpace(role.String("name")), "无名侠客")
	sex := role.String("sex")
	if sex != "女" {
		sex = "男"
	}
	looks := role.Int("looks")
	if looks <= 0 {
		looks = 20
	}
	return map[string]any{
		"userid":           role.UserID,
		"name":             name,
		"sex":              sex,
		"looks":            looks,
		"lv":               max(1, role.Int("lv")),
		"menpai":           menpai,
		"real_menpai":      menpai,
		"kongfu":           rankScore(role, 1).kongfu,
		"money":            role.Currency("money"),
		"yueli":            role.Int("yueli"),
		"inheritCount":     role.Int("inheritCount"),
		"book_point":       int64(bookScore(role).count),
		"collectScore":     role.Int("collectScore"),
		"weaponScore":      role.Int("weaponScore"),
		"armorScore":       role.Int("armorScore"),
		"shenBingItemsNum": role.Int("shenBingItemsNum"),
		"title_id":         int64(160),
		"title_type":       int64(2),
		"head":             role.Int("head"),
		"portrait":         role.Int("portrait"),
		"guanzhi":          boardGuanzhi(role),
		"zhengji":          role.Int("officialAchievement"),
	}
}

// boardGuanzhi 返回榜行称号列用的官职（officialType，缺省回退 map_shop 科举结果）。
func boardGuanzhi(role *roledata.Role) int64 {
	if value := role.Int("officialType"); value > 0 {
		return value
	}
	return mapshopExamGuanzhi(role)
}

func (s *Service) loadBoardPool(ctx context.Context, accountID string, userID int64) (boardPool, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return boardPool{}, fmt.Errorf("miscextra: loading role for rankings: %w", err)
	}
	st, err := loadState(role)
	if err != nil {
		return boardPool{}, err
	}
	peers, err := s.roles.LocalRoles(ctx, roledata.Identity{AccountID: accountID, UserID: userID})
	if err != nil {
		return boardPool{}, fmt.Errorf("miscextra: loading local rankings: %w", err)
	}
	pool := boardPool{
		mine:  boardRole{role: role, familyID: familyOf(role, st)},
		roles: make([]boardRole, 0, len(peers)+1),
	}
	if userID > 0 {
		pool.roles = append(pool.roles, pool.mine)
	}
	seen := make(map[roledata.Identity]struct{}, len(peers))
	for _, peer := range peers {
		id := roledata.Identity{AccountID: peer.AccountID, UserID: peer.UserID}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		familyID := familyOf(peer, nil)
		if familyID == "" {
			// A missing or invalid sect fallback does not invalidate other scores.
			if st, err := loadState(peer); err == nil {
				familyID = familyOf(peer, st)
			}
		}
		pool.roles = append(pool.roles, boardRole{role: peer, familyID: familyID})
	}
	return pool, nil
}

type rankedRole struct {
	entry boardRole
	score boardScore
}

func (s *Service) boardObject(pool boardPool, boardType int64, paging boardPage) (map[string]any, error) {
	meta, ok := boardMetaFor(boardType)
	if !ok {
		return nil, fail(codeBusiness, "排行榜不存在或已关闭")
	}
	familyID := pool.mine.familyID
	familyName := s.content.familyName(familyID)
	hasSect := familyName != "" && familyID != "youxia" && familyID != "seclusion"
	if boardType == 4 && hasSect {
		meta.Title = familyName
	}

	rows := make([]rankedRole, 0, len(pool.roles))
	for _, entry := range pool.roles {
		if boardType == 4 && (!hasSect || entry.familyID != familyID) {
			continue
		}
		if score := rankScore(entry.role, boardType); score.hasValue {
			rows = append(rows, rankedRole{entry: entry, score: score})
		}
	}
	slices.SortFunc(rows, func(left, right rankedRole) int {
		if order := right.score.compare(left.score); order != 0 {
			return order
		}
		a, b := left.entry.role, right.entry.role
		return cmp.Or(cmp.Compare(a.UserID, b.UserID), cmp.Compare(a.AccountID, b.AccountID))
	})

	tiers := s.ratingTier(boardType)
	mine := s.boardRow(pool.mine)
	mineScore := rankScore(pool.mine.role, boardType)
	mine["dsc"] = ""
	if mineScore.hasValue {
		mine["dsc"] = pickRating(tiers, mineScore.ratingValue())
	}
	mine["sort"], mine["grade"] = "未入榜", "未入榜"
	canRankMine := mineScore.hasValue && pool.mine.role.UserID > 0
	if canRankMine && (boardType != 4 || hasSect) {
		// 我的名次按全榜中分数严格更高的人数计算。同分时列表仍有连续序号。
		index := slices.IndexFunc(rows, func(row rankedRole) bool { return row.score.compare(mineScore) == 0 })
		if index >= 0 {
			rank := int64(index + 1)
			mine["sort"], mine["grade"] = rank, grade(rank)
		}
	}

	total := int64(len(rows))
	if paging.limit > 0 {
		total = min(total, paging.limit)
	}
	perPage := paging.size
	totalPage := int64(1)
	if total > 0 {
		totalPage = (total-1)/perPage + 1
	}
	page := min(max(paging.number, 1), totalPage)
	start, end := int64(0), total
	if !paging.full {
		start = (page - 1) * perPage
		end = start + min(perPage, total-start)
	}
	chunk := make([]map[string]any, 0, end-start)
	for index, ranked := range rows[start:end] {
		rank := start + int64(index) + 1
		row := s.boardRow(ranked.entry)
		row["sort"], row["grade"] = rank, grade(rank)
		row["dsc"] = pickRating(tiers, ranked.score.ratingValue())
		chunk = append(chunk, row)
	}
	return map[string]any{
		"title":      meta.Title,
		"type":       meta.Type,
		"header":     meta.Header,
		"total_nums": total,
		"board_type": boardType,
		"page":       page,
		"total_page": totalPage,
		"nums":       perPage,
		"body": map[string]any{
			"list": chunk,
			"mine": mine,
		},
	}, nil
}

// GetBoard 实现 POST /api/v5/get_board/{board_type}
// (BoardController::getBoardByType → MyBoard::getBoardByType)。
func (s *Service) GetBoard(ctx context.Context, accountID string, userID int64, boardType int64, page int64, hasPage bool) (map[string]any, error) {
	pool, err := s.loadBoardPool(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	full := !hasPage && (boardType == 5 || boardType == 8 || boardType == 9)
	return s.boardObject(pool, boardType, boardPage{number: page, size: 10, full: full})
}

// RankList4 实现 POST /api/v5/get_rank_list_4 (BoardController::getAllBoard)。
// 顺序与客户端四页签一致: 高手榜 / 我的门派榜 / 财富榜 / 名人堂。
func (s *Service) RankList4(ctx context.Context, accountID string, userID int64) ([]any, error) {
	return s.rankBoards(ctx, accountID, userID, 1, 0, 0, false)
}

// RankList2 实现 GET /api/v5/get_rank_list_2 (BoardController::getDefaultBoard)。
// 官方旧榜的页签顺序与 get_rank_list_4 相同; 本服复用同一份榜内容,
// 只把官方旧榜的 type 换回 JHLeaderboard 的 total_board/menpai_board。
func (s *Service) RankList2(ctx context.Context, accountID string, userID int64) ([]any, error) {
	boards, err := s.rankBoards(ctx, accountID, userID, 1, 0, 0, false)
	if err != nil {
		return nil, err
	}
	legacyTypes := []string{"total_board", "menpai_board", "total_board", "total_board"}
	for index, board := range boards {
		if index < len(legacyTypes) {
			if object, ok := board.(map[string]any); ok {
				object["type"] = legacyTypes[index]
			}
		}
	}
	return boards, nil
}

// RankList3 实现 POST /api/v5/get_rank_list_3 (BoardController::getBoardByPage)。
// 官方 NewBoard::getLeaderBoards($userid, $page, $row, $total) 只对总榜分页
// (row 条/页, 最多 total 条); 门派/财富/名人堂仍是第 1 页前 10 条。
func (s *Service) RankList3(ctx context.Context, accountID string, userID int64, page, row, total int64) ([]any, error) {
	if row <= 0 || total <= 0 {
		return nil, fail(codeParam, "参数错误")
	}
	boards, err := s.rankBoards(ctx, accountID, userID, page, row, total, false)
	if err != nil {
		return nil, err
	}
	// NewBoard::getTotalKongfuBoard 的 type 是 total_board (与单榜接口的
	// kongfu_board 不同)。
	if len(boards) > 0 {
		if object, ok := boards[0].(map[string]any); ok {
			object["type"] = "total_board"
		}
	}
	return boards, nil
}

// rankBoards 生成四页签榜单; page/row/total 只作用于总榜 (官方旧接口口径),
// 其余三张榜固定第 1 页 10 条; pageAll 时四张榜都用 page (微服务总榜接口)。
func (s *Service) rankBoards(ctx context.Context, accountID string, userID int64, page, row, total int64, pageAll bool) ([]any, error) {
	pool, err := s.loadBoardPool(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	boards := make([]any, 0, 4)
	for index, boardType := range []int64{1, 4, 2, 3} {
		paging := boardPage{number: 1, size: 10}
		if pageAll {
			paging.number = page
		} else if index == 0 && row > 0 && total > 0 {
			paging = boardPage{number: page, size: row, limit: total}
		}
		data, err := s.boardObject(pool, boardType, paging)
		if err != nil {
			return nil, err
		}
		boards = append(boards, data)
	}
	return boards, nil
}

// MicroAllBoards 实现微服务榜接口 getAllBoardFromMicroServer (官方转发到
// 微服务; 本服没有微服务, 用同一份榜内容作答, 见 doc.go)。
func (s *Service) MicroAllBoards(ctx context.Context, accountID string, userID int64, page int64) ([]any, error) {
	return s.rankBoards(ctx, accountID, userID, page, 0, 0, true)
}

// MicroSingleBoard 实现微服务单榜接口 getBoardByTypeFromMicroServer。
func (s *Service) MicroSingleBoard(ctx context.Context, accountID string, userID int64, boardType, page int64) (map[string]any, error) {
	return s.GetBoard(ctx, accountID, userID, boardType, page, true)
}

// UserDesignation 实现 GET /api/v5/get_user_designation
// (BoardController::getUserDesignation)。
//
// 官方 data: exam{guanzhi,zhengji,is_normal} + jiaren.is_list + gongzi.is_list。
// 官职/政绩读角色档 officialType/officialAchievement (与 miscsystems 同一份
// 镜像); 本服没有佳人榜/公子榜, 按官方"未上榜"口径作答: jiaren 未上榜 ⇒
// is_list=1, gongzi 分数 0 ⇒ is_list=0 (官方 getUserRank/getUserScore 的无记录分支)。
func (s *Service) UserDesignation(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("miscextra: loading role for designation: %w", err)
	}
	guanzhi := number(role.Doc["officialType"])
	zhengji := number(role.Doc["officialAchievement"])
	if guanzhi <= 0 {
		// 兜底读 mapshop _mapshop.exam.records["2"].guanzhi（官方 get_user_designation
		// 在角色档未同步时按科举结果作答，G2-175）。
		guanzhi = mapshopExamGuanzhi(role)
	}
	if guanzhi < 0 {
		guanzhi = 0
	}
	normal := "Y"
	if zhengji < 0 {
		normal = "N"
	}
	return map[string]any{
		"exam": map[string]any{
			"guanzhi":   guanzhi,
			"zhengji":   zhengji,
			"is_normal": normal,
		},
		"jiaren": map[string]any{"is_list": int64(1)},
		"gongzi": map[string]any{"is_list": int64(0)},
	}, nil
}

// mapshopExamGuanzhi 读取 mapshop 模块殿试记录的官职代码（只读）。
func mapshopExamGuanzhi(role *roledata.Role) int64 {
	raw := strings.TrimSpace(role.String("_mapshop"))
	if raw == "" {
		return 0
	}
	var doc struct {
		Exam struct {
			Records map[string]struct {
				Guanzhi int64 `json:"guanzhi"`
			} `json:"records"`
		} `json:"exam"`
	}
	if json.Unmarshal([]byte(raw), &doc) != nil {
		return 0
	}
	if record, ok := doc.Exam.Records["2"]; ok && record.Guanzhi > 0 {
		return record.Guanzhi
	}
	return 0
}
