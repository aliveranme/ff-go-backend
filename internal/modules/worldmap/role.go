package worldmap

import (
	"encoding/json"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const (
	// homelandKey is owned by the homeland module; this package reads it to
	// render a user map and, on upgrade, applies the official room/furniture
	// shift inside the same object (never a copy).
	homelandKey = "_homeland"

	// homelandDocKey is Homeland.fq: the deed/plot currently owned by the role.
	homelandDocKey = "Homeland"
)

// homelandView is the read view of `_homeland`. doc is the live raw object, so
// upgrade can apply the official room/furniture shifts without re-encoding
// fields owned by the homeland module.
type homelandView struct {
	doc       map[string]any
	ver       int64
	homes     map[string]*homeView
	bids      map[string]*bidView
	owned     []string
	employees []map[string]any
	onLand    *onLandView
}

type homeView struct {
	furniture    []furnitureView
	rooms        map[string]*roomView
	asks         map[string]*askView
	isChangeName string
	mapExtra     map[string]any
}

type furnitureView struct {
	FID     string         `json:"fid"`
	JJID    string         `json:"jjId"`
	FjID    string         `json:"fjId"`
	IType   int64          `json:"itype"`
	Extra   map[string]any `json:"extra"`
	Paid    bool           `json:"paid"`
	Builtin bool           `json:"builtin"`
}

type roomView struct {
	RoomType  string            `json:"roomType"`
	RoomName  string            `json:"roomname"`
	Desc      string            `json:"desc"`
	DSC       string            `json:"dsc"`
	IsDeleted string            `json:"isdeleted"`
	Attrs     map[string]any    `json:"attrs"`
	Link      map[string]string `json:"link"`
}

type askView struct {
	DPID     string `json:"dpId"`
	Number   int64  `json:"number"`
	State    int64  `json:"state"`
	FromID   string `json:"from_id"`
	Deadline int64  `json:"deadline"`
}

type bidView struct {
	DPID      string `json:"dpId"`
	UID       string `json:"uid"`
	Claimed   bool   `json:"claimed"`
	ClaimTime int64  `json:"claim_time"`
}

type onLandView struct {
	DPID     string `json:"dpId"`
	Location string `json:"location"`
	MovedAt  int64  `json:"moved_at"`
	Mid      string `json:"mid"`
}

type homelandFile struct {
	Ver       int64                `json:"ver"`
	Homes     map[string]*homeFile `json:"homes"`
	Bids      map[string]*bidView  `json:"bids"`
	Owned     []string             `json:"owned"`
	Employees []map[string]any     `json:"employees"`
	OnLand    *onLandView          `json:"on_land"`
}

type homeFile struct {
	Furniture    []furnitureView      `json:"furniture"`
	Rooms        map[string]*roomView `json:"rooms"`
	Asks         map[string]*askView  `json:"asks"`
	IsChangeName string               `json:"is_change_name"`
	MapExtra     map[string]any       `json:"map_extra"`
}

// loadHomeland decodes the homeland state. A missing field is an empty view; a
// corrupt field is reported instead of being silently overwritten.
func loadHomeland(role *roledata.Role) (*homelandView, error) {
	view := &homelandView{
		doc:   map[string]any{},
		homes: map[string]*homeView{},
		bids:  map[string]*bidView{},
	}
	raw, ok := role.Doc[homelandKey].(map[string]any)
	if ok && raw != nil {
		view.doc = raw
	}
	if len(view.doc) == 0 {
		return view, nil
	}
	encoded, err := json.Marshal(view.doc)
	if err != nil {
		return nil, err
	}
	var file homelandFile
	if err := json.Unmarshal(encoded, &file); err != nil {
		return nil, err
	}
	view.ver = file.Ver
	view.bids = file.Bids
	view.owned = file.Owned
	view.employees = file.Employees
	view.onLand = file.OnLand
	for mid, home := range file.Homes {
		if home == nil {
			continue
		}
		view.homes[mid] = &homeView{
			furniture:    home.Furniture,
			rooms:        home.Rooms,
			asks:         home.Asks,
			isChangeName: home.IsChangeName,
			mapExtra:     home.MapExtra,
		}
	}
	if view.bids == nil {
		view.bids = map[string]*bidView{}
	}
	return view, nil
}

// attach makes the live document visible to roledata.Save when the role had no
// `_homeland` key before this request.
func (h *homelandView) attach(role *roledata.Role) {
	role.Doc[homelandKey] = h.doc
}

func (h *homelandView) home(mid string) *homeView {
	if h.homes == nil {
		return nil
	}
	return h.homes[mid]
}

// homeRaw returns (and creates) the raw home object so a mutation keeps every
// key this package does not decode.
func (h *homelandView) homeRaw(mid string) map[string]any {
	homes, _ := h.doc["homes"].(map[string]any)
	if homes == nil {
		homes = map[string]any{}
		h.doc["homes"] = homes
	}
	raw, _ := homes[mid].(map[string]any)
	if raw == nil {
		raw = map[string]any{}
		homes[mid] = raw
	}
	return raw
}

// bumpVer advances `_homeland.ver`, the integer version homeland mutations
// echo to the client.
func (h *homelandView) bumpVer() int64 {
	ver := h.ver + 1
	if ver <= 0 {
		ver = 1
	}
	h.ver = ver
	h.doc["ver"] = json.Number(strconv.FormatInt(ver, 10))
	return ver
}

// fq returns the live Homeland.fq object, creating it only when create is
// true.
func roleFQ(role *roledata.Role, create bool) map[string]any {
	doc, _ := role.Doc[homelandDocKey].(map[string]any)
	if doc == nil {
		if !create {
			return nil
		}
		doc = map[string]any{}
		role.Doc[homelandDocKey] = doc
	}
	fq, _ := doc["fq"].(map[string]any)
	if fq == nil {
		if !create {
			return nil
		}
		fq = map[string]any{}
		doc["fq"] = fq
	}
	return fq
}

func fqString(fq map[string]any, key string) string {
	if fq == nil {
		return ""
	}
	return stringValue(fq[key])
}

func fqInt(fq map[string]any, key string) int64 {
	if fq == nil {
		return 0
	}
	value, _ := intValue(fq[key])
	return value
}

// stringValue renders scalar values the way the role document stores them.
func stringValue(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case json.Number:
		return v.String()
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case bool:
		if v {
			return "1"
		}
		return "0"
	default:
		return ""
	}
}

// intValue converts numbers and numeric strings without losing precision.
func intValue(value any) (int64, bool) {
	switch v := value.(type) {
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n, true
		}
		f, err := v.Float64()
		if err != nil || f != float64(int64(f)) {
			return 0, false
		}
		return int64(f), true
	case string:
		text := strings.TrimSpace(v)
		if text == "" {
			return 0, false
		}
		if n, err := strconv.ParseInt(text, 10, 64); err == nil {
			return n, true
		}
		f, err := strconv.ParseFloat(text, 64)
		if err != nil || f != float64(int64(f)) {
			return 0, false
		}
		return int64(f), true
	case float64:
		if v != float64(int64(v)) {
			return 0, false
		}
		return int64(v), true
	case int:
		return int64(v), true
	case int64:
		return v, true
	default:
		return 0, false
	}
}

// empString reads a string field from an employee object.
func empString(emp map[string]any, keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(stringValue(emp[key])); value != "" {
			return value
		}
	}
	return ""
}

func empInt(emp map[string]any, key string) int64 {
	value, _ := intValue(emp[key])
	return value
}

func empObject(emp map[string]any, key string) map[string]any {
	if value, ok := emp[key].(map[string]any); ok {
		return value
	}
	return map[string]any{}
}
