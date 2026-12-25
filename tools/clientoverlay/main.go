// Command clientoverlay restores the official GM/debug scripts that the
// hot-update release neutralizes, and adds the single-player GM entry to the
// in-game settings -> options panel.
package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

type protocolConfig struct {
	Key string `json:"key"`
	IV  string `json:"iv"`
}

func main() {
	base := flag.String("base", "third_party/official/base.apk", "official baseline APK")
	decoded := flag.String("decoded", "build/singleplayer/decoded", "apktool decoded directory")
	configPath := flag.String("config", "config/protocol.json", "protocol config with JHHU02 key/iv")
	flag.Parse()

	cfgRaw, err := os.ReadFile(*configPath)
	if err != nil {
		fatal(err)
	}
	var cfg protocolConfig
	if err := json.Unmarshal(cfgRaw, &cfg); err != nil {
		fatal(err)
	}
	key := []byte(cfg.Key)
	iv := []byte(cfg.IV)

	if err := restoreDebugScripts(*base, *decoded, key, iv); err != nil {
		fatal(err)
	}
	if err := patchSettings(*decoded, key, iv); err != nil {
		fatal(err)
	}
	if err := patchSignInBack(*decoded, key, iv); err != nil {
		fatal(err)
	}
	if err := patchPayLayer(*decoded, key, iv); err != nil {
		fatal(err)
	}
	if err := patchStorePrivilegePay(*decoded, key, iv); err != nil {
		fatal(err)
	}
	if err := patchLocalIdentity(*decoded, key, iv); err != nil {
		fatal(err)
	}
	if err := patchCommercialTime(*decoded, key, iv); err != nil {
		fatal(err)
	}
	if err := patchLoginPrivileges(*decoded, key, iv); err != nil {
		fatal(err)
	}
	if err := patchSectDisciples(*decoded, key, iv); err != nil {
		fatal(err)
	}
	if err := patchSectLooks(*decoded, key, iv); err != nil {
		fatal(err)
	}
	if err := patchHomelandClient(*decoded, key, iv); err != nil {
		fatal(err)
	}
	if err := patchCanghuangling(*decoded, key, iv); err != nil {
		fatal(err)
	}
	if os.Getenv("FF_OVERLAY_DIAG_STORE") != "" {
		if err := patchStoreDiagnostics(*decoded, key, iv); err != nil {
			fatal(err)
		}
		if err := patchBaseHTTPDiagnostics(*decoded, key, iv); err != nil {
			fatal(err)
		}
	}
	fmt.Println("clientoverlay: restored GM backend and settings entry")
}

func restoreDebugScripts(baseAPK, decoded string, key, iv []byte) error {
	zr, err := zip.OpenReader(baseAPK)
	if err != nil {
		return fmt.Errorf("open base apk: %w", err)
	}
	defer zr.Close()
	const prefix = "assets/src/app/views/layer/DebugLayer/"
	count := 0
	for _, entry := range zr.File {
		if !strings.HasPrefix(entry.Name, prefix) || entry.FileInfo().IsDir() {
			continue
		}
		rc, err := entry.Open()
		if err != nil {
			return fmt.Errorf("open %s: %w", entry.Name, err)
		}
		raw, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			return fmt.Errorf("read %s: %w", entry.Name, err)
		}
		data := raw
		if plain, decErr := decryptJHHU02(raw, key, iv); decErr == nil {
			data = plain
		}
		if strings.HasSuffix(entry.Name, "/TestLayer.lua") || strings.HasSuffix(entry.Name, "/DebugConfig.lua") {
			data = applyDebugTextRenames(data)
		}
		if strings.HasSuffix(entry.Name, "/TestLayer.lua") {
			data = addYunjingButton(data)
			data = fixDebugHomeGuide(data)
		}
		dst := filepath.Join(decoded, filepath.FromSlash(entry.Name))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return err
		}
		count++
	}
	if count == 0 {
		return fmt.Errorf("no DebugLayer scripts found in %s", baseAPK)
	}
	return nil
}

var debugTextRenames = [][2]string{
	{"防作弊辅助数据", "防作弊"},
	{"防沉迷验证", "防沉迷"},
	{"师门日常建设相关", "师门建设"},
	{"修改人物属性", "人物属性"},
	{"修改物品", "物品相关"},
	{"状态标识系统", "状态标识"},
	{"修改人物标记", "人物标记"},
	{"武学突破相关", "武学突破"},
	{"货币和服务器道具相关", "货币相关"},
	{"旧副本相关", "旧副本"},
	{"旧版战斗相关", "旧版战斗"},
	{"新版练功相关", "新版练功"},
	{"新版挂机任务相关", "新版挂机"},
	{"游戏时间设定", "游戏时间"},
	{"新版战斗相关", "新版战斗"},
	{"自创武学相关", "自创武学"},
	{"南柯梦境相关", "南柯梦境"},
	{"策略奖励相关", "策略奖励"},
	{"装饰箱功能", "装饰箱"},
	{"皮肤相关GM工具", "皮肤相关"},
}

func applyDebugTextRenames(data []byte) []byte {
	for _, pair := range debugTextRenames {
		data = bytes.ReplaceAll(data, []byte(pair[0]), []byte(pair[1]))
	}
	return data
}


func fixDebugHomeGuide(data []byte) []byte {
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	old := "PopText(\"获得了\" .. data.yinpiao .. \"银票\")\n                            role:setInheritFlag(\"家园引导\", 2)"
	if bytes.Contains(data, []byte(old)) {
		data = bytes.Replace(data, []byte(old), []byte("PopText(\"获得了\" .. data.yinpiao .. \"银票\")\n                            JIAYUAN_SYSTEM_IS_OPEN = true\n                            role:setInheritFlag(\"家园引导\", 2)"), 1)
	}
	return data
}

func addYunjingButton(data []byte) []byte {
	if bytes.Contains(data, []byte("添加云境")) {
		return data
	}
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	anchor := []byte(`            PopText("添加成功 共添加"..count.."个面具")
        end
    )
`)
	insert := []byte(`            PopText("添加成功 共添加"..count.."个面具")
        end
    )

    self:addButton(
        "添加云境",
        function()
            local role = User:getRole()
            local appearance = require("script.map.mapItemAttr").appearance or {}
            local count = 0
            for id, info in pairs(appearance) do
                if id ~= "waiguan0" and type(info) == "table" and info.type == "挂饰" and role:getDecorativeCount(id) <= 0 then
                    if role:addDecorative(id, 1) ~= false then
                        count = count + 1
                    end
                end
            end
            PopText("添加成功 共添加"..count.."个云境")
        end
    )
`)
	if !bytes.Contains(data, anchor) {
		return data
	}
	return bytes.Replace(data, anchor, insert, 1)
}

func patchCanghuangling(decoded string, key, iv []byte) error {
	rel := "assets/src/app/views/layer/StoreLayer/StoreLayer.lua"
	path := filepath.Join(decoded, filepath.FromSlash(rel))
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", rel, err)
	}
	plain := raw
	if dec, decErr := decryptJHHU02(raw, key, iv); decErr == nil {
		plain = dec
	}
	if bytes.Contains(plain, []byte("canghuangling_after_buy")) {
		return nil
	}
	anchor := []byte("function StoreLayer:aftreBuyGoodsSuccess(storeItem)")
	insert := []byte("function StoreLayer:aftreBuyGoodsSuccess(storeItem)\n\tif storeItem and storeItem.itemId == \"canghuangling\" then\n\t\t-- canghuangling_after_buy: 服务端购买成功后刷新本地苍黄令余额\n\t\tlocal ffRole = User:getRole()\n\t\tHttpManagerEx:getUiThemeList(function(status, errcode, errmsg, data)\n\t\t\tif status == 200 and errcode == 0 and data then\n\t\t\t\tffRole:setAttr(\"canghuangling\", tonumber(data.canghuangling) or 0)\n\t\t\tend\n\t\tend)\n\tend")
	if !bytes.Contains(plain, anchor) {
		return fmt.Errorf("StoreLayer aftreBuyGoodsSuccess anchor not found")
	}
	plain = bytes.Replace(plain, anchor, insert, 1)
	return os.WriteFile(path, plain, 0o644)
}

func patchSettings(decoded string, key, iv []byte) error {
	for _, rel := range []string{
		"assets/src/app/views/ui/SetupUI.lua",
		"assets/src/app/views/ui/SetupUIInMenuLayer.lua",
	} {
		path := filepath.Join(decoded, filepath.FromSlash(rel))
		raw, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", rel, err)
		}
		plain := raw
		if dec, decErr := decryptJHHU02(raw, key, iv); decErr == nil {
			plain = dec
		}
		if bytes.Contains(plain, []byte("ffInstallGMOption")) {
			continue
		}
		marker := []byte("return SetupUI")
		out := append([]byte{}, plain...)
		if idx := bytes.LastIndex(out, marker); idx >= 0 {
			patched := make([]byte, 0, len(out)+len(gmSettingsPatch)+32)
			patched = append(patched, out[:idx]...)
			patched = append(patched, []byte(gmSettingsPatch)...)
			patched = append(patched, marker...)
			out = patched
		} else {
			out = append(out, []byte(gmSettingsPatch)...)
		}
		if err := os.WriteFile(path, out, 0o644); err != nil {
			return fmt.Errorf("write %s: %w", rel, err)
		}
	}
	return nil
}

func patchSignInBack(decoded string, key, iv []byte) error {
	rel := "assets/src/app/views/layer/SignInLayer/SignInLayer.lua"
	path := filepath.Join(decoded, filepath.FromSlash(rel))
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", rel, err)
	}
	plain := raw
	if dec, decErr := decryptJHHU02(raw, key, iv); decErr == nil {
		plain = dec
	}
	const old = "MainControllLayer:getLayer(\"StoreLayer\"):refreshYuanBaoNumber()"
	const replacement = "local storeLayer = MainControllLayer and MainControllLayer:getLayer(\"StoreLayer\")\n\t\tif storeLayer and storeLayer.refreshYuanBaoNumber then\n\t\t\tstoreLayer:refreshYuanBaoNumber()\n\t\tend"
	if !bytes.Contains(plain, []byte(old)) {
		return fmt.Errorf("sign-in back hook not found in %s", rel)
	}
	plain = bytes.Replace(plain, []byte(old), []byte(replacement), 1)
	return os.WriteFile(path, plain, 0o644)
}

func patchPayLayer(decoded string, key, iv []byte) error {
	rel := "assets/src/app/views/layer/StoreLayer/PayLayer.lua"
	path := filepath.Join(decoded, filepath.FromSlash(rel))
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", rel, err)
	}
	plain := raw
	if dec, decErr := decryptJHHU02(raw, key, iv); decErr == nil {
		plain = dec
	}
	const anchor = "local dialog = DialogALayer:getInstance()"
	if bytes.Contains(plain, []byte("data.mock_unlock")) {
		return nil
	}
	if !bytes.Contains(plain, []byte(anchor)) {
		return fmt.Errorf("local recharge hook not found in %s", rel)
	}
	plain = bytes.Replace(plain, []byte(anchor), []byte(payLayerLocalGrant+"                                "+anchor), 1)
	return os.WriteFile(path, plain, 0o644)
}

func patchLocalIdentity(decoded string, key, iv []byte) error {
	rel := "assets/src/app/models/account/Account.lua"
	path := filepath.Join(decoded, filepath.FromSlash(rel))
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", rel, err)
	}
	plain := raw
	if dec, decErr := decryptJHHU02(raw, key, iv); decErr == nil {
		plain = dec
	}
	if bytes.Contains(plain, []byte("ff_local_identity_email")) {
		return nil
	}
	marker := []byte("return Account:create()")
	insert := []byte(`-- ff_local_identity_email: local single-player has no external mailbox;
-- treat the device account as a bound identity so 名士/雅士 panels open.
function Account:getEmail(callback)
	callback = Helper:getDef(callback, EMPTY_FUNC)
	callback("有邮箱", "", "local@ff.local", true, false)
end
`)
	idx := bytes.LastIndex(plain, marker)
	if idx < 0 {
		return fmt.Errorf("Account:getEmail hook not found in %s", rel)
	}
	out := make([]byte, 0, len(plain)+len(insert))
	out = append(out, plain[:idx]...)
	out = append(out, insert...)
	out = append(out, plain[idx:]...)
	return os.WriteFile(path, out, 0o644)
}

func patchCommercialTime(decoded string, key, iv []byte) error {
	rel := "assets/src/app/models/CommercialTime/CommercialTime.lua"
	path := filepath.Join(decoded, filepath.FromSlash(rel))
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", rel, err)
	}
	plain := raw
	if dec, decErr := decryptJHHU02(raw, key, iv); decErr == nil {
		plain = dec
	}
	if bytes.Contains(plain, []byte("data.mock_unlock")) {
		return nil
	}
	anchor := "local dialog = DialogALayer:getInstance()"
	if !bytes.Contains(plain, []byte(anchor)) {
		return fmt.Errorf("viewing privilege hook not found in %s", rel)
	}
	insert := `if data and data.mock_unlock then
					PopText("购买观影堂特权成功")
					self.Is_Click = false
					if callback then callback() end
					return
				end
				`
	plain = bytes.Replace(plain, []byte(anchor), []byte(insert+anchor), 1)
	return os.WriteFile(path, plain, 0o644)
}

// patchSectLooks 提高师门副本同门师兄/师姐/师弟的容貌档位 (docs/115)。
func patchSectLooks(decoded string, key, iv []byte) error {
	path := filepath.Join(decoded, "assets/res/script/challengeMap/roleBaseData/psfbnpc0101.lua")
	plain, err := readMaybeDecrypted(path, key, iv)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	changes := []struct {
		re    *regexp.Regexp
		looks string
	}{
		{regexp.MustCompile(`(rwnpc01=\{[^{}]*?)looks=20`), "looks=60"},
		{regexp.MustCompile(`(rwnpc02=\{[^{}]*?)looks=20`), "looks=80"},
		{regexp.MustCompile(`(rwnpc04=\{[^{}]*?)looks=20`), "looks=80"},
	}
	changed := false
	for _, c := range changes {
		next := c.re.ReplaceAllString(string(plain), "${1}"+c.looks)
		if next != string(plain) {
			plain = []byte(next)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return os.WriteFile(path, plain, 0o644)
}

func patchSectDisciples(decoded string, key, iv []byte) error {
	raw, err := os.ReadFile("internal/modules/social/assets/sect_disciples.json")
	if err != nil {
		return fmt.Errorf("read sect_disciples.json: %w", err)
	}
	var data struct {
		Families map[string]struct {
			Map     string           `json:"map"`
			Rooms   []string         `json:"rooms"`
			Members []map[string]any `json:"members"`
		} `json:"families"`
		StaticNPCs map[string]map[string]map[string]any `json:"static_npcs"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return fmt.Errorf("decode sect_disciples.json: %w", err)
	}
	npcsLua := "return {\n"
	randomLua := "return {\n"
	for family, school := range data.Families {
		if school.Map == "" || len(school.Members) == 0 {
			continue
		}
		randomLua += "  [" + luaQuote(school.Map) + "] = { [\"id\"] = " + luaQuote(school.Map) + ", "
		for i, member := range school.Members {
			if i >= 4 {
				break
			}
			id := fmt.Sprint(member["id"])
			if id == "" || id == "<nil>" {
				continue
			}
			member["unitType"] = "role"
			npcsLua += "  [" + luaQuote(id) + "] = " + luaValue(member) + ",\n"
			room := school.Map + "_01"
			if i < len(school.Rooms) && school.Rooms[i] != "" {
				room = school.Rooms[i]
			}
			slot := i + 1
			randomLua += "[" + luaQuote(fmt.Sprintf("number%d", slot)) + "] = \"1\", "
			randomLua += "[" + luaQuote(fmt.Sprintf("roles%d", slot)) + "] = " + luaQuote(id) + ", "
			randomLua += "[" + luaQuote(fmt.Sprintf("roomId%d", slot)) + "] = " + luaQuote(room) + ", "
			randomLua += "[" + luaQuote(fmt.Sprintf("step%d", slot)) + "] = \"2\", "
			randomLua += "[" + luaQuote(fmt.Sprintf("probability%d", slot)) + "] = \"100\", "
		}
		randomLua += "},\n"
		_ = family
	}
	npcsLua += "}\n"
	randomLua += "}\n"
	mapNpcLua := "return {\n"
	for mapID, stages := range data.StaticNPCs {
		mapNpcLua += "  [" + luaQuote(mapID) + "] = {\n"
		for stageID, extra := range stages {
			mapNpcLua += "    [" + luaQuote(stageID) + "] = " + luaValue(extra) + ",\n"
		}
		mapNpcLua += "  },\n"
	}
	mapNpcLua += "}\n"
	mapNpcPath := filepath.Join(decoded, "assets/src/app/models/npc/FfSectMapNpcs.lua")
	if err := os.WriteFile(mapNpcPath, []byte(mapNpcLua), 0o644); err != nil {
		return fmt.Errorf("write FfSectMapNpcs.lua: %w", err)
	}
	npcPath := filepath.Join(decoded, "assets/src/app/models/npc/FfSectNpcs.lua")
	if err := os.WriteFile(npcPath, []byte(npcsLua), 0o644); err != nil {
		return fmt.Errorf("write FfSectNpcs.lua: %w", err)
	}
	randomPath := filepath.Join(decoded, "assets/src/app/models/npc/FfSectRandomNpc.lua")
	if err := os.WriteFile(randomPath, []byte(randomLua), 0o644); err != nil {
		return fmt.Errorf("write FfSectRandomNpc.lua: %w", err)
	}
	// Merge into Npc:initNpcMap() 之后 (npcMap / initNpc 都是该文件局部变量)。
	npcLua := filepath.Join(decoded, "assets/src/app/models/npc/Npc.lua")
	plain, err := readMaybeDecrypted(npcLua, key, iv)
	if err != nil {
		return err
	}
	if !bytes.Contains(plain, []byte("ffSectNpcs")) {
		anchor := []byte("Npc:initNpcMap() -- 初始化ｎｐｃ列表")
		if !bytes.Contains(plain, anchor) {
			return fmt.Errorf("Npc:initNpcMap anchor not found")
		}
		insert := []byte("\n-- ffSectNpcs: inject generated same-sect disciples into npcMap\ndo\n\tlocal okSect, sectNpcs = pcall(require, \"app.models.npc.FfSectNpcs\")\n\tif okSect and type(sectNpcs) == \"table\" then\n\t\tfor key, npc in pairs(sectNpcs) do\n\t\t\tif npcMap[key] == nil then\n\t\t\t\tinitNpc(npc)\n\t\t\t\tnpcMap[key] = npc\n\t\t\t\tif npcMap[npc.name] == nil then npcMap[npc.name] = npcMap[key] end\n\t\t\tend\n\t\tend\n\tend\nend")
		plain = bytes.Replace(plain, anchor, append(anchor, insert...), 1)
		if err := os.WriteFile(npcLua, plain, 0o644); err != nil {
			return fmt.Errorf("patch Npc.lua: %w", err)
		}
	}
	// Merge random map configs into MapResHelper:getMapRandomNpcRes().
	helperLua := filepath.Join(decoded, "assets/src/app/models/map/MapResHelper.lua")
	helper, err := readMaybeDecrypted(helperLua, key, iv)
	if err != nil {
		return err
	}
	if !bytes.Contains(helper, []byte("FfSectRandomNpc")) {
		anchor := []byte("return require(\"script.others.randomNpc\")")
		if !bytes.Contains(helper, anchor) {
			return fmt.Errorf("MapResHelper randomNpc anchor not found")
		}
		replacement := []byte("local ffRandom = require(\"script.others.randomNpc\")\nlocal ffOk, ffExtra = pcall(require, \"app.models.npc.FfSectRandomNpc\")\nif ffOk and type(ffExtra) == \"table\" then\n\tffRandom.mapNpc = ffRandom.mapNpc or {}\n\tfor ffMapId, ffCfg in pairs(ffExtra) do ffRandom.mapNpc[ffMapId] = ffCfg end\nend\nreturn ffRandom")
		helper = bytes.Replace(helper, anchor, replacement, 1)
		if err := os.WriteFile(helperLua, helper, 0o644); err != nil {
			return fmt.Errorf("patch MapResHelper.lua: %w", err)
		}
	}
	// 给官方师门地图静态同门/师傅注入介绍、面罩和官方面板/装备。
	editorLua := filepath.Join(decoded, "assets/src/app/models/map/EditorMap.lua")
	editor, err := readMaybeDecrypted(editorLua, key, iv)
	if err != nil {
		return err
	}
	if !bytes.Contains(editor, []byte("FfSectMapNpcs")) {
		anchor := []byte("Npc:initNpc(unit)")
		if !bytes.Contains(editor, anchor) {
			return fmt.Errorf("EditorMap Npc:initNpc anchor not found")
		}
		prefix := []byte("do\n\t\t\t\t\tlocal ffMapOk, ffMapNpcs = pcall(require, \"app.models.npc.FfSectMapNpcs\")\n\t\t\t\t\tif ffMapOk and type(ffMapNpcs) == \"table\" and ffMapNpcs[map.id] and ffMapNpcs[map.id][unit.stageId] then\n\t\t\t\t\t\tfor ffKey, ffVal in pairs(ffMapNpcs[map.id][unit.stageId]) do unit[ffKey] = ffVal end\n\t\t\t\t\tend\n\t\t\t\tend\n\t\t\t\t\t")
		editor = bytes.Replace(editor, anchor, append(prefix, anchor...), 1)
		if err := os.WriteFile(editorLua, editor, 0o644); err != nil {
			return fmt.Errorf("patch EditorMap.lua: %w", err)
		}
	}
	return nil
}

func patchHomelandClient(decoded string, key, iv []byte) error {
	editFile := func(rel string, repl func(string) (string, bool)) error {
		path := filepath.Join(decoded, rel)
		plain, err := readMaybeDecrypted(path, key, iv)
		if err != nil {
			return err
		}
		text := string(plain)
		out, changed := repl(text)
		if !changed {
			return nil
		}
		return os.WriteFile(path, []byte(out), 0o644)
	}
	if err := editFile("assets/src/app/models/HomelandModel/FangQiModel.lua", func(text string) (string, bool) {
		anchor := "\t\tfqInfo[k] = v\n\t\tend"
		// The real script uses 8 spaces in this loop; keep a literal anchor.
		anchor = "            fqInfo[k] = v\n        end"
		insert := "            fqInfo[k] = v\n            if k == \"dpId\" then\n                if v == \"nil\" or v == \"\" then fqInfo.status = 0 else fqInfo.status = 1 end\n            end\n        end"
		if strings.Contains(text, anchor) {
			text = strings.Replace(text, anchor, insert, 1)
		}
		old := `if currLayer=="AttrLayer" and fq.status == 1 then`
		if strings.Contains(text, old) {
			text = strings.Replace(text, old, `if currLayer=="AttrLayer" and (fq.status == 1 or (fq.mid ~= nil and fq.mid ~= "") or (fq.dpId ~= nil and fq.dpId ~= "")) then`, 1)
		}
		return text, true
	}); err != nil {
		return err
	}
	if err := editFile("assets/src/app/models/npc/CheFuModel.lua", func(text string) (string, bool) {
		old := "if fq.status == 0 then"
		if !strings.Contains(text, old) {
			return text, false
		}
		text = strings.ReplaceAll(text, old, `if fq.status == 0 and (not fq.mid or fq.mid == "") and (not fq.dpId or fq.dpId == "") then`)
		return text, true
	}); err != nil {
		return err
	}
	if err := editFile("assets/src/app/models/map/MapHandle/Modules/HomelandModule/GuanJiaModule.lua", func(text string) (string, bool) {
		changed := false
		for _, pair := range [][2]string{
			{"if fq and fq.mid == map.mid then", "if fq and tostring(fq.mid) == tostring(map.mid) then"},
			{"if map.mid ~= item.mid then", "if tostring(map.mid) ~= tostring(item.mid) then"},
			{`layer:showLayer(attr.name,attr.mapAppearance)`, `layer:showLayer(attr.name, (map.mapAppearance and map.mapAppearance ~= "" and map.mapAppearance) or attr.mapAppearance)`},
			{`    local roomId = huxinAttr.entryRoom1
    local entryRoom1Attr = map:getRoomById(roomId)

    --@RefType [src.app.models.map.UserMap#UserMap]
    local UserMap = require("app.models.map.UserMap")
    local GuanJiaModel = require("app.models.HomelandModel.HomelandRoleModel.GuanJiaModel")
    local linkDir = UserMap:getHouseDirByIndex(map.dirMark)
    roomId = entryRoom1Attr.link[linkDir]`, `    local roomId = map.entryRoom1 or huxinAttr.entryRoom1
    local entryRoom1Attr = map:getRoomById(roomId)
    if entryRoom1Attr == nil then
        roomId = map.entryRoom1
        entryRoom1Attr = map:getRoomById(roomId)
    end
    if entryRoom1Attr == nil then
        return
    end

    --@RefType [src.app.models.map.UserMap#UserMap]
    local UserMap = require("app.models.map.UserMap")
    local GuanJiaModel = require("app.models.HomelandModel.HomelandRoleModel.GuanJiaModel")
    local linkDir = UserMap:getHouseDirByIndex(map.dirMark)
    local nextRoom = entryRoom1Attr.link and entryRoom1Attr.link[linkDir]
    if nextRoom ~= nil and map:getRoomById(nextRoom) ~= nil then
        roomId = nextRoom
    end`},
		} {
			if strings.Contains(text, pair[0]) {
				text = strings.ReplaceAll(text, pair[0], pair[1])
				changed = true
			}
		}
		return text, changed
	}); err != nil {
		return err
	}
	if err := editFile("assets/src/app/models/map/MapHandle/Modules/HomelandModule/ServantModule.lua", func(text string) (string, bool) {
		old := "if map.mid and mid == map.mid then"
		if !strings.Contains(text, old) {
			return text, false
		}
		return strings.ReplaceAll(text, old, "if map.mid and tostring(mid) == tostring(map.mid) then"), true
	}); err != nil {
		return err
	}
	if err := editFile("assets/src/app/models/HomelandModel/HomelandDesc.lua", func(text string) (string, bool) {
		old := "if not map.mid or fq.mid ~= map.mid then"
		if !strings.Contains(text, old) {
			return text, false
		}
		return strings.ReplaceAll(text, old, "if not map.mid or tostring(fq.mid) ~= tostring(map.mid) then"), true
	}); err != nil {
		return err
	}
	if err := editFile("assets/src/app/models/HomelandModel/FurnitureModel/FunitureTemplate.lua", func(text string) (string, bool) {
		old := "if itemAttr.shouqi == 1 and fq and fq.mid == map.mid then"
		if !strings.Contains(text, old) {
			return text, false
		}
		return strings.ReplaceAll(text, old, "if itemAttr.shouqi == 1 and fq and tostring(fq.mid) == tostring(map.mid) then"), true
	}); err != nil {
		return err
	}
	if err := editFile("assets/src/app/models/map/MapHandle/Modules/HomelandModule/FurnitureModule.lua", func(text string) (string, bool) {
		old := `itemAttr.type == "邀请函" and map.mid == itemAttr.mid then`
		if !strings.Contains(text, old) {
			return text, false
		}
		return strings.ReplaceAll(text, old, `itemAttr.type == "邀请函" and tostring(map.mid) == tostring(itemAttr.mid) then`), true
	}); err != nil {
		return err
	}
	if err := editFile("assets/src/app/models/map/MapHandle/Modules/HomelandModule/HomelandModule.lua", func(text string) (string, bool) {
		old := `    if map.dpId ~= fq.dpId then
        if map.dpId == "" and fq.dpId ~= nil then
            -- FangQiModel:updateInfo({dpId = "nil"})
            update_fq_list["dpId"] = "nil"
        end
    end`
		if !strings.Contains(text, old) {
			return text, false
		}
		repl := `    if map.dpId ~= nil and map.dpId ~= "" then
        if tostring(map.dpId) ~= tostring(fq.dpId) then
            update_fq_list["dpId"] = map.dpId
        end
        if fq.status ~= 1 then
            update_fq_list["status"] = 1
        end
    elseif fq.dpId ~= nil and fq.dpId ~= "" then
        -- 保留服务端地皮绑定，避免不完整地图数据清掉房契 dpId
    elseif fq.status ~= 0 then
        update_fq_list["status"] = 0
    end`
		text = strings.Replace(text, old, repl, 1)
		return text, true
	}); err != nil {
		return err
	}
	return nil
}

func readMaybeDecrypted(path string, key, iv []byte) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if dec, decErr := decryptJHHU02(raw, key, iv); decErr == nil {
		return dec, nil
	}
	return raw, nil
}

func luaQuote(s string) string {
	replacer := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", "\\n", "\r", "\\r", "\t", "\\t")
	return "\"" + replacer.Replace(s) + "\""
}

func luaValue(value any) string {
	switch v := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, key := range keys {
			parts = append(parts, "["+luaQuote(key)+"]="+luaValue(v[key]))
		}
		return "{" + strings.Join(parts, ",") + "}"
	case []any:
		parts := make([]string, 0, len(v))
		for _, item := range v {
			parts = append(parts, luaValue(item))
		}
		return "{" + strings.Join(parts, ",") + "}"
	case string:
		return luaQuote(v)
	case bool:
		if v {
			return "true"
		}
		return "false"
	case nil:
		return "nil"
	default:
		return fmt.Sprint(v)
	}
}

func patchLoginPrivileges(decoded string, key, iv []byte) error {
	rel := "assets/src/app/views/layer/ControllLayer.lua"
	path := filepath.Join(decoded, filepath.FromSlash(rel))
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", rel, err)
	}
	plain := raw
	if dec, decErr := decryptJHHU02(raw, key, iv); decErr == nil {
		plain = dec
	}
	if bytes.Contains(plain, []byte("ff_month_clone_login")) {
		return nil
	}
	old := []byte("User:getRole():updateYaShiStatus(webRoleData.yashi)")
	if !bytes.Contains(plain, old) {
		return fmt.Errorf("login privilege hook not found in %s", rel)
	}
	replacement := append([]byte("-- ff_month_clone_login\n                        "), old...)
	replacement = append(replacement, []byte("\n                        if webRoleData.baoyuefengshenfu ~= nil then\n                            User:getRole():updateMonthFenShenFuStatus(webRoleData.baoyuefengshenfu)\n                        end")...)
	plain = bytes.Replace(plain, old, replacement, 1)
	return os.WriteFile(path, plain, 0o644)
}

func patchStorePrivilegePay(decoded string, key, iv []byte) error {
	patches := []struct {
		rel    string
		anchor string
		insert string
	}{
		{
			rel:    "assets/src/app/views/layer/StoreLayer/YueKaLayer.lua",
			anchor: "local dialog = DialogALayer:getInstance()",
			insert: `if data and data.mock_unlock then
					local role = User:getRole()
					local untilTime = GetTime() + 30 * 24 * 60 * 60
					role:updateYueKaStatus(untilTime)
					PopText("恭喜你成为【江湖名士】，有效期30天", cc.c3b(246,244,80))
					self.Is_Click_1 = true
					self.Is_Click = false
					self.YueKaAfterBuyTime = untilTime
					self:show()
					return
				end
				`,
		},
		{
			rel:    "assets/src/app/views/layer/StoreLayer/YaShiLayer.lua",
			anchor: "local dialog = DialogALayer:getInstance()",
			insert: `if data and data.mock_unlock then
					PopText("恭喜你成为【江湖雅士】，有效期30天", cc.c3b(246,244,80))
					self.Is_Click = false
					self.YaShiTime = GetTime() + 30 * 24 * 60 * 60
					User:getRole():updateYaShiStatus(self.YaShiTime)
					self.exchangeCount = 1000
					self:refreshUI()
					return
				end
				`,
		},
	}
	for _, p := range patches {
		path := filepath.Join(decoded, filepath.FromSlash(p.rel))
		raw, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", p.rel, err)
		}
		plain := raw
		if dec, decErr := decryptJHHU02(raw, key, iv); decErr == nil {
			plain = dec
		}
		if bytes.Contains(plain, []byte("data.mock_unlock")) {
			continue
		}
		if !bytes.Contains(plain, []byte(p.anchor)) {
			return fmt.Errorf("local recharge hook not found in %s", p.rel)
		}
		plain = bytes.Replace(plain, []byte(p.anchor), []byte(p.insert+p.anchor), 1)
		if err := os.WriteFile(path, plain, 0o644); err != nil {
			return fmt.Errorf("write %s: %w", p.rel, err)
		}
	}
	return nil
}

func patchBaseHTTPDiagnostics(decoded string, key, iv []byte) error {
	rel := "assets/src/app/extends/Http/BaseHttp.lua"
	path := filepath.Join(decoded, filepath.FromSlash(rel))
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", rel, err)
	}
	plain := raw
	if dec, decErr := decryptJHHU02(raw, key, iv); decErr == nil {
		plain = dec
	}
	const anchor = `print("Http:createGetResponseFunction", "(" .. errmsg .. ")")`
	if bytes.Contains(plain, []byte("ff_http_err_diag")) {
		return nil
	}
	if !bytes.Contains(plain, []byte(anchor)) {
		return fmt.Errorf("http error handler hook not found in %s", rel)
	}
	const decodeAnchor = "responseData = json.decode(JMForLua:decrypt(response))"
	if bytes.Contains(plain, []byte(decodeAnchor)) {
		dump := `do
						local ff_dec = JMForLua:decrypt(response)
						if #tostring(ff_dec) > 10000 then
							pcall(function()
								local f = cc.FileUtils:getInstance()
								f:writeStringToFile(tostring(ff_dec), f:getWritablePath() .. "ff_store_resp.txt")
							end)
						end
						responseData = json.decode(ff_dec)
					end`
		plain = bytes.Replace(plain, []byte(decodeAnchor), []byte(dump), 1)
	}
	insert := `local ff_http_err_diag = pcall(function()
					local f = cc.FileUtils:getInstance()
					local p = f:getWritablePath() .. "ff_store_diag.txt"
					local old = f:getStringFromFile(p)
					if old == nil or old == "" then old = "" end
					f:writeStringToFile(tostring(old) .. "HTTP ERR: " .. tostring(errmsg) .. "\n" .. tostring(debug.traceback()) .. "\n", p)
				end)
				if not ff_http_err_diag then PopText("HTTP ERR: " .. tostring(errmsg)) end
				` + anchor
	plain = bytes.Replace(plain, []byte(anchor), []byte(insert), 1)
	return os.WriteFile(path, plain, 0o644)
}

func patchStoreDiagnostics(decoded string, key, iv []byte) error {
	rel := "assets/src/app/views/layer/StoreLayer/StoreLayer.lua"
	path := filepath.Join(decoded, filepath.FromSlash(rel))
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	plain := raw
	if dec, decErr := decryptJHHU02(raw, key, iv); decErr == nil {
		plain = dec
	}
	out := append([]byte{}, plain...)
	const refreshAnchor = "function StoreLayer:refreshStoreList(func,goodsType)"
	if bytes.Contains(out, []byte(refreshAnchor)) {
		out = bytes.Replace(out, []byte(refreshAnchor), []byte(refreshAnchor+"\n\tffStoreDiag(\"REFRESH goodsType=\"..tostring(goodsType))"), 1)
	}
	const callbackAnchor = "HttpManagerEx:getStoreData(function(status, errcode, errmsg, data, isEncrypted)"
	if bytes.Contains(out, []byte(callbackAnchor)) {
		out = bytes.Replace(out, []byte(callbackAnchor), []byte(callbackAnchor+"\n\t\t\t\t\t\tffStoreDiag(\"CB status=\"..tostring(status)..\" err=\"..tostring(errcode)..\" dataType=\"..tostring(type(data))..\" st=\"..tostring(data and data.status)..\" listType=\"..tostring(data and type(data.list)))"), 1)
	}
	marker := []byte("return StoreLayer")
	if idx := bytes.LastIndex(out, marker); idx >= 0 {
		patched := make([]byte, 0, len(out)+len(storeDiagnosticPatch)+16)
		patched = append(patched, out[:idx]...)
		patched = append(patched, []byte(storeDiagnosticPatch)...)
		patched = append(patched, marker...)
		out = patched
	} else {
		out = append(out, []byte(storeDiagnosticPatch)...)
	}
	return os.WriteFile(path, out, 0o644)
}

func decryptJHHU02(raw, key, iv []byte) ([]byte, error) {
	trimmed := bytes.TrimSpace(raw)
	if !bytes.HasPrefix(trimmed, []byte("4a4848553032")) {
		return nil, fmt.Errorf("not JHHU02")
	}
	return protocol.DecryptContainer(trimmed, "JHHU02", key, iv)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "clientoverlay:", err)
	os.Exit(1)
}

const gmSettingsPatch = `
-- ff-go-backend single-player extension: expose the official GM/test tools
-- from Settings -> Options.
local __ffOrigSetupInit = SetupUI.init
function SetupUI:init()
	__ffOrigSetupInit(self)
	ffInstallGMOption(self)
end

function ffInstallGMOption(setup)
	if setup.__ffGMOptionInstalled then
		return
	end
	setup.__ffGMOptionInstalled = true
	if not setup.Button_Property_Back then
		return
	end
	local gm = setup.Button_Property_Back:clone()
	gm:setName("Button_GM")
	gm:setTag(99001)
	gm:setTouchEnabled(true)
	gm:setVisible(true)
	Helper:convertUI(gm)
	if gm.Text_Property_Back then
		gm.Text_Property_Back:setName("Text_GM")
		gm.Text_Property_Back:setString("调试模式")
	end
	setup.Steup_panel_Property:addChild(gm)
	setup.Button_GM = gm
	gm:releaseFunc(function()
		Audio:playEffect("xiaoAnNiu")
		local GMLayer = require("app.views.layer.DebugLayer.TestLayer")
		local layer = GMLayer:getInstance()
		if layer then
			layer:showLayer()
			layer:maxZ()
		end
	end)
	local rows = {}
	for _, name in ipairs({"Button_Voice", "Button_gonggao_history", "Button_Property", "Button_Mian_Da_Rao", "Button_Binding_Mail"}) do
		local button = setup[name]
		if button and button.isVisible and button:isVisible() then
			table.insert(rows, button)
		end
	end
	table.insert(rows, gm)
	table.insert(rows, setup.Button_Property_Back)
	local panelSize = setup.Steup_panel_Property:getContentSize()
	local panelWidth = panelSize.width
	if not panelWidth or panelWidth <= 0 then
		panelWidth = 614
	end
	local panelHeight = panelSize.height
	if not panelHeight or panelHeight <= 0 then
		panelHeight = 1042
	end
	local count = #rows
	local buttonHeight = 118
	local topMargin = 64
	local bottomMargin = 64
	local usableHeight = math.max(buttonHeight * count, panelHeight - topMargin - bottomMargin)
	local step = buttonHeight
	if count > 1 then
		step = (usableHeight - buttonHeight) / (count - 1)
	end
	local topY = panelHeight - topMargin - buttonHeight / 2
	local x = setup.Button_Property_Back:getPositionX()
	for i, button in ipairs(rows) do
		button:setPosition(x, topY - (i - 1) * step)
	end
	setup.Steup_panel_Property:setVisible(false)
end
`

const payLayerLocalGrant = `                                    if data and data.mock_unlock then
                                        local ybNum = buyYuanBaoInfo.real_yuanbao
                                        if tonumber(ybNum) and tonumber(ybNum) > 0 then
                                            PopText("充值成功，元宝 + " .. tostring(ybNum))
                                        else
                                            PopText("充值成功：" .. tostring(product.name))
                                        end
                                        self.Is_Click = false
                                        HttpManagerEx:getYuanBao(function(status, errcode, errmsg, data)
                                            if status == 200 and errcode == 0 then
                                                User:setRoleAttr("yuanbao", data.yuanbao)
                                            end
                                        end)
                                        self:initProducts(function() self.Is_Click = false end)
                                        return
                                    end
`
const storeDiagnosticPatch = `
function ffStoreDiag(msg)
	local ok = pcall(function()
		local f = cc.FileUtils:getInstance()
		local p = f:getWritablePath() .. "ff_store_diag.txt"
		local old = f:getStringFromFile(p)
		if old == nil or old == "" then old = "" end
		f:writeStringToFile(tostring(old) .. tostring(msg) .. "\\n", p)
	end)
	if not ok then
		PopText("DIAG " .. tostring(msg))
	end
end
do
	local function ffWrap(name)
		local orig = StoreLayer[name]
		if not orig then return end
		StoreLayer[name] = function(self, ...)
			local args = {...}
			local result = {pcall(function() return orig(self, unpack(args)) end)}
			if not result[1] then
				PopText(name .. " ERR: " .. tostring(result[2]))
			end
			return unpack(result, 2)
		end
	end
	for _, name in ipairs({"setViewList", "createOneType", "setPanelMingShi", "setButtonYaShi", "setPanelViewingHall", "createPanelItem", "updateItemStatus"}) do
		ffWrap(name)
	end
	if HttpManagerEx and HttpManagerEx.getStoreData then
		local origGetStoreData = HttpManagerEx.getStoreData
		function HttpManagerEx:getStoreData(cb, ...)
			local args = {...}
			return origGetStoreData(self, function(status, errcode, errmsg, data, isEncrypted)
				local ok, err = xpcall(function()
					return cb(status, errcode, errmsg, data, isEncrypted)
				end, function(e) return debug.traceback(tostring(e), 2) end)
				if not ok then
					ffStoreDiag("CB ERROR: " .. tostring(err))
					PopText("STORE CB ERR: " .. tostring(err))
				end
			end, unpack(args))
		end
	end
end
`
