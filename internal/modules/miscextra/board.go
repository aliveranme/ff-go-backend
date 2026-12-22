package miscextra

import (
	"context"
	"fmt"
	"sort"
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

// boardMetaFor 返回官方 board_type 对应的榜配置; 不支持的 id 回 ok=false。
//
// 官方常量: 1 高手 / 2 门派 / 3 财富 / 4 阅历 / 5 藏书 / 8 武藏 / 9 神兵。
// 客户端另外用 4 表示"我自己的门派榜", 与官方 RANK_TYPE_YUELI=4 冲突 ——
// 本服按客户端 (fz_api/misc_extra.py) 的口径: 4 = 玩家自己的门派榜。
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

// rankScore 是榜单排序键 (官方 MyBoard 逐榜取对应字段)。
func rankScore(row map[string]any, boardType int64) float64 {
	switch boardType {
	case 2:
		return float(row["money"])
	case 3:
		return float(row["yueli"])
	case 5:
		return float(row["book_point"])
	case 8:
		score := float(row["collectScore"])
		if score == 0 {
			score = float(row["weaponScore"]) + float(row["armorScore"])
		}
		return score
	case 9:
		return float(row["shenBingItemsNum"])
	}
	return float(row["kongfu"])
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

// seedRowMap 把一条种子行转成客户端要的榜行。
func seedRowMap(row seedRow) map[string]any {
	return map[string]any{
		"userid":           row.UserID,
		"name":             row.Name,
		"sex":              row.Sex,
		"looks":            row.Looks,
		"lv":               row.Lv,
		"menpai":           row.Menpai,
		"real_menpai":      row.RealMenpai,
		"kongfu":           row.Kongfu,
		"money":            row.Money,
		"yueli":            row.Yueli,
		"inheritCount":     row.InheritCount,
		"book_point":       row.BookPoint,
		"collectScore":     row.CollectScore,
		"weaponScore":      row.WeaponScore,
		"armorScore":       row.ArmorScore,
		"shenBingItemsNum": row.ShenBingItems,
		"title_id":         row.TitleID,
		"title_type":       row.TitleType,
		"head":             "",
		"portrait":         "",
	}
}

// selfRow 按角色档生成"我"这一行 (与 biwu/social 同一份角色档)。
func (s *Service) selfRow(role *roledata.Role, userID int64, st *state) map[string]any {
	familyID := familyOf(role, st)
	menpai := s.content.familyName(familyID)
	if menpai == "" {
		menpai = "江湖散人"
	}
	name := "无名侠客"
	if role != nil {
		if value := strings.TrimSpace(role.String("name")); value != "" {
			name = value
		}
	}
	sex := "男"
	looks := int64(20)
	lv := int64(1)
	kongfu := float64(0)
	money := int64(0)
	yueli := int64(0)
	inherit := int64(0)
	book := int64(0)
	collect := int64(0)
	weapon := int64(0)
	armor := int64(0)
	shenbing := int64(0)
	if role != nil {
		if value, ok := role.Doc["sex"].(string); ok && (value == "男" || value == "女") {
			sex = value
		}
		if value := number(role.Doc["looks"]); value > 0 {
			looks = value
		}
		if value := number(role.Doc["lv"]); value > 0 {
			lv = value
		}
		kongfu = float(role.Doc["kongfu"])
		money = number(role.Doc["money"])
		yueli = number(role.Doc["yueli"])
		inherit = number(role.Doc["inheritCount"])
		book = number(role.Doc["book_point"])
		if book == 0 {
			book = number(role.Doc["literaryBoxNum"])
		}
		collect = number(role.Doc["collectScore"])
		weapon = number(role.Doc["weaponScore"])
		armor = number(role.Doc["armorScore"])
		shenbing = number(role.Doc["shenBingItemsNum"])
	}
	return map[string]any{
		"userid":           userID,
		"name":             name,
		"sex":              sex,
		"looks":            looks,
		"lv":               lv,
		"menpai":           menpai,
		"real_menpai":      menpai,
		"kongfu":           kongfu,
		"money":            money,
		"yueli":            yueli,
		"inheritCount":     inherit,
		"book_point":       book,
		"collectScore":     collect,
		"weaponScore":      weapon,
		"armorScore":       armor,
		"shenBingItemsNum": shenbing,
		"title_id":         int64(160),
		"title_type":       int64(2),
		"head":             "",
		"portrait":         "",
	}
}

// boardObject 生成一张榜的完整应答体 (官方 data 的键)。
func (s *Service) boardObject(role *roledata.Role, st *state, userID int64, boardType, page int64, full bool) (map[string]any, error) {
	return s.boardObjectSized(role, st, userID, boardType, page, 10, 0, full)
}

// boardObjectSized 是 boardObject 的可调分页版本; 复用同一份种子/角色行与
// 评价表, 供 get_rank_list_3 与微服务榜接口使用。
func (s *Service) boardObjectSized(role *roledata.Role, st *state, userID int64, boardType, page, perPage, limit int64, full bool) (map[string]any, error) {
	meta, ok := boardMetaFor(boardType)
	if !ok {
		return nil, fail(codeBusiness, "排行榜不存在或已关闭")
	}
	me := s.selfRow(role, userID, st)
	familyName := ""
	if boardType == 4 {
		if name := s.content.familyName(familyOf(role, st)); name != "" {
			familyName = name
			meta.Title = name
		}
	}

	rows := make([]map[string]any, 0, len(s.content.seedRows)+1)
	for _, seed := range s.content.seedRows {
		rows = append(rows, seedRowMap(seed))
	}
	rows = append(rows, me)

	if boardType == 4 && familyName != "" {
		filtered := rows[:0]
		for _, row := range rows {
			if text(row["menpai"]) == familyName || text(row["real_menpai"]) == familyName {
				filtered = append(filtered, row)
			}
		}
		rows = filtered
	}

	sort.SliceStable(rows, func(i, j int) bool {
		left, right := rankScore(rows[i], boardType), rankScore(rows[j], boardType)
		if left != right {
			return left > right
		}
		return number(rows[i]["userid"]) < number(rows[j]["userid"])
	})
	if perPage <= 0 {
		perPage = 10
	}
	// 榜行在 limit 处截断, 但"我"的名次按完整榜计算 (官方 getMineRank 读
	// 全量 Redis 名次, 不因客户端请求的 total 变小而改变)。
	ranked := rows
	if limit > 0 && int64(len(rows)) > limit {
		rows = rows[:limit]
	}
	for index, row := range rows {
		rank := int64(index + 1)
		row["sort"] = rank
		row["grade"] = grade(rank)
		row["dsc"] = pickRating(s.ratingTier(boardType), rankScore(row, boardType))
	}

	total := int64(len(rows))
	totalPage := int64(1)
	if total > 0 {
		totalPage = (total + perPage - 1) / perPage
	}
	if page < 1 {
		page = 1
	}
	if page > totalPage {
		page = totalPage
	}
	start := (page - 1) * perPage
	end := page * perPage
	if end > total {
		end = total
	}
	var chunk []map[string]any
	if full {
		chunk = rows
	} else if start < total {
		chunk = rows[start:end]
	}
	if chunk == nil {
		chunk = []map[string]any{}
	}

	mine := make(map[string]any, len(me)+4)
	for key, value := range me {
		mine[key] = value
	}
	mine["dsc"] = pickRating(s.ratingTier(boardType), rankScore(me, boardType))
	better := int64(0)
	for _, row := range ranked {
		if rankScore(row, boardType) > rankScore(me, boardType) {
			better++
		}
	}
	if boardType == 4 && familyName != "" && text(me["menpai"]) != familyName {
		better = int64(len(ranked))
	}
	if len(ranked) > 0 && better < int64(len(ranked)) {
		rank := better + 1
		mine["sort"] = rank
		mine["grade"] = grade(rank)
	} else {
		mine["sort"] = "未入榜"
		mine["grade"] = "未入榜"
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
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("miscextra: loading role for board: %w", err)
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	full := !hasPage && (boardType == 5 || boardType == 8 || boardType == 9)
	data, err := s.boardObject(role, st, userID, boardType, page, full)
	if err != nil {
		return nil, err
	}
	return data, nil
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
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("miscextra: loading role for rank list: %w", err)
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	boards := make([]any, 0, 4)
	for index, boardType := range []int64{1, 4, 2, 3} {
		boardPage, perPage, limit := int64(1), int64(10), int64(0)
		if pageAll {
			boardPage = page
		} else if index == 0 && row > 0 && total > 0 {
			boardPage, perPage, limit = page, row, total
		}
		data, err := s.boardObjectSized(role, st, userID, boardType, boardPage, perPage, limit, false)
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
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("miscextra: loading role for micro board: %w", err)
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	return s.boardObject(role, st, userID, boardType, page, false)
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
