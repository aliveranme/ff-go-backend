package shenbing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
)

const (
	// shenBingItemsKey 是角色存档里神兵本体的容器（客户端 `shenBingItems`）。
	shenBingItemsKey = "shenBingItems"
	// upgradeCurrencyKeys 是 `SkillBreakThroughPresent` 必读的四个货币键。
	upgradeCurrencyKeys = 4
	// cuilianReplayWindow 与 Python 参考一致：同一上传 10 秒内只记一次。
	cuilianReplayWindow = 10 * time.Second
	// makeReplayWindow 防止打造请求被 HTTP 重试重复落库。
	makeReplayWindow = 10 * time.Second
	// upgradeReplayWindow 防止突破请求重发导致重复扣费。
	upgradeReplayWindow = 10 * time.Second
	// maxCuilianNameLength 仅用于拒绝明显异常的武器标识/名字（客户端上限之内）。
	maxWeaponNameLength = 64
	// removeYuanbaoPrice 是客户端唯一调用点 `XiuLi.lua:326` 使用的业务价：
	// `Definition.lua:170` SHENBING_JIAGONG_PAYYUANBAO = 30（神兵修理/加工）。
	// 服务端不采信 URL 路径上的 num，按该业务价重算扣款。
	removeYuanbaoPrice int64 = 30
)

var upgradeCurrencies = []string{"amartial", "bmartial", "cmartial", "dmartial"}

// colorTag 是客户端名字的全部颜色码（`ShenBingDuanZao.lua:609-760` 的
// commands 表）。客户端用 string.gsub 在整串里删除所有颜色码，因此这里
// 也按出现位置全局删除，且长码在前（YELL 在 YEL 之前）。
var colorTag = regexp.MustCompile(`(?:YELL|ORN|RED|GRN|YEL|BLU|MAG|CYN|WHT|PNK|HIR|HIG|HIY|HIB|HIM|HIC|HIW|RAN|NOR|LUC|DWT|GLD|ORA|DEO|CLO)`)

// Service 是神兵域的领域入口。
type Service struct {
	roles    *roledata.Service
	economy  *economy.Service
	versions *dataver.Counter
	content  *Content
	store    *store
	log      *slog.Logger
	now      func() time.Time

	writeMu sync.Mutex
}

// NewService 构造神兵服务；所有依赖都必须非空。
func NewService(roles *roledata.Service, economySvc *economy.Service, versions *dataver.Counter, content *Content, st *store, log *slog.Logger) (*Service, error) {
	if roles == nil {
		return nil, errors.New("shenbing: roledata service is required")
	}
	if economySvc == nil {
		return nil, errors.New("shenbing: economy service is required")
	}
	if versions == nil {
		return nil, errors.New("shenbing: dataver counter is required")
	}
	if content == nil {
		return nil, errors.New("shenbing: content is required")
	}
	if st == nil {
		return nil, errors.New("shenbing: SQLite store is required")
	}
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		roles: roles, economy: economySvc, versions: versions,
		content: content, store: st, log: log, now: time.Now,
	}, nil
}

// Content 暴露只读配置，供测试断言。
func (s *Service) Content() *Content { return s.content }

// BlockedWord 校验名字；命中时返回那个屏蔽词。
func (s *Service) BlockedWord(_ context.Context, text string) (string, error) {
	if hit := s.content.blockedWord(text); hit != "" {
		return hit, failf(1, "something wrong")
	}
	return "", nil
}

// RandomWeaponDesc 返回官方 `getWeaponDesc` 的随机拔剑/回鞘描述。
// 官方只接受 weapon_type 1..4，其它值一律 errcode 1。
func (s *Service) RandomWeaponDesc(_ context.Context, rawType string) (map[string]any, error) {
	weaponType, ok := asInt64(rawType)
	if !ok || weaponType < 1 || weaponType > 4 {
		return nil, failf(1, "")
	}
	name := weaponTypes[weaponType]
	row, ok := s.content.randomTakeoff(name)
	if !ok || row.Wear == "" || row.Take == "" {
		return nil, failf(1, "配置缺少拔剑/回鞘描述")
	}
	return map[string]any{"weapon_out": row.Wear, "weapon_in": row.Take}, nil
}

// UserShenbings 返回角色存档里的神兵本体（官方 `getUserShenBingItems`）。
// 缺 typeDesc 时按 bType 从 itemOfFurnaceInfo 补。
func (s *Service) UserShenbings(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		if errors.Is(err, roledata.ErrNotFound) {
			return map[string]any{"shenBingItems": []any{}}, nil
		}
		return nil, describeError(err)
	}
	items := roleWeapons(role)
	out := make([]any, 0, len(items))
	for _, weapon := range items {
		node := make(map[string]any, len(weapon)+1)
		for key, value := range weapon {
			node[key] = value
		}
		if stringValue(node["typeDesc"]) == "" {
			if desc := s.content.descForWeapon(stringValue(node["bType"])); desc != "" {
				node["typeDesc"] = desc
			}
		}
		node["id"] = stringValue(node["id"])
		out = append(out, node)
	}
	return map[string]any{"shenBingItems": out}, nil
}

// CuilianNums 返回某把武器的淬炼成功次数（官方 `getWeaponCuilianNum`）。
// 应答本身就是"材料 → 次数"的映射，故意不带 dataVer。
func (s *Service) CuilianNums(ctx context.Context, accountID string, userID int64, weaponID, itemID string) (map[string]int64, error) {
	weaponID = strings.TrimSpace(weaponID)
	if weaponID == "" {
		return nil, failf(1, "")
	}
	counts, err := s.store.cuilianCounts(ctx, accountID, userID, weaponID)
	if err != nil {
		return nil, err
	}
	// 合并角色档旧账 shenBingItems[].cuilianitems（早期存档/旧版本只把
	// 成功次数写这里）。两边取较大值，SQL 账本仍为增量权威（G7-373）。
	if role, roleErr := s.roles.Load(ctx, accountID, userID); roleErr == nil {
		for id, legacy := range legacyWeaponCuilian(role, weaponID) {
			if legacy > counts[id] {
				counts[id] = legacy
			}
		}
	} else if !errors.Is(roleErr, roledata.ErrNotFound) {
		return nil, describeError(roleErr)
	}
	if strings.TrimSpace(itemID) != "" {
		itemID = strings.TrimSpace(itemID)
		return map[string]int64{itemID: counts[itemID]}, nil
	}
	if counts == nil {
		counts = map[string]int64{}
	}
	return counts, nil
}

// CuilianUpload 是客户端上报的淬炼结果（官方 `incrWeaponCuilianNum`）。
// `sum` 是客户端在本次上传**之前**的 cuilianCount 成功总数；服务端账
// 已更大时直接成功（旧请求/回档重放），否则累加本批成功/失败次数。
type CuilianUpload struct {
	WeaponID string
	Results  map[string][2]int64 // itemID -> [成功, 失败]
	Sum      int64
}

func (s *Service) IncrCuilian(ctx context.Context, accountID string, userID int64, upload CuilianUpload) (map[string]any, error) {
	weaponID := strings.TrimSpace(upload.WeaponID)
	if weaponID == "" || len(upload.Results) == 0 || upload.Sum < 0 {
		return nil, failf(1, "")
	}
	for itemID := range upload.Results {
		if _, ok := s.content.CuilianItems[itemID]; !ok {
			return nil, failf(1, "非法的淬炼材料")
		}
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	key, err := cuilianKey(upload)
	if err != nil {
		return nil, err
	}
	now := s.now()
	var addSuccess, addFailure int64
	rows := make([]cuilianRow, 0, len(upload.Results))
	for itemID, counts := range upload.Results {
		success := max(0, counts[0])
		failure := max(0, counts[1])
		addSuccess += success
		addFailure += failure
		rows = append(rows, cuilianRow{ItemID: itemID, Success: success, Failure: failure})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ItemID < rows[j].ItemID })

	// 纯失败批次不改变成功总数 sum，官方每批都会累加 number2；若套用
	// 10 秒回执会把连续两次失败合并成一次。因此只有含成功次数的批次
	// 才走限时回放（它们本身也受 total>sum 的单调保护）。
	if addSuccess > 0 {
		if payload, ok, err := s.store.replay(ctx, accountID, userID, "cuilian", key, cuilianReplayWindow, now); err != nil {
			return nil, err
		} else if ok {
			return payload, nil
		}
	}

	total, err := s.store.cuilianTotal(ctx, accountID, userID, weaponID)
	if err != nil {
		return nil, err
	}

	payload := map[string]any{
		"wid": weaponID, "sucNum": addSuccess, "defNum": addFailure,
	}
	if addSuccess > 0 && total > upload.Sum {
		// 客户端上报的 cuilianCount 是"本批之前"的成功总数（它随后才 +1）。
		// 服务端已记更多时说明这是旧请求/回档重放，保持服务端更大的账，不再累加。
		payload["cuilianCount"] = total
		if err := s.store.remember(ctx, accountID, userID, "cuilian", key, payload, now); err != nil {
			return nil, err
		}
		return payload, nil
	}
	if err := s.store.applyCuilian(ctx, accountID, userID, weaponID, rows, now.Unix()); err != nil {
		return nil, err
	}
	payload["cuilianCount"] = total + addSuccess
	if addSuccess > 0 {
		if err := s.store.remember(ctx, accountID, userID, "cuilian", key, payload, now); err != nil {
			return nil, err
		}
	}
	return payload, nil
}

func cuilianKey(upload CuilianUpload) (string, error) {
	raw, err := json.Marshal(upload.Results)
	if err != nil {
		return "", fmt.Errorf("shenbing: encoding cuilian results: %w", err)
	}
	digest := sha256.Sum256(raw)
	return upload.WeaponID + "|" + strconv.FormatInt(upload.Sum, 10) + "|" + hex.EncodeToString(digest[:8]), nil
}

// MakeWeapon 落地一把新神兵（客户端 `make_weapon` 契约；官方路由表里没有
// 这条接口，属于 Python 私服补充）。
func (s *Service) MakeWeapon(ctx context.Context, accountID string, userID int64, weaponType int64, name string, color int64) (map[string]any, error) {
	name = strings.TrimSpace(name)
	if weaponType < 1 || weaponType > 4 {
		return nil, failf(1, "只有剑/刀/棍/鞭可以锻造")
	}
	if name == "" {
		return nil, failf(1, "名字不能为空")
	}
	if len([]rune(name)) > maxWeaponNameLength {
		return nil, failf(1, "名字过长")
	}
	if hit := s.content.blockedWord(name); hit != "" {
		return nil, failf(1, fmt.Sprintf("%s 是非法词汇，请更换后再试。", hit))
	}
	base, ok := s.content.baseFor(weaponType)
	if !ok {
		return nil, failf(1, "锻造配置缺失")
	}
	if color <= 0 {
		color = 1
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	now := s.now()
	key := fmt.Sprintf("make:%d:%s:%d", weaponType, name, color)
	if payload, ok, err := s.store.replay(ctx, accountID, userID, "make", key, makeReplayWindow, now); err != nil {
		return nil, err
	} else if ok {
		return payload, nil
	}

	weaponTypeName := weaponTypes[weaponType]
	takeoff, hasTakeoff := s.content.randomTakeoff(weaponTypeName)
	weapon := map[string]any{
		"id":                 "",
		"name":               name,
		"type":               weaponTypeName,
		"bType":              base.Weapon,
		"wpType":             "神兵",
		"damage":             base.Damage,
		"yindu":              base.Hardness,
		"rendu":              base.Toughness,
		"weight":             base.Weight,
		"effctNum":           base.Characteristics,
		"wanhaodu":           int64(100),
		"typeDesc":           base.Desc,
		"nameColor":          base.Color,
		"colorid":            color,
		"weaponLookId":       s.content.randomLookID(),
		"equipDescId":        takeoff.DesID,
		"status":             int64(2),
		"canEquip":           int64(1),
		"cuilianCount":       int64(0),
		"cuilianFailedCount": int64(0),
		"useNeiLi":           int64(0),
	}
	if weapon["nameColor"] == "" {
		weapon["nameColor"] = defaultNameColor
	}
	desc := s.content.describe(weapon)
	weapon["desc"] = desc

	var assignedID string
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		items := roleWeapons(role)
		assignedID = nextWeaponID(userID, items)
		weapon["id"] = assignedID
		items = append(items, weapon)
		setRoleWeapons(role, items)
		// 客户端锻造完成会把神兵 id 也加进背包物品数组 (Role_Item:addItemCount
		// 经 getOneItemByKey 找到 shenBingItems 里的武器)，否则重登后
		// NetRoleDataProxy / status 2→3 修复看不到这把神兵。
		role.AddItem(assignedID, 1)
		return nil
	})
	if err != nil {
		if errors.Is(err, roledata.ErrNotFound) {
			return nil, failf(1, "角色存档不存在")
		}
		return nil, describeError(err)
	}

	payload := map[string]any{
		"desc": desc, "out": takeoff.Wear, "weapon_in": takeoff.Take,
		"id": assignedID, "name": name, "weapon_type": weaponType,
		"dataVer": s.versions.Next(),
	}
	if !hasTakeoff {
		payload["out"], payload["weapon_in"] = "", ""
	}
	if err := s.store.remember(ctx, accountID, userID, "make", key, payload, now); err != nil {
		return nil, err
	}
	return payload, nil
}

// UpgradeWeapon 记录内力/黄金升级后的武器状态（官方 `upgradeWeapon`）。
// 客户端只读 data.desc，因此升级不改重量/硬度/坚韧度，只按真实属性重算描述。
func (s *Service) UpgradeWeapon(ctx context.Context, accountID string, userID int64, weaponType int64, name string, color, goldLevel, neiliLevel, neiliCast, goldCast int64) (map[string]any, error) {
	name = strings.TrimSpace(name)
	if _, known := weaponTypes[weaponType]; !known {
		return nil, failf(1, "invalid param")
	}
	if name == "" {
		return nil, failf(1, "invalid param")
	}
	weaponTypeName := weaponTypes[weaponType]

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	var weapon map[string]any
	var desc string
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		items := roleWeapons(role)
		index := findWeapon(items, name, weaponTypeName)
		top := topLevelWeapon(role)
		topMatches := top != nil && findWeapon([]map[string]any{top}, name, weaponTypeName) == 0
		if index < 0 && !topMatches {
			return failf(1, "武器不存在")
		}
		if index >= 0 {
			weapon = items[index]
			desc = s.upgradeWeaponState(weapon, weaponTypeName, color, goldLevel, neiliLevel, neiliCast, goldCast)
			setRoleWeapons(role, items)
		}
		// 旧版 ShenBingLayer 升级的是顶层 role.shenBingweapon；两处都同步，
		// 避免上传存档时 shenBingItems 被旧对象覆盖。
		if topMatches {
			topDesc := s.upgradeWeaponState(top, weaponTypeName, color, goldLevel, neiliLevel, neiliCast, goldCast)
			if weapon == nil {
				weapon = top
				desc = topDesc
			}
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, roledata.ErrNotFound) {
			return nil, failf(1, "角色存档不存在")
		}
		return nil, err
	}
	return map[string]any{
		"desc": desc, "id": stringValue(weapon["id"]), "name": name,
		"weapon_gold_level": goldLevel, "weapon_neili_level": neiliLevel,
		"dataVer": s.versions.Next(),
	}, nil
}

// RemoveYuanbao 扣除元宝（客户端 `remove_yuanbao/<num>/<trans_id>`）。
// 同一 trans_id 只扣一次；data 非空，客户端据 MapIsEmpty 判网络异常。
func (s *Service) RemoveYuanbao(ctx context.Context, accountID string, userID int64, num int64, transID string) (map[string]any, error) {
	transID = strings.TrimSpace(transID)
	if num <= 0 {
		return nil, failf(1, "消耗数量不正确")
	}
	if transID == "" {
		return nil, failf(1, "缺少交易流水号")
	}
	// 业务价由服务端固定（SHENBING_JIAGONG_PAYYUANBAO=30），路径上的 num
	// 只做形状校验，不参与扣款；客户端篡改 num 不能少扣。
	cost := removeYuanbaoPrice

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	if handled, balance, ok, err := s.store.yuanbaoTransaction(ctx, accountID, userID, transID); err != nil {
		return nil, err
	} else if ok {
		return map[string]any{
			"yuanbao": balance, "num": handled, "trans_id": transID,
			"cost": handled, "type": "yuanbao", "dataVer": s.versions.Next(),
		}, nil
	}

	update, err := s.economy.UpdateCurrencies(ctx, accountID, userID, "remove",
		[]economy.CurrencyDelta{{Currency: wallet.AccountCurrency, Amount: cost}}, "shenbing:yuanbao")
	if err != nil {
		if errors.Is(err, wallet.ErrInsufficientFunds) || errors.Is(err, roledata.ErrInsufficientCurrency) {
			// 客户端 XiuLi.lua 先判 data 非空再判 errcode；失败也必须带余额壳，
			// 否则显示“网络异常”且不把流水标为 FAILED。
			balance := int64(0)
			if view, viewErr := s.economy.CurrencyView(ctx, accountID, userID, wallet.AccountCurrency); viewErr == nil {
				balance = view.Number
			}
			return nil, failDataf(1, "元宝不足", map[string]any{
				"yuanbao": balance, "num": int64(0), "trans_id": transID,
				"cost": cost, "type": "yuanbao",
			})
		}
		return nil, describeError(err)
	}
	balance := update.Balances[wallet.AccountCurrency]
	if err := s.store.putYuanbaoTransaction(ctx, accountID, userID, transID, cost, balance, s.now().Unix()); err != nil {
		return nil, err
	}
	return map[string]any{
		"yuanbao": balance, "num": cost, "trans_id": transID,
		"cost": cost, "type": "yuanbao", "dataVer": s.versions.Next(),
	}, nil
}

// UpdateDataState 保存客户端数据状态（官方 `updateDataState`）。
func (s *Service) UpdateDataState(ctx context.Context, accountID string, userID int64, dataID string, state int64) (map[string]any, error) {
	dataID = strings.TrimSpace(dataID)
	if dataID == "" {
		return nil, failf(1, "参数错误")
	}
	if err := s.store.putDataState(ctx, accountID, userID, dataID, state, s.now().Unix()); err != nil {
		return nil, err
	}
	return map[string]any{"id": dataID, "state": state, "dataVer": s.versions.Next()}, nil
}

// MartialUpgrade 消耗武学突破货币（官方 `ChallengeMapSystem::martialUpgrade`）。
// 配置来自 skillBreakThrough.lua["武学突破"]；`id` 是下一档突破配置 id，
// resource 是货币消耗，reitem 是回给客户端扣除的道具清单。
func (s *Service) MartialUpgrade(ctx context.Context, accountID string, userID int64, breakID, martialID string, currencyVersion int64) (map[string]any, error) {
	breakID = strings.TrimSpace(breakID)
	if breakID == "" {
		return nil, failf(1, "参数出错")
	}
	row, ok := s.content.SkillBreak[breakID]
	if !ok {
		return nil, failf(1, "配置参数错误")
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	now := s.now()
	key := fmt.Sprintf("martial:%s:%s:%d", breakID, martialID, currencyVersion)
	if payload, ok, err := s.store.replay(ctx, accountID, userID, "martial", key, upgradeReplayWindow, now); err != nil {
		return nil, err
	} else if ok {
		return payload, nil
	}

	deltas := make([]economy.CurrencyDelta, 0, len(row.Resource))
	for _, cost := range row.Resource {
		deltas = append(deltas, economy.CurrencyDelta{Currency: cost.ID, Amount: cost.Num})
	}
	var version int64
	if len(deltas) > 0 {
		update, err := s.economy.UpdateCurrencies(ctx, accountID, userID, "remove", deltas, "shenbing:martial")
		if err != nil {
			if errors.Is(err, wallet.ErrInsufficientFunds) || errors.Is(err, roledata.ErrInsufficientCurrency) {
				return nil, failf(1, "突破资源不足，突破失败")
			}
			return nil, describeError(err)
		}
		version = update.CurrencyVersion
	}
	if version <= 0 {
		role, err := s.roles.Load(ctx, accountID, userID)
		if err != nil {
			return nil, describeError(err)
		}
		version = roleCurrencyVersion(role)
	}
	balances, err := s.currencyList(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	payload := map[string]any{
		"reitem_list":     costList(row.Reitem),
		"resource_list":   costList(row.Resource),
		"currency_list":   balances,
		"currencyVersion": version,
		"dataVer":         s.versions.Next(),
	}
	for currency, balance := range balances {
		payload[currency] = balance
	}
	if err := s.store.remember(ctx, accountID, userID, "martial", key, payload, now); err != nil {
		return nil, err
	}
	s.log.Info("martial breakthrough", "account", accountID, "user", userID,
		"break_id", breakID, "martial", martialID)
	return payload, nil
}

// ZhaoUpgrade 消耗招式突破道具（官方 `ChallengeMapSystem::skillUpgrade`）。
func (s *Service) ZhaoUpgrade(ctx context.Context, accountID string, userID int64, breakID, zhaoID string, currencyVersion int64) (map[string]any, error) {
	breakID = strings.TrimSpace(breakID)
	zhaoID = strings.TrimSpace(zhaoID)
	if breakID == "" {
		return nil, failf(1, "参数出错")
	}
	row, ok := s.content.ZhaoBreak[breakID]
	if !ok {
		return nil, failf(1, "配置参数错误")
	}
	if row.ActiveSkillType == 0 {
		return nil, failf(1, "此技能无法突破")
	}
	if zhaoID != "" {
		if skillType, known := s.content.zhaoType(zhaoID); known && skillType != row.ActiveSkillType {
			return nil, failf(1, "突破配置与招式不匹配")
		}
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	now := s.now()
	key := fmt.Sprintf("zhao:%s:%s:%d", breakID, zhaoID, currencyVersion)
	if payload, ok, err := s.store.replay(ctx, accountID, userID, "zhao", key, upgradeReplayWindow, now); err != nil {
		return nil, err
	} else if ok {
		return payload, nil
	}

	// 续卷在官方货币表 monetarymanagement.lua 中是服务器货币
	// (currencytype=2, skillUpItem01..08)，官方 skillUpgrade 通过
	// CurrencyFactory 扣除；本服货币落在角色档顶层字段，因此必须走
	// economy.UpdateCurrencies，不能按背包物品处理。
	var version int64
	if len(row.Reitem) > 0 {
		deltas := make([]economy.CurrencyDelta, 0, len(row.Reitem))
		for _, cost := range row.Reitem {
			deltas = append(deltas, economy.CurrencyDelta{Currency: cost.ID, Amount: cost.Num})
		}
		update, err := s.economy.UpdateCurrencies(ctx, accountID, userID, "remove", deltas, "shenbing:zhao")
		if err != nil {
			if errors.Is(err, wallet.ErrInsufficientFunds) || errors.Is(err, roledata.ErrInsufficientCurrency) {
				return nil, failf(1, "突破资源不足，突破失败")
			}
			if errors.Is(err, roledata.ErrNotFound) {
				return nil, failf(1, "角色存档不存在")
			}
			return nil, describeError(err)
		}
		version = update.CurrencyVersion
	}
	if version <= 0 {
		role, err := s.roles.Load(ctx, accountID, userID)
		if err != nil {
			return nil, describeError(err)
		}
		version = roleCurrencyVersion(role)
	}

	balances, err := s.currencyList(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	payload := map[string]any{
		"reitem_list":     costList(row.Reitem),
		"currency_list":   balances,
		"currencyVersion": version,
		"dataVer":         s.versions.Next(),
		"zhao_id":         zhaoID,
	}
	for currency, balance := range balances {
		payload[currency] = balance
	}
	if err := s.store.remember(ctx, accountID, userID, "zhao", key, payload, now); err != nil {
		return nil, err
	}
	s.log.Info("zhao breakthrough", "account", accountID, "user", userID,
		"break_id", breakID, "zhao", zhaoID)
	return payload, nil
}

// currencyList 读取四类突破货币的当前余额；客户端缺键会崩，所以始终给全。
func (s *Service) currencyList(ctx context.Context, accountID string, userID int64) (map[string]int64, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, describeError(err)
	}
	out := make(map[string]int64, upgradeCurrencyKeys)
	for _, currency := range upgradeCurrencies {
		out[currency] = role.Currency(currency)
	}
	return out, nil
}

func costList(costs []Cost) []map[string]any {
	out := make([]map[string]any, 0, len(costs))
	for _, cost := range costs {
		out = append(out, map[string]any{"id": cost.ID, "num": cost.Num})
	}
	return out
}

// roleWeapons 读取角色存档里的神兵列表，兼容数组与旧映射两种形状。
// legacyWeaponCuilian 从角色档旧神兵记录里读取 cuilianitems 基线。
// 兼容 {itemid: count} 对象与 [{id/ itemId, num/count}] 数组两种形状。
func legacyWeaponCuilian(role *roledata.Role, weaponID string) map[string]int64 {
	out := map[string]int64{}
	if role == nil {
		return out
	}
	for _, weapon := range roleWeapons(role) {
		if stringValue(weapon["id"]) != weaponID {
			continue
		}
		switch items := weapon["cuilianitems"].(type) {
		case map[string]any:
			for id, value := range items {
				if count, ok := asInt64(value); ok && count > 0 && strings.TrimSpace(id) != "" {
					out[strings.TrimSpace(id)] = count
				}
			}
		case []any:
			for _, entry := range items {
				object, ok := entry.(map[string]any)
				if !ok {
					continue
				}
				id := stringValue(object["id"])
				if id == "" {
					id = stringValue(object["itemId"])
				}
				count, ok := asInt64(object["num"])
				if !ok {
					count, ok = asInt64(object["count"])
				}
				if id != "" && ok && count > 0 {
					out[id] = count
				}
			}
		}
	}
	return out
}

func roleWeapons(role *roledata.Role) []map[string]any {
	raw, ok := role.Doc[shenBingItemsKey]
	if !ok || raw == nil {
		return []map[string]any{}
	}
	switch typed := raw.(type) {
	case []any:
		return weaponsFromList(typed)
	case []map[string]any:
		return typed
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Slice(keys, func(i, j int) bool {
			left, leftOK := asInt64(keys[i])
			right, rightOK := asInt64(keys[j])
			if leftOK && rightOK {
				return left < right
			}
			return keys[i] < keys[j]
		})
		out := make([]map[string]any, 0, len(keys))
		for _, key := range keys {
			if weapon, ok := typed[key].(map[string]any); ok {
				out = append(out, weapon)
			}
		}
		return out
	}
	return []map[string]any{}
}

func weaponsFromList(list []any) []map[string]any {
	out := make([]map[string]any, 0, len(list))
	for _, entry := range list {
		if weapon, ok := entry.(map[string]any); ok {
			out = append(out, weapon)
		}
	}
	return out
}

func setRoleWeapons(role *roledata.Role, items []map[string]any) {
	if items == nil {
		items = []map[string]any{}
	}
	list := make([]any, len(items))
	for index, item := range items {
		list[index] = item
	}
	role.Doc[shenBingItemsKey] = list
}

// findWeapon 按"去颜色前缀的名字 + 兵器类型"定位自己的神兵。
func findWeapon(items []map[string]any, name, weaponType string) int {
	plain := plainName(name)
	if plain == "" {
		return -1
	}
	for index, weapon := range items {
		if plainName(stringValue(weapon["name"])) == plain && stringValue(weapon["type"]) == weaponType {
			return index
		}
	}
	return -1
}

func plainName(name string) string {
	return strings.TrimSpace(colorTag.ReplaceAllString(strings.TrimSpace(name), ""))
}

// upgradeWeaponState 在 weapon 上写入内力/黄金升级累计值并重算描述。
func (s *Service) upgradeWeaponState(weapon map[string]any, weaponTypeName string, color, goldLevel, neiliLevel, neiliCast, goldCast int64) string {
	weapon["gold_level"] = goldLevel
	weapon["neili_level"] = neiliLevel
	weapon["neilicast"] = neiliCast
	weapon["goldcast"] = goldCast
	if color <= 0 {
		color = 1
	}
	if _, ok := weapon["colorid"]; !ok {
		weapon["colorid"] = color
	}
	weapon["type"] = weaponTypeName
	desc := s.content.describe(weapon)
	if desc == "" {
		desc = stringValue(weapon["typeDesc"])
	}
	if desc == "" {
		desc = "这是一把" + weaponTypeName
	}
	weapon["desc"] = desc
	return desc
}

// topLevelWeapon 返回旧版单神兵字段 role.shenBingweapon（ShenBingLayer 升级
// 界面读写的对象）。新存档可能只在 shenBingItems 中持有武器。
func topLevelWeapon(role *roledata.Role) map[string]any {
	weapon, _ := role.Doc["shenBingweapon"].(map[string]any)
	return weapon
}

// nextWeaponID 生成角色内唯一的神兵 id，沿用 Python 的可读前缀。
func nextWeaponID(userID int64, items []map[string]any) string {
	used := make(map[string]struct{}, len(items))
	maxSeq := int64(0)
	for _, weapon := range items {
		id := stringValue(weapon["id"])
		if id == "" {
			continue
		}
		used[id] = struct{}{}
		if seq, ok := suffixNumber(id); ok && seq > maxSeq {
			maxSeq = seq
		}
	}
	for {
		maxSeq++
		candidate := fmt.Sprintf("weapon_%d_%d", userID, maxSeq)
		if _, exists := used[candidate]; !exists {
			return candidate
		}
	}
}

func suffixNumber(id string) (int64, bool) {
	index := strings.LastIndexByte(id, '_')
	if index < 0 || index == len(id)-1 {
		return 0, false
	}
	value, err := strconv.ParseInt(id[index+1:], 10, 64)
	if err != nil {
		return 0, false
	}
	return value, true
}

func roleCurrencyVersion(role *roledata.Role) int64 {
	if version := role.Int("currencyVersion"); version > 0 {
		return version
	}
	return 1
}
