package homeland

import (
	"embed"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// The tables below are generated from the client's own Lua resources
// (familylist.lua, familyspecial.lua, familytype.lua, mapRoom/fb206..fb209.lua,
// mapItemAttr/Items.lua, Helper.lua, PuRenModel.lua). Nothing is invented
// here: ids, prices, room limits and candidate templates are the client's.
//
//go:embed assets/home.json assets/land.json assets/houses.json assets/person.json
var assetsFS embed.FS

// Furniture is one row of familylist["家具"].
type Furniture struct {
	ID          string `json:"jjId"`
	Name        string `json:"name"`
	DSC         string `json:"dsc"`
	IType       int64  `json:"itype"`
	Grade       int64  `json:"grade"`
	Price       int64  `json:"price"`
	Shouqi      int64  `json:"shouqi"`
	TakeLimit   string `json:"takelimit"`
	UseDSC      string `json:"usedsc"`
	UseName     string `json:"useName"`
	ShouqiText  string `json:"shouqitext"`
	FangzhiText string `json:"fangzhitext"`
	Special     string `json:"special"`
	UsePossible int64  `json:"usepossible"`
}

// Room is one 普通房间 or 特殊房屋 row.
type Room struct {
	RoomID         string     `json:"roomid"`
	Name           string     `json:"name"`
	RoomName       string     `json:"roomname"`
	Desc           string     `json:"desc"`
	RoomDSC        string     `json:"roomdsc"`
	FurnitureLimit int64      `json:"furniturelimit"`
	UpgradeCost    int64      `json:"upgradecost"`
	Upgrade1       int64      `json:"upgrade1"`
	Upgrade2       int64      `json:"upgrade2"`
	FLimit         flexString `json:"flimit"`
	NeizhiItem     string     `json:"neizhiitem"`
	RoomType       string     `json:"roomtype"`
	Admit          int64      `json:"admit"`
}

// DisplayName is the label used by roomType matching (roomname or name).
func (r Room) DisplayName() string {
	if strings.TrimSpace(r.RoomName) != "" {
		return strings.TrimSpace(r.RoomName)
	}
	return strings.TrimSpace(r.Name)
}

// Kind is the 建造上限 label of the room ("卧室", "练功房"…).
func (r Room) Kind() string {
	if strings.TrimSpace(r.RoomType) != "" {
		return strings.TrimSpace(r.RoomType)
	}
	return r.DisplayName()
}

// flexString accepts either a JSON string or a JSON number. familylist has a
// few numeric flimit values ("6") that the client compares as strings.
type flexString string

func (f *flexString) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*f = ""
		return nil
	}
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		*f = flexString(text)
		return nil
	}
	var number json.Number
	if err := json.Unmarshal(data, &number); err == nil {
		*f = flexString(number.String())
		return nil
	}
	return nil
}

func (f flexString) String() string { return string(f) }

// Door is one 大门信息 row.
type Door struct {
	ID      string `json:"doorid"`
	Name    string `json:"doorname"`
	Cost    int64  `json:"doorcost"`
	DSC     string `json:"doordsc"`
	RoomDSC string `json:"doorroomdsc"`
}

// Couplet is one 对联 row.
type Couplet struct {
	ID      string `json:"id"`
	DSC     string `json:"dsc"`
	Cost    int64  `json:"cost"`
	DoorDSC string `json:"doordsc"`
	RoomDSC string `json:"roomdsc"`
}

// Land is one 房屋地皮 row.
type Land struct {
	DPID       string `json:"dpId"`
	Name       string `json:"name"`
	Place      string `json:"place"`
	StartPrice int64  `json:"startprice"`
	Cost       int64  `json:"cost"`
	Color      string `json:"color"`
	DSC        string `json:"dsc"`
	RoomDSC    string `json:"roomdsc"`
	DirMark    int64  `json:"dirMark"`
	FBID       string `json:"fbId"`
	DPRoomID   string `json:"dpRoomId"`
}

// Deed is one 房契模板 row.
type Deed struct {
	FQID       string `json:"fqId"`
	Name       string `json:"name"`
	HxID       string `json:"hxId"`
	RoomNum    int64  `json:"roomnum"`
	Cost       int64  `json:"cost"`
	Level      int64  `json:"level"`
	LevelCost  int64  `json:"levelcost"`
	LevelID    string `json:"levelid"`
	LevelLoyal int64  `json:"levelloyal"`
	LevelUp    int64  `json:"levelup"`
	RoomID     string `json:"roomid"`
	RoomList   string `json:"roomlist"`
	TypeDSC    string `json:"typedsc"`
	// RandomWeight is 房契模板.randomweight: the 房契商店 sampling weight.
	RandomWeight int64 `json:"randomweight"`
}

// VillageRoom is one flag1 room of mapRoom/fb206..fb209.lua.
type VillageRoom struct {
	RoomID   string `json:"roomId"`
	LocSort  int64  `json:"loc_sort"`
	Name     string `json:"name"`
	FBName   string `json:"fbname"`
	DPRoomID string `json:"dpRoomId"`
	DSC      string `json:"dsc"`
}

// HouseRoom is one room of a house layout.
type HouseRoom struct {
	FjID     string            `json:"fjId"`
	Name     string            `json:"name"`
	RoomType string            `json:"roomType"`
	Links    map[string]string `json:"-"`
}

// HouseLayout is the exact room set the client receives for one fqId.
type HouseLayout struct {
	HxID  string      `json:"hxId"`
	Rooms []HouseRoom `json:"rooms"`
}

// Job is one 人物类型 row.
type Job struct {
	PeopleType  string `json:"peopletYpe"`
	Sexs        string `json:"sexs"`
	Ages        string `json:"ages"`
	Looks       string `json:"looks"`
	RandLife    string `json:"randlife"`
	SpecialRand string `json:"specialrand"`
	RoomType    string `json:"roomtyPe"`
	HireValue   int64  `json:"hirevlaue"`
}

// Moban is one 人物模板设计 row with its skill1..20 pairs collapsed.
type Moban struct {
	ID      string
	LoyalLv int64
	Lv      int64
	Menpai  string
	Skills  map[string]int64
}

// UnmarshalJSON picks the fields the recruiter needs and folds
// skill1..skill20 + skillLv1..skillLv20 into Skills.
func (m *Moban) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	m.ID = stringField(raw, "mobanid")
	m.LoyalLv = intField(raw, "loyallv")
	m.Lv = intField(raw, "lv")
	m.Menpai = stringField(raw, "menpai")
	m.Skills = map[string]int64{}
	for i := 1; i <= 20; i++ {
		name := stringField(raw, fmt.Sprintf("skill%d", i))
		if name == "" {
			continue
		}
		level := intField(raw, fmt.Sprintf("skillLv%d", i))
		if level <= 0 {
			level = 1
		}
		m.Skills[name] = level
	}
	return nil
}

// Trait is one familyspecial["trait"] row.
type Trait struct {
	ID             string  `json:"id"`
	Characteristic float64 `json:"CharacteristicNeed"`
	Value          float64 `json:"attributeValue"`
	Type           int64   `json:"type"`
}

// Life is one familyspecial["Life"] row.
type Life struct {
	ID string `json:"id"`
}

// Character is one familyspecial["character"] row.
type Character struct {
	ID              string  `json:"id"`
	Name            string  `json:"character"`
	DailyUp         float64 `json:"Dailyup"`
	GossipLimit     float64 `json:"Gossiplimit"`
	GossipValue     float64 `json:"Gossipvalue"`
	GossipZhongCeng float64 `json:"Gossipzhongcheng"`
	Leave           float64 `json:"leave"`
	RewardTimes     float64 `json:"rewardtimes"`
	RewardZhongCeng float64 `json:"rewardzhongcheng"`
}

// Career is one familyspecial["career"] row.
type Career struct {
	ID           string  `json:"charactertype"`
	DailyUp      float64 `json:"Dailyup1"`
	GossipLimit  float64 `json:"Gossiplimit1"`
	Leave        float64 `json:"leave1"`
	RewardTimes  float64 `json:"rewardtimes1"`
	RewardZhong  float64 `json:"rewardzhongcheng1"`
	NaoshiFactor float64 `json:"naoshi1"`
}

// MenkeDemand is one 高级门客招募需求 row.
type MenkeDemand struct {
	MobanID      string     `json:"mobanid"`
	ZhengShen    flexString `json:"ZhengshenDemand"`
	LevelDemand  int64      `json:"LevelDemand"`
	GongfuDemand int64      `json:"GongfuDemand"`
	MoneyDemand  int64      `json:"MoneyDemand"`
	ExplainText1 string     `json:"ExplainText1"`
	ExplainText2 string     `json:"ExplainText2"`
	ExplainText3 string     `json:"ExplainText3"`
	ExplainText4 string     `json:"ExplainText4"`
}

// Names is the client's own name-character tables.
type Names struct {
	Surnames           []string `json:"surnames"`
	Male               []string `json:"male"`
	Female             []string `json:"female"`
	PurenMaleSurnames  []string `json:"purenMaleSurnames"`
	PurenMaleNames     []string `json:"purenMaleNames"`
	PurenFemaleSurname []string `json:"purenFemaleSurnames"`
	PurenFemaleNames   []string `json:"purenFemaleNames"`
}

// Content is the immutable client-table snapshot.
type Content struct {
	itypes    map[int64]string
	furniture map[string]Furniture
	rooms     map[string]Room
	doors     map[string]Door
	couplets  map[string]Couplet

	lands    map[string]Land
	deeds    map[string]Deed
	villages map[string][]VillageRoom

	houses map[string]HouseLayout

	jobs         map[string]Job
	mobans       map[string]Moban
	traits       map[string]Trait
	lives        map[string]Life
	characters   map[string]Character
	careers      map[string]Career
	names        Names
	menkeDemands map[string]MenkeDemand
	itemTypes    map[string]string
	jobNames     map[string]string
	characterCN  map[string]string
}

type homeFile struct {
	ITypes    map[string]string `json:"itypes"`
	Furniture []Furniture       `json:"furniture"`
	Rooms     []Room            `json:"rooms"`
	Doors     []Door            `json:"doors"`
	Couplets  []Couplet         `json:"couplets"`
}

type landFile struct {
	Lands    []Land                   `json:"lands"`
	Deeds    []Deed                   `json:"deeds"`
	Villages map[string][]VillageRoom `json:"villages"`
}

type personFile struct {
	Jobs         []Job             `json:"jobs"`
	Mobans       []Moban           `json:"mobans"`
	Traits       []Trait           `json:"traits"`
	Lives        []Life            `json:"lives"`
	Characters   []Character       `json:"characters"`
	Careers      []Career          `json:"careers"`
	Names        Names             `json:"names"`
	MenkeDemands []MenkeDemand     `json:"menkeDemands"`
	ItemTypes    map[string]string `json:"itemTypes"`
	JobNames     map[string]string `json:"jobNames"`
	CharacterCN  map[string]string `json:"characterNames"`
}

// loadContent decodes the embedded tables.
func loadContent() (*Content, error) {
	decode := func(name string, dst any) error {
		raw, err := assetsFS.ReadFile("assets/" + name)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(raw, dst); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		return nil
	}

	var home homeFile
	if err := decode("home.json", &home); err != nil {
		return nil, err
	}
	var land landFile
	if err := decode("land.json", &land); err != nil {
		return nil, err
	}
	var houses map[string]HouseLayout
	if err := decode("houses.json", &houses); err != nil {
		return nil, err
	}
	var person personFile
	if err := decode("person.json", &person); err != nil {
		return nil, err
	}

	content := &Content{
		itypes:       make(map[int64]string, len(home.ITypes)),
		furniture:    make(map[string]Furniture, len(home.Furniture)),
		rooms:        make(map[string]Room, len(home.Rooms)),
		doors:        make(map[string]Door, len(home.Doors)),
		couplets:     make(map[string]Couplet, len(home.Couplets)),
		lands:        make(map[string]Land, len(land.Lands)),
		deeds:        make(map[string]Deed, len(land.Deeds)),
		villages:     land.Villages,
		houses:       make(map[string]HouseLayout, len(houses)),
		jobs:         make(map[string]Job, len(person.Jobs)),
		mobans:       make(map[string]Moban, len(person.Mobans)),
		traits:       make(map[string]Trait, len(person.Traits)),
		lives:        make(map[string]Life, len(person.Lives)),
		characters:   make(map[string]Character, len(person.Characters)),
		careers:      make(map[string]Career, len(person.Careers)),
		names:        person.Names,
		menkeDemands: make(map[string]MenkeDemand, len(person.MenkeDemands)),
		itemTypes:    person.ItemTypes,
		jobNames:     person.JobNames,
		characterCN:  person.CharacterCN,
	}
	for key, label := range home.ITypes {
		if n, err := strconv.ParseInt(key, 10, 64); err == nil {
			content.itypes[n] = label
		}
	}
	for _, row := range home.Furniture {
		content.furniture[row.ID] = row
	}
	for _, row := range home.Rooms {
		content.rooms[row.RoomID] = row
	}
	for _, row := range home.Doors {
		content.doors[row.ID] = row
	}
	for _, row := range home.Couplets {
		content.couplets[row.ID] = row
	}
	for _, row := range land.Lands {
		content.lands[row.DPID] = row
	}
	for _, row := range land.Deeds {
		content.deeds[row.FQID] = row
	}
	for id, layout := range houses {
		content.houses[id] = layout
	}
	if err := decodeHouseLinks(content.houses); err != nil {
		return nil, err
	}
	for _, row := range person.Jobs {
		content.jobs[row.PeopleType] = row
	}
	for _, row := range person.Mobans {
		content.mobans[row.ID] = row
	}
	for _, row := range person.Traits {
		content.traits[row.ID] = row
	}
	for _, row := range person.Lives {
		content.lives[row.ID] = row
	}
	for _, row := range person.Characters {
		content.characters[row.ID] = row
	}
	for _, row := range person.Careers {
		content.careers[row.ID] = row
	}
	for _, row := range person.MenkeDemands {
		content.menkeDemands[row.MobanID] = row
	}
	return content, nil
}

// decodeHouseLinks fills HouseRoom.Links from the embedded houses file. It is
// called by loadContent after the first pass; keeping it separate avoids a
// custom unmarshaller for the whole layout.
func decodeHouseLinks(houses map[string]HouseLayout) error {
	raw, err := assetsFS.ReadFile("assets/houses.json")
	if err != nil {
		return err
	}
	var decoded map[string]struct {
		HxID  string `json:"hxId"`
		Rooms []struct {
			FjID      string `json:"fjId"`
			Name      string `json:"name"`
			RoomType  string `json:"roomType"`
			Up        string `json:"up"`
			Down      string `json:"down"`
			Left      string `json:"left"`
			Right     string `json:"right"`
			LeftUp    string `json:"leftUp"`
			RightUp   string `json:"rightUp"`
			LeftDown  string `json:"leftDown"`
			RightDown string `json:"rightDown"`
			Center    string `json:"center"`
		} `json:"rooms"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return err
	}
	for id, layout := range decoded {
		out := HouseLayout{HxID: layout.HxID}
		for _, r := range layout.Rooms {
			room := HouseRoom{FjID: r.FjID, Name: r.Name, RoomType: r.RoomType, Links: map[string]string{}}
			for key, value := range map[string]string{
				"up": r.Up, "down": r.Down, "left": r.Left, "right": r.Right,
				"leftUp": r.LeftUp, "rightUp": r.RightUp, "leftDown": r.LeftDown,
				"rightDown": r.RightDown, "center": r.Center,
			} {
				if value != "" {
					room.Links[key] = value
				}
			}
			out.Rooms = append(out.Rooms, room)
		}
		houses[id] = out
	}
	return nil
}

func (c *Content) ITypeName(itype int64) string {
	if name := c.itypes[itype]; name != "" {
		return name
	}
	return "普通家具"
}

func (c *Content) FurnitureByID(id string) (Furniture, bool) {
	row, ok := c.furniture[id]
	return row, ok
}

func (c *Content) RoomByID(id string) (Room, bool) {
	row, ok := c.rooms[id]
	return row, ok
}

func (c *Content) DoorByID(id string) (Door, bool) {
	row, ok := c.doors[id]
	return row, ok
}

func (c *Content) CoupletByID(id string) (Couplet, bool) {
	row, ok := c.couplets[id]
	return row, ok
}

func (c *Content) LandByID(id string) (Land, bool) {
	row, ok := c.lands[id]
	return row, ok
}

func (c *Content) DeedByID(id string) (Deed, bool) {
	row, ok := c.deeds[id]
	return row, ok
}

func (c *Content) House(id string) (HouseLayout, bool) {
	row, ok := c.houses[id]
	return row, ok
}

func (c *Content) VillageRooms(mapID string) []VillageRoom {
	return c.villages[mapID]
}

func (c *Content) Job(id string) (Job, bool) {
	row, ok := c.jobs[id]
	return row, ok
}

func (c *Content) Moban(id string) (Moban, bool) {
	row, ok := c.mobans[id]
	return row, ok
}

func (c *Content) Trait(id string) (Trait, bool) {
	row, ok := c.traits[id]
	return row, ok
}

func (c *Content) Life(id string) (Life, bool) {
	row, ok := c.lives[id]
	return row, ok
}

func (c *Content) Character(id string) (Character, bool) {
	row, ok := c.characters[id]
	return row, ok
}

func (c *Content) Career(id string) (Career, bool) {
	row, ok := c.careers[id]
	return row, ok
}

func (c *Content) MenkeDemand(mobanID string) (MenkeDemand, bool) {
	row, ok := c.menkeDemands[mobanID]
	return row, ok
}

func (c *Content) ItemType(id string) string { return c.itemTypes[id] }

func (c *Content) JobName(id string) string {
	if name := c.jobNames[id]; name != "" {
		return name
	}
	return id
}

func (c *Content) Names() Names { return c.names }

func (c *Content) IsMansionSpecial(roomType string) bool {
	switch roomType {
	case "tsfangjian020", "tsfangjian021", "tsfangjian023", "tsfangjian024",
		"tsfangjian025", "tsfangjian026", "tsfangjian027":
		return true
	}
	return false
}

func stringField(raw map[string]json.RawMessage, key string) string {
	value, ok := raw[key]
	if !ok {
		return ""
	}
	var text string
	if err := json.Unmarshal(value, &text); err != nil {
		return ""
	}
	return text
}

func intField(raw map[string]json.RawMessage, key string) int64 {
	value, ok := raw[key]
	if !ok {
		return 0
	}
	var number float64
	if err := json.Unmarshal(value, &number); err != nil {
		return 0
	}
	return int64(number)
}
