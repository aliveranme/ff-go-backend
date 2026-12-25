package homeland

import (
	"cmp"
	"context"
	json "encoding/json/v2"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

type landRole struct {
	accountID string
	userID    int64
}

type publicOwner struct {
	role     landRole
	name     string
	bound    bool
	acquired int64
}

type auctionKey struct {
	dpID    string
	started int64
}

type closedAuction struct {
	DPID      string `json:"dpId"`
	Started   int64  `json:"started"`
	HighPrice int64  `json:"high_price"`
	HighName  string `json:"high_name"`
	Deadline  int64  `json:"deadline"`
}

type landAuction struct {
	leader   landRole
	highBid  closedAuction
	isClosed bool
}

func (a landAuction) reserves(now int64) bool {
	return a.highBid.Deadline > 0 && !a.isClosed && now < a.highBid.Deadline+claimWindow
}

type landMarket struct {
	now      int64
	owners   map[string]publicOwner
	auctions map[auctionKey]landAuction
	latest   map[string]auctionKey
}

// withLand serializes the local market's decisions through the role save.
// A bid or deed and its yinpiao change are persisted together by roledata.
func (s *Service) withLand(ctx context.Context, accountID string, userID int64,
	fn func(*roledata.Role, *state, *landMarket, landRole) error,
) error {
	s.landMu.Lock()
	defer s.landMu.Unlock()

	who := landRole{accountID: accountID, userID: userID}
	return s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		market, err := s.readLandMarket(ctx, who, role, st)
		if err != nil {
			return err
		}
		return fn(role, st, market, who)
	})
}

// withLandTx is withLand inside one SQLite transaction so callbacks can move
// wallet ledger rows atomically with the role save (e.g. land tax).
func (s *Service) withLandTx(ctx context.Context, accountID string, userID int64,
	fn func(*roledata.Transaction, *roledata.Role, *state, *landMarket, landRole) error,
) error {
	s.landMu.Lock()
	defer s.landMu.Unlock()

	who := landRole{accountID: accountID, userID: userID}
	return s.updateTx(ctx, accountID, userID, func(tx *roledata.Transaction, role *roledata.Role, st *state) error {
		market, err := s.readLandMarket(ctx, who, role, st)
		if err != nil {
			return err
		}
		return fn(tx, role, st, market, who)
	})
}

func (s *Service) viewLand(ctx context.Context, accountID string, userID int64,
	fn func(*roledata.Role, *state, *landMarket, landRole),
) error {
	s.landMu.Lock()
	defer s.landMu.Unlock()

	role, err := s.readRole(ctx, accountID, userID)
	if err != nil {
		return err
	}
	st, err := loadState(role)
	if err != nil {
		return err
	}
	who := landRole{accountID: accountID, userID: userID}
	market, err := s.readLandMarket(ctx, who, role, st)
	if err != nil {
		return err
	}
	fn(role, st, market, who)
	return nil
}

func (s *Service) readLandMarket(ctx context.Context, who landRole, role *roledata.Role, st *state) (*landMarket, error) {
	market := &landMarket{
		now:      s.nowUnix(),
		owners:   map[string]publicOwner{},
		auctions: map[auctionKey]landAuction{},
		latest:   map[string]auctionKey{},
	}
	market.addRole(who, role.String("name"), roleLandID(role, st), st)
	if s.landDB == nil {
		return market, nil
	}

	// Select only the persisted land facts, from either supported save shape.
	rows, err := s.landDB.QueryContext(ctx, `
		WITH documents AS (
			SELECT account_id, userid,
				CASE json_type(CAST(document AS TEXT))
					WHEN 'array' THEN json_extract(CAST(document AS TEXT), '$[0]')
					ELSE CAST(document AS TEXT)
				END AS role
			FROM role_saves
			WHERE (account_id != ? OR userid != ?) AND json_valid(CAST(document AS TEXT))
		)
		SELECT account_id, userid, COALESCE(json_extract(role, '$.name'), ''),
			COALESCE(json_extract(role, '$.Homeland.fq.dpId'), ''),
			json_object(
				'owned', json_extract(role, '$._homeland.owned'),
				'on_land', json_extract(role, '$._homeland.on_land'),
				'bids', json_extract(role, '$._homeland.bids'),
				'closed_auctions', json_extract(role, '$._homeland.closed_auctions')
			)
		FROM documents
		WHERE json_extract(role, '$._homeland.owned[0]') IS NOT NULL
			OR json_extract(role, '$._homeland.on_land.dpId') IS NOT NULL
			OR json_extract(role, '$.Homeland.fq.dpId') != ''
			OR json_extract(role, '$._homeland.bids') NOT IN ('{}', 'null')
			OR json_extract(role, '$._homeland.closed_auctions') NOT IN ('{}', 'null')`,
		who.accountID, who.userID)
	if err != nil {
		return nil, fmt.Errorf("homeland: querying local land market: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var other landRole
		var name, boundPlot string
		var raw []byte
		if err := rows.Scan(&other.accountID, &other.userID, &name, &boundPlot, &raw); err != nil {
			return nil, fmt.Errorf("homeland: reading local land market: %w", err)
		}
		var otherState state
		if err := json.Unmarshal(raw, &otherState); err != nil {
			return nil, fmt.Errorf("homeland: decoding saved land state: %w", err)
		}
		otherState.rebindBidOwner(other.userID)
		market.addRole(other, name, boundPlot, &otherState)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("homeland: reading local land market: %w", err)
	}
	return market, nil
}

// A portable save can receive a new local userid. The containing role is
// already the owner of these bid records, so only the storage key must follow it.
func (s *state) rebindBidOwner(userID int64) {
	uid := strconv.FormatInt(userID, 10)
	for _, oldKey := range slices.Sorted(maps.Keys(s.Bids)) {
		entry := s.Bids[oldKey]
		if entry == nil || entry.UID == "" || oldKey != entry.UID+"|"+entry.DPID {
			continue
		}
		key := bidKey(userID, entry.DPID)
		if key == oldKey {
			continue
		}
		if s.Bids[key] == nil {
			if entry.TopUID == entry.UID {
				entry.TopUID = uid
			}
			entry.UID = uid
			s.Bids[key] = entry
		}
		delete(s.Bids, oldKey)
	}
}

func (m *landMarket) addRole(who landRole, name, boundPlot string, st *state) {
	name = defaultString(name, "侠客")
	candidate := publicOwner{role: who, name: name}
	for _, dpID := range st.Owned {
		candidate.acquired = st.claimTime(who.userID, dpID)
		m.addOwner(dpID, candidate)
	}
	candidate.bound = true
	if st.OnLand != nil && st.OnLand.DPID != "" {
		boundPlot = st.OnLand.DPID
	}
	candidate.acquired = st.claimTime(who.userID, boundPlot)
	m.addOwner(boundPlot, candidate)

	for key, entry := range st.Bids {
		if entry == nil || entry.DPID == "" || entry.Claimed || entry.ReturnPoint > 0 {
			continue
		}
		if key != bidKey(who.userID, entry.DPID) || (entry.BidState != 1 && entry.BidState != 2) {
			continue
		}
		m.addBid(who, entry)
	}
	for _, closed := range st.ClosedAuctions {
		key := auctionKey{dpID: closed.DPID, started: closed.Started}
		m.auctions[key] = landAuction{highBid: closed, isClosed: true}
		m.noteAuction(key)
	}
}

func (s *state) claimTime(userID int64, dpID string) int64 {
	if entry := s.Bids[bidKey(userID, dpID)]; entry != nil && entry.Claimed {
		return entry.ClaimTime
	}
	return 0
}

func (m *landMarket) addOwner(dpID string, candidate publicOwner) {
	if dpID == "" {
		return
	}
	owner, exists := m.owners[dpID]
	if exists && !ownerBefore(candidate, owner) {
		return
	}
	m.owners[dpID] = candidate
}

// Older saves can already contain duplicate deeds. Prefer a bound house,
// then the earliest known acquisition, then the persisted role identity.
func ownerBefore(a, b publicOwner) bool {
	if a.bound != b.bound {
		return a.bound
	}
	if a.acquired != b.acquired {
		return cmp.Or(a.acquired, math.MaxInt64) < cmp.Or(b.acquired, math.MaxInt64)
	}
	return compareLandRoles(a.role, b.role) < 0
}

func compareLandRoles(a, b landRole) int {
	return cmp.Or(cmp.Compare(a.userID, b.userID), cmp.Compare(a.accountID, b.accountID))
}

func (m *landMarket) noteAuction(key auctionKey) {
	if latest, ok := m.latest[key.dpID]; !ok || latest.started < key.started {
		m.latest[key.dpID] = key
	}
}

func (m *landMarket) addBid(who landRole, entry *bid) {
	key := auctionKey{dpID: entry.DPID, started: entry.AuctionStart}
	auction := m.auctions[key]
	if auction.isClosed {
		return
	}
	price := defaultInt64(entry.Price, entry.HighPrice)
	winsTie := cmp.Or(cmp.Compare(entry.Deadline, auction.highBid.Deadline), compareLandRoles(who, auction.leader)) < 0
	if price > auction.highBid.HighPrice || (price == auction.highBid.HighPrice && winsTie) {
		auction.leader = who
		auction.highBid = closedAuction{
			DPID: key.dpID, Started: key.started, HighPrice: price, HighName: entry.HighName, Deadline: entry.Deadline,
		}
	}
	m.auctions[key] = auction
	m.noteAuction(key)
}

func (m *landMarket) closeAuction(st *state, entry *bid) {
	key := auctionKey{dpID: entry.DPID, started: entry.AuctionStart}
	auction := m.auctions[key]
	if auction.isClosed || auction.highBid.Deadline == 0 {
		return
	}
	st.ClosedAuctions[key.dpID+"|"+strconv.FormatInt(key.started, 10)] = auction.highBid
}

func (m *landMarket) available(dpID string) bool {
	_, owned := m.owners[dpID]
	return !owned && !m.auctions[m.latest[dpID]].reserves(m.now)
}

func (m *landMarket) bidResult(who landRole, entry *bid) *bid {
	if entry == nil || entry.Claimed || entry.BidState == 3 {
		return entry
	}
	auction := m.auctions[auctionKey{dpID: entry.DPID, started: entry.AuctionStart}]
	high := auction.highBid
	if high.Deadline == 0 {
		return entry
	}
	current := *entry
	current.HighPrice, current.HighName, current.Deadline = high.HighPrice, high.HighName, high.Deadline
	current.TopUID = strconv.FormatInt(auction.leader.userID, 10)
	current.SurplusTime = high.Deadline
	current.DSC = "竞价人为：" + high.HighName
	current.BidState = 1
	_, owned := m.owners[entry.DPID]
	if !owned && !auction.isClosed && m.now < high.Deadline {
		return &current
	}
	current.SurplusTime = high.Deadline + claimWindow
	if !owned && auction.reserves(m.now) && auction.leader == who {
		current.BidState = 2
		current.DSC = "您已竞拍该土地成功，可领取对应地契。"
		return &current
	}
	current.BidState = 3
	current.ReturnPoint = entry.Price
	current.DSC = "现将您竞价花费的 " + strconv.FormatInt(current.ReturnPoint, 10) + " 银票返还。"
	return &current
}
