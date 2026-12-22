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
	for index, row := range rows {
		rank := int64(index + 1)
		row["sort"] = rank
		row["grade"] = grade(rank)
		row["dsc"] = pickRating(s.ratingTier(boardType), rankScore(row, boardType))
	}

	total := int64(len(rows))
	totalPage := int64(1)
	if total > 0 {
		totalPage = (total + 9) / 10
	}
	if page < 1 {
		page = 1
	}
	if page > totalPage {
		page = totalPage
	}
	start := (page - 1) * 10
	end := page * 10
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
	for _, row := range rows {
		if rankScore(row, boardType) > rankScore(me, boardType) {
			better++
		}
	}
	if boardType == 4 && familyName != "" && text(me["menpai"]) != familyName {
		better = total
	}
	if total > 0 && better < total {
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
		"nums":       int64(10),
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
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("miscextra: loading role for rank list: %w", err)
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	boards := make([]any, 0, 4)
	for _, boardType := range []int64{1, 4, 2, 3} {
		data, err := s.boardObject(role, st, userID, boardType, 1, false)
		if err != nil {
			return nil, err
		}
		boards = append(boards, data)
	}
	return boards, nil
}
