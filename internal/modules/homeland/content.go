package homeland

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"

	modules "aliveranme.io/ff-go-backend/internal/modules"
	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

// The tables below are generated from the client's own Lua resources
// (familylist.lua, familyspecial.lua, familytype.lua, mapRoom/fb206..fb209.lua,
// mapItemAttr/Items.lua, Helper.lua, PuRenModel.lua). Nothing is invented
// here: ids, prices, room limits and candidate templates are the client's.
var assetsFS = modules.ModuleFS("homeland")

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
func (r HouseRoom) Link(name string) string {
	if r.Links == nil {
		return ""
	}
	return r.Links[name]
}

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

func readAsset(name string) ([]byte, error) {
	return assetsFS.ReadFile("assets/" + name)
}

// loadContent decodes the embedded tables.
func loadContent() (*Content, error) {
	homeRaw, err := readAsset("home.json")
	if err != nil {
		return nil, err
	}
	home, err := contentmeta.DecodeTableHomelandHome(homeRaw)
	if err != nil {
		return nil, fmt.Errorf("home.json: %w", err)
	}
	landRaw, err := readAsset("land.json")
	if err != nil {
		return nil, err
	}
	land, err := contentmeta.DecodeTableHomelandLand(landRaw)
	if err != nil {
		return nil, fmt.Errorf("land.json: %w", err)
	}
	housesRaw, err := readAsset("houses.json")
	if err != nil {
		return nil, err
	}
	houses, err := contentmeta.DecodeTableHomelandHouses(housesRaw)
	if err != nil {
		return nil, fmt.Errorf("houses.json: %w", err)
	}
	personRaw, err := readAsset("person.json")
	if err != nil {
		return nil, err
	}
	person, err := contentmeta.DecodeTableHomelandPerson(personRaw)
	if err != nil {
		return nil, fmt.Errorf("person.json: %w", err)
	}

	content := &Content{
		itypes:       make(map[int64]string, 28),
		furniture:    make(map[string]Furniture, len(home.Furniture)),
		rooms:        make(map[string]Room, len(home.Rooms)),
		doors:        make(map[string]Door, len(home.Doors)),
		couplets:     make(map[string]Couplet, len(home.Couplets)),
		lands:        make(map[string]Land, len(land.Lands)),
		deeds:        make(map[string]Deed, len(land.Deeds)),
		villages:     make(map[string][]VillageRoom, 4),
		houses:       make(map[string]HouseLayout, len(houses)),
		jobs:         make(map[string]Job, len(person.Jobs)),
		mobans:       make(map[string]Moban, len(person.Mobans)),
		traits:       make(map[string]Trait, len(person.Traits)),
		lives:        make(map[string]Life, len(person.Lives)),
		characters:   make(map[string]Character, len(person.Characters)),
		careers:      make(map[string]Career, len(person.Careers)),
		menkeDemands: make(map[string]MenkeDemand, len(person.MenkeDemands)),
	}
	if err := forTaggedFields(reflect.ValueOf(home.Itypes), func(key string, field reflect.Value) error {
		if n, err := strconv.ParseInt(key, 10, 64); err == nil {
			content.itypes[n] = field.String()
		}
		return nil
	}); err != nil {
		return nil, err
	}
	for _, row := range home.Furniture {
		grade, err := numberInt64(row.Grade)
		if err != nil {
			return nil, fmt.Errorf("home.json: furniture %s grade: %w", row.JjId, err)
		}
		itype, err := numberInt64(row.Itype)
		if err != nil {
			return nil, fmt.Errorf("home.json: furniture %s itype: %w", row.JjId, err)
		}
		price, err := numberInt64(row.Price)
		if err != nil {
			return nil, fmt.Errorf("home.json: furniture %s price: %w", row.JjId, err)
		}
		shouqi, err := numberInt64(row.Shouqi)
		if err != nil {
			return nil, fmt.Errorf("home.json: furniture %s shouqi: %w", row.JjId, err)
		}
		usepossible, err := numberInt64(row.Usepossible)
		if err != nil {
			return nil, fmt.Errorf("home.json: furniture %s usepossible: %w", row.JjId, err)
		}
		special, err := anyString(row.Special)
		if err != nil {
			return nil, fmt.Errorf("home.json: furniture %s special: %w", row.JjId, err)
		}
		useName, err := anyString(row.UseName)
		if err != nil {
			return nil, fmt.Errorf("home.json: furniture %s useName: %w", row.JjId, err)
		}
		usedsc, err := anyString(row.Usedsc)
		if err != nil {
			return nil, fmt.Errorf("home.json: furniture %s usedsc: %w", row.JjId, err)
		}
		content.furniture[row.JjId] = Furniture{
			ID:          row.JjId,
			Name:        row.Name,
			DSC:         row.Dsc,
			IType:       itype,
			Grade:       grade,
			Price:       price,
			Shouqi:      shouqi,
			TakeLimit:   row.Takelimit,
			UseDSC:      usedsc,
			UseName:     useName,
			ShouqiText:  row.Shouqitext,
			FangzhiText: row.Fangzhitext,
			Special:     special,
			UsePossible: usepossible,
		}
	}
	for _, row := range home.Rooms {
		admit, err := numberInt64(row.Admit)
		if err != nil {
			return nil, fmt.Errorf("home.json: room %s admit: %w", row.Roomid, err)
		}
		furnitureLimit, err := numberInt64(row.Furniturelimit)
		if err != nil {
			return nil, fmt.Errorf("home.json: room %s furniturelimit: %w", row.Roomid, err)
		}
		upgradeCost, err := numberInt64(row.Upgradecost)
		if err != nil {
			return nil, fmt.Errorf("home.json: room %s upgradecost: %w", row.Roomid, err)
		}
		upgrade1, err := anyInt64(row.Upgrade1)
		if err != nil {
			return nil, fmt.Errorf("home.json: room %s upgrade1: %w", row.Roomid, err)
		}
		upgrade2, err := anyInt64(row.Upgrade2)
		if err != nil {
			return nil, fmt.Errorf("home.json: room %s upgrade2: %w", row.Roomid, err)
		}
		flimit, err := anyFlexString(row.Flimit)
		if err != nil {
			return nil, fmt.Errorf("home.json: room %s flimit: %w", row.Roomid, err)
		}
		desc, err := anyString(row.Desc)
		if err != nil {
			return nil, fmt.Errorf("home.json: room %s desc: %w", row.Roomid, err)
		}
		neizhiItem, err := anyString(row.Neizhiitem)
		if err != nil {
			return nil, fmt.Errorf("home.json: room %s neizhiitem: %w", row.Roomid, err)
		}
		roomName, err := anyString(row.Roomname)
		if err != nil {
			return nil, fmt.Errorf("home.json: room %s roomname: %w", row.Roomid, err)
		}
		roomType, err := anyString(row.Roomtype)
		if err != nil {
			return nil, fmt.Errorf("home.json: room %s roomtype: %w", row.Roomid, err)
		}
		content.rooms[row.Roomid] = Room{
			RoomID:         row.Roomid,
			Name:           row.Name,
			RoomName:       roomName,
			Desc:           desc,
			RoomDSC:        row.Roomdsc,
			FurnitureLimit: furnitureLimit,
			UpgradeCost:    upgradeCost,
			Upgrade1:       upgrade1,
			Upgrade2:       upgrade2,
			FLimit:         flimit,
			NeizhiItem:     neizhiItem,
			RoomType:       roomType,
			Admit:          admit,
		}
	}
	for _, row := range home.Doors {
		cost, err := numberInt64(row.Doorcost)
		if err != nil {
			return nil, fmt.Errorf("home.json: door %s doorcost: %w", row.Doorid, err)
		}
		content.doors[row.Doorid] = Door{
			ID:      row.Doorid,
			Name:    row.Doorname,
			Cost:    cost,
			DSC:     row.Doordsc,
			RoomDSC: row.Doorroomdsc,
		}
	}
	for _, row := range home.Couplets {
		cost, err := numberInt64(row.Cost)
		if err != nil {
			return nil, fmt.Errorf("home.json: couplet %s cost: %w", row.Id, err)
		}
		content.couplets[row.Id] = Couplet{
			ID:      row.Id,
			DSC:     row.Dsc,
			Cost:    cost,
			DoorDSC: row.Doordsc,
			RoomDSC: row.Roomdsc,
		}
	}

	for _, row := range land.Lands {
		cost, err := numberInt64(row.Cost)
		if err != nil {
			return nil, fmt.Errorf("land.json: land %s cost: %w", row.DpId, err)
		}
		startPrice, err := numberInt64(row.Startprice)
		if err != nil {
			return nil, fmt.Errorf("land.json: land %s startprice: %w", row.DpId, err)
		}
		dirMark, err := numberInt64(row.DirMark)
		if err != nil {
			return nil, fmt.Errorf("land.json: land %s dirMark: %w", row.DpId, err)
		}
		content.lands[row.DpId] = Land{
			DPID:       row.DpId,
			Name:       row.Name,
			Place:      row.Place,
			StartPrice: startPrice,
			Cost:       cost,
			Color:      row.Color,
			DSC:        row.Dsc,
			RoomDSC:    row.Roomdsc,
			DirMark:    dirMark,
			FBID:       row.FbId,
			DPRoomID:   row.DpRoomId,
		}
	}
	for _, row := range land.Deeds {
		roomNum, err := numberInt64(row.Roomnum)
		if err != nil {
			return nil, fmt.Errorf("land.json: deed %s roomnum: %w", row.FqId, err)
		}
		cost, err := numberInt64(row.Cost)
		if err != nil {
			return nil, fmt.Errorf("land.json: deed %s cost: %w", row.FqId, err)
		}
		level, err := numberInt64(row.Level)
		if err != nil {
			return nil, fmt.Errorf("land.json: deed %s level: %w", row.FqId, err)
		}
		levelCost, err := anyInt64(row.Levelcost)
		if err != nil {
			return nil, fmt.Errorf("land.json: deed %s levelcost: %w", row.FqId, err)
		}
		levelLoyal, err := anyInt64(row.Levelloyal)
		if err != nil {
			return nil, fmt.Errorf("land.json: deed %s levelloyal: %w", row.FqId, err)
		}
		levelUp, err := numberInt64(row.Levelup)
		if err != nil {
			return nil, fmt.Errorf("land.json: deed %s levelup: %w", row.FqId, err)
		}
		randomWeight, err := numberInt64(row.Randomweight)
		if err != nil {
			return nil, fmt.Errorf("land.json: deed %s randomweight: %w", row.FqId, err)
		}
		levelID, err := anyString(row.Levelid)
		if err != nil {
			return nil, fmt.Errorf("land.json: deed %s levelid: %w", row.FqId, err)
		}
		roomList, err := anyString(row.Roomlist)
		if err != nil {
			return nil, fmt.Errorf("land.json: deed %s roomlist: %w", row.FqId, err)
		}
		content.deeds[row.FqId] = Deed{
			FQID:         row.FqId,
			Name:         row.Name,
			HxID:         row.HxId,
			RoomNum:      roomNum,
			Cost:         cost,
			Level:        level,
			LevelCost:    levelCost,
			LevelID:      levelID,
			LevelLoyal:   levelLoyal,
			LevelUp:      levelUp,
			RoomID:       row.Roomid,
			RoomList:     roomList,
			TypeDSC:      row.Typedsc,
			RandomWeight: randomWeight,
		}
	}
	if err := forTaggedFields(reflect.ValueOf(land.Villages), func(key string, field reflect.Value) error {
		rooms, err := villageRoomsFromValue(field)
		if err != nil {
			return fmt.Errorf("land.json: villages %s: %w", key, err)
		}
		content.villages[key] = rooms
		return nil
	}); err != nil {
		return nil, err
	}

	for id, layout := range houses {
		out := HouseLayout{HxID: layout.HxId}
		for _, r := range layout.Rooms {
			room := HouseRoom{FjID: r.FjId, Name: r.Name, RoomType: r.RoomType, Links: map[string]string{}}
			for key, value := range map[string]string{
				"up": r.Up, "down": r.Down, "left": r.Left, "right": r.Right,
				"leftUp": r.LeftUp, "rightUp": r.RightUp, "leftDown": r.LeftDown,
				"rightDown": r.RightDown,
			} {
				if value != "" {
					room.Links[key] = value
				}
			}
			out.Rooms = append(out.Rooms, room)
		}
		content.houses[id] = out
	}

	for _, row := range person.Jobs {
		hireValue, err := numberInt64(row.Hirevlaue)
		if err != nil {
			return nil, fmt.Errorf("person.json: job %s hirevlaue: %w", row.PeopletYpe, err)
		}
		content.jobs[row.PeopletYpe] = Job{
			PeopleType:  row.PeopletYpe,
			Sexs:        row.Sexs,
			Ages:        row.Ages,
			Looks:       row.Looks,
			RandLife:    row.Randlife,
			SpecialRand: row.Specialrand,
			RoomType:    row.RoomtyPe,
			HireValue:   hireValue,
		}
	}
	for _, raw := range person.Mobans {
		moban := Moban{
			ID:      mobanString(raw, "mobanid"),
			LoyalLv: mobanInt(raw, "loyallv"),
			Lv:      mobanInt(raw, "lv"),
			Menpai:  mobanString(raw, "menpai"),
			Skills:  map[string]int64{},
		}
		for i := 1; i <= 20; i++ {
			name := mobanString(raw, fmt.Sprintf("skill%d", i))
			if name == "" {
				continue
			}
			level := mobanInt(raw, fmt.Sprintf("skillLv%d", i))
			if level <= 0 {
				level = 1
			}
			moban.Skills[name] = level
		}
		content.mobans[moban.ID] = moban
	}
	for _, row := range person.Traits {
		characteristic, err := numberFloat64(row.CharacteristicNeed)
		if err != nil {
			return nil, fmt.Errorf("person.json: trait %s CharacteristicNeed: %w", row.Id, err)
		}
		attribute, err := numberFloat64(row.AttributeValue)
		if err != nil {
			return nil, fmt.Errorf("person.json: trait %s attributeValue: %w", row.Id, err)
		}
		traitType, err := numberInt64(row.Type)
		if err != nil {
			return nil, fmt.Errorf("person.json: trait %s type: %w", row.Id, err)
		}
		content.traits[row.Id] = Trait{
			ID:             row.Id,
			Characteristic: characteristic,
			Value:          attribute,
			Type:           traitType,
		}
	}
	for _, row := range person.Lives {
		content.lives[row.Id] = Life{ID: row.Id}
	}
	for _, row := range person.Characters {
		dailyUp, err := numberFloat64(row.Dailyup)
		if err != nil {
			return nil, fmt.Errorf("person.json: character %s Dailyup: %w", row.Id, err)
		}
		gossipLimit, err := numberFloat64(row.Gossiplimit)
		if err != nil {
			return nil, fmt.Errorf("person.json: character %s Gossiplimit: %w", row.Id, err)
		}
		gossipValue, err := numberFloat64(row.Gossipvalue)
		if err != nil {
			return nil, fmt.Errorf("person.json: character %s Gossipvalue: %w", row.Id, err)
		}
		gossipZhong, err := numberFloat64(row.Gossipzhongcheng)
		if err != nil {
			return nil, fmt.Errorf("person.json: character %s Gossipzhongcheng: %w", row.Id, err)
		}
		leave, err := numberFloat64(row.Leave)
		if err != nil {
			return nil, fmt.Errorf("person.json: character %s leave: %w", row.Id, err)
		}
		rewardTimes, err := numberFloat64(row.Rewardtimes)
		if err != nil {
			return nil, fmt.Errorf("person.json: character %s rewardtimes: %w", row.Id, err)
		}
		rewardZhong, err := numberFloat64(row.Rewardzhongcheng)
		if err != nil {
			return nil, fmt.Errorf("person.json: character %s rewardzhongcheng: %w", row.Id, err)
		}
		content.characters[row.Id] = Character{
			ID:              row.Id,
			Name:            row.Character,
			DailyUp:         dailyUp,
			GossipLimit:     gossipLimit,
			GossipValue:     gossipValue,
			GossipZhongCeng: gossipZhong,
			Leave:           leave,
			RewardTimes:     rewardTimes,
			RewardZhongCeng: rewardZhong,
		}
	}
	for _, row := range person.Careers {
		dailyUp, err := numberFloat64(row.Dailyup1)
		if err != nil {
			return nil, fmt.Errorf("person.json: career %s Dailyup1: %w", row.Charactertype, err)
		}
		gossipLimit, err := numberFloat64(row.Gossiplimit1)
		if err != nil {
			return nil, fmt.Errorf("person.json: career %s Gossiplimit1: %w", row.Charactertype, err)
		}
		leave, err := numberFloat64(row.Leave1)
		if err != nil {
			return nil, fmt.Errorf("person.json: career %s leave1: %w", row.Charactertype, err)
		}
		rewardTimes, err := numberFloat64(row.Rewardtimes1)
		if err != nil {
			return nil, fmt.Errorf("person.json: career %s rewardtimes1: %w", row.Charactertype, err)
		}
		rewardZhong, err := numberFloat64(row.Rewardzhongcheng1)
		if err != nil {
			return nil, fmt.Errorf("person.json: career %s rewardzhongcheng1: %w", row.Charactertype, err)
		}
		naoshi, err := numberFloat64(row.Naoshi1)
		if err != nil {
			return nil, fmt.Errorf("person.json: career %s naoshi1: %w", row.Charactertype, err)
		}
		content.careers[row.Charactertype] = Career{
			ID:           row.Charactertype,
			DailyUp:      dailyUp,
			GossipLimit:  gossipLimit,
			Leave:        leave,
			RewardTimes:  rewardTimes,
			RewardZhong:  rewardZhong,
			NaoshiFactor: naoshi,
		}
	}
	content.names = Names{
		Surnames:           person.Names.Surnames,
		Male:               person.Names.Male,
		Female:             person.Names.Female,
		PurenMaleSurnames:  person.Names.PurenMaleSurnames,
		PurenMaleNames:     person.Names.PurenMaleNames,
		PurenFemaleSurname: person.Names.PurenFemaleSurnames,
		PurenFemaleNames:   person.Names.PurenFemaleNames,
	}
	for _, row := range person.MenkeDemands {
		levelDemand, err := numberInt64(row.LevelDemand)
		if err != nil {
			return nil, fmt.Errorf("person.json: menkeDemand %s LevelDemand: %w", row.Mobanid, err)
		}
		gongfuDemand, err := numberInt64(row.GongfuDemand)
		if err != nil {
			return nil, fmt.Errorf("person.json: menkeDemand %s GongfuDemand: %w", row.Mobanid, err)
		}
		moneyDemand, err := numberInt64(row.MoneyDemand)
		if err != nil {
			return nil, fmt.Errorf("person.json: menkeDemand %s MoneyDemand: %w", row.Mobanid, err)
		}
		zhengShen, err := anyFlexString(row.ZhengshenDemand)
		if err != nil {
			return nil, fmt.Errorf("person.json: menkeDemand %s ZhengshenDemand: %w", row.Mobanid, err)
		}
		content.menkeDemands[row.Mobanid] = MenkeDemand{
			MobanID:      row.Mobanid,
			ZhengShen:    zhengShen,
			LevelDemand:  levelDemand,
			GongfuDemand: gongfuDemand,
			MoneyDemand:  moneyDemand,
			ExplainText1: row.ExplainText1,
			ExplainText2: row.ExplainText2,
			ExplainText3: row.ExplainText3,
			ExplainText4: row.ExplainText4,
		}
	}
	itemTypes, err := stringMapFromTaggedStruct(reflect.ValueOf(person.ItemTypes))
	if err != nil {
		return nil, err
	}
	content.itemTypes = itemTypes
	jobNames, err := stringMapFromTaggedStruct(reflect.ValueOf(person.JobNames))
	if err != nil {
		return nil, err
	}
	content.jobNames = jobNames
	characterCN, err := stringMapFromTaggedStruct(reflect.ValueOf(person.CharacterNames))
	if err != nil {
		return nil, err
	}
	content.characterCN = characterCN
	return content, nil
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

func numberInt64(number json.Number) (int64, error) {
	if number == "" {
		return 0, nil
	}
	value, err := number.Int64()
	if err != nil {
		return 0, fmt.Errorf("invalid integer %q: %w", number.String(), err)
	}
	return value, nil
}

func numberFloat64(number json.Number) (float64, error) {
	if number == "" {
		return 0, nil
	}
	value, err := number.Float64()
	if err != nil {
		return 0, fmt.Errorf("invalid number %q: %w", number.String(), err)
	}
	return value, nil
}

func anyString(value any) (string, error) {
	switch v := value.(type) {
	case nil:
		return "", nil
	case string:
		return v, nil
	default:
		return "", fmt.Errorf("expected string, got %T", value)
	}
}

func anyInt64(value any) (int64, error) {
	switch v := value.(type) {
	case nil:
		return 0, nil
	case float64:
		if math.Trunc(v) != v {
			return 0, fmt.Errorf("expected integer, got %v", v)
		}
		return int64(v), nil
	case int64:
		return v, nil
	case int:
		return int64(v), nil
	case json.Number:
		if v == "" {
			return 0, nil
		}
		parsed, err := v.Int64()
		if err != nil {
			return 0, fmt.Errorf("expected integer, got %q", v.String())
		}
		return parsed, nil
	default:
		return 0, fmt.Errorf("expected integer, got %T", value)
	}
}

func anyFlexString(value any) (flexString, error) {
	switch v := value.(type) {
	case nil:
		return "", nil
	case string:
		return flexString(v), nil
	case float64:
		return flexString(strconv.FormatFloat(v, 'f', -1, 64)), nil
	case json.Number:
		return flexString(v.String()), nil
	default:
		return "", fmt.Errorf("expected string or number, got %T", value)
	}
}

func mobanString(raw map[string]any, key string) string {
	value, ok := raw[key]
	if !ok {
		return ""
	}
	text, _ := value.(string)
	return text
}

func mobanInt(raw map[string]any, key string) int64 {
	value, ok := raw[key]
	if !ok {
		return 0
	}
	number, ok := value.(float64)
	if !ok {
		return 0
	}
	return int64(number)
}

func forTaggedFields(value reflect.Value, fn func(key string, field reflect.Value) error) error {
	if value.Kind() != reflect.Struct {
		return fmt.Errorf("generated map value is %s, want struct", value.Kind())
	}
	valueType := value.Type()
	for i := 0; i < value.NumField(); i++ {
		key := strings.Split(valueType.Field(i).Tag.Get("json"), ",")[0]
		if key == "" || key == "-" {
			continue
		}
		if err := fn(key, value.Field(i)); err != nil {
			return err
		}
	}
	return nil
}

func stringMapFromTaggedStruct(value reflect.Value) (map[string]string, error) {
	out := make(map[string]string)
	if err := forTaggedFields(value, func(key string, field reflect.Value) error {
		out[key] = field.String()
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func villageRoomsFromValue(value reflect.Value) ([]VillageRoom, error) {
	if value.Kind() != reflect.Slice {
		return nil, fmt.Errorf("generated villages value is %s, want slice", value.Kind())
	}
	rooms := make([]VillageRoom, 0, value.Len())
	for i := 0; i < value.Len(); i++ {
		row := value.Index(i)
		if row.Kind() != reflect.Struct {
			return nil, fmt.Errorf("generated village row is %s, want struct", row.Kind())
		}
		room := VillageRoom{}
		rowType := row.Type()
		for j := 0; j < row.NumField(); j++ {
			key := strings.Split(rowType.Field(j).Tag.Get("json"), ",")[0]
			field := row.Field(j)
			switch key {
			case "roomId":
				room.RoomID = field.String()
			case "loc_sort":
				n, err := numberInt64(json.Number(field.String()))
				if err != nil {
					return nil, err
				}
				room.LocSort = n
			case "name":
				room.Name = field.String()
			case "fbname":
				room.FBName = field.String()
			case "dpRoomId":
				room.DPRoomID = field.String()
			case "dsc":
				room.DSC = field.String()
			}
		}
		rooms = append(rooms, room)
	}
	return rooms, nil
}
