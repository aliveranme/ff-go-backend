package saves

import (
	"encoding/json"
	"testing"
)

func TestMergeServerFieldsProtectsModuleState(t *testing.T) {
	stored := []byte(`{"name":"stored","_hangup":"server-hangup","_shop":"server-shop","_activity":"server-activity","isChangeName":true,"gongxiandian":2340,"gbpoint":71950,"canghuangling":500,"dreamCoins":120,"dreamYiYu":30,"ningshendan":4,"wakingPoint":9,"maxFloor":12,"amartial":80,"skillUpItem01":3,"skillUpItem24":1,"money":800,"yinpiao":120,"meiyu":5,"zongheng":7,"spcl":900,"zhounianqin_jf":60,"zhounianqin_cz":30,"officialType":1,"officialAchievement":200,"examFlag":1,"examPoint":80}`)
	uploaded := []byte(`{"name":"client","_hangup":"forged","_shop":"forged","_activity":"forged","_lucky":"forged","isChangeName":false,"gongxiandian":0,"gbpoint":0,"canghuangling":0,"dreamCoins":0,"dreamYiYu":0,"ningshendan":0,"wakingPoint":0,"maxFloor":0,"amartial":100,"skillUpItem01":5,"skillUpItem24":2,"extra":1,"money":99999,"yinpiao":0,"meiyu":0,"zongheng":0,"spcl":0,"zhounianqin_jf":0,"zhounianqin_cz":0,"officialType":0,"officialAchievement":0,"examFlag":0,"examPoint":0}`)

	doc, err := decodeRoleDocument(uploaded)
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.mergeServerFields(stored); err != nil {
		t.Fatal(err)
	}
	encoded, err := doc.encode()
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["name"] != "client" {
		t.Fatalf("client field was lost: %v", fields)
	}
	if fields["_hangup"] != "server-hangup" || fields["_shop"] != "server-shop" || fields["_activity"] != "server-activity" {
		t.Fatalf("server fields were not preserved: %v", fields)
	}
	if _, ok := fields["_lucky"]; ok {
		t.Fatalf("client injected a server-only field: %v", fields)
	}
	if fields["isChangeName"] != true {
		t.Fatalf("server isChangeName was overwritten: %v", fields)
	}
	if fields["gongxiandian"] != float64(2340) || fields["gbpoint"] != float64(71950) || fields["canghuangling"] != float64(500) {
		t.Fatalf("server currencies were overwritten by stale client save: %v", fields)
	}
	if fields["dreamCoins"] != float64(120) || fields["dreamYiYu"] != float64(30) || fields["ningshendan"] != float64(4) {
		t.Fatalf("dream/zhao currencies were overwritten by stale client save: %v", fields)
	}
	if fields["wakingPoint"] != float64(9) || fields["maxFloor"] != float64(12) {
		t.Fatalf("waking progress was overwritten by stale client save: %v", fields)
	}
	if fields["amartial"] != float64(80) || fields["skillUpItem01"] != float64(3) || fields["skillUpItem24"] != float64(1) {
		t.Fatalf("shenbing breakthrough currencies were overwritten by stale client save: %v", fields)
	}
	for key, want := range map[string]float64{
		"money": 800, "yinpiao": 120, "meiyu": 5, "zongheng": 7, "spcl": 900,
		"zhounianqin_jf": 60, "zhounianqin_cz": 30,
		"officialType": 1, "officialAchievement": 200, "examFlag": 1, "examPoint": 80,
	} {
		if fields[key] != want {
			t.Fatalf("%s = %v, want %v (server-owned currency/official field rolled back)", key, fields[key], want)
		}
	}
	if fields["extra"] != float64(1) {
		t.Fatalf("extra field = %v", fields["extra"])
	}
}

func TestMergeHomelandBindingPreservesServerPlot(t *testing.T) {
	stored := []byte(`{"userid":1,"Homeland":{"fq":{"dpId":"suzhou064","location":"苏州城西虎丘巷1号","isbind":"Y","status":1,"mid":"1001","fqId":"yangzhou001","name":"听雨轩"},"dq":["old"]}}`)
	uploaded := []byte(`{"userid":1,"Homeland":{"fq":{"dpId":"","location":"扬州城外","isbind":"N","status":0,"mid":"1001","fqId":"yangzhou001","name":"旧名"},"dq":[],"plant":["p1"]}}`)
	doc, err := decodeRoleDocument(uploaded)
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.mergeServerFields(stored); err != nil {
		t.Fatal(err)
	}
	encoded, err := doc.encode()
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatal(err)
	}
	homeland, _ := fields["Homeland"].(map[string]any)
	if homeland["plant"] == nil {
		t.Fatalf("client-only Homeland field was lost: %v", homeland)
	}
	fq, _ := homeland["fq"].(map[string]any)
	if fq["dpId"] != "suzhou064" || fq["isbind"] != "Y" || fq["status"] != float64(1) || fq["location"] != "苏州城西虎丘巷1号" || fq["name"] != "听雨轩" {
		t.Fatalf("server-owned Homeland.fq binding was overwritten: %v", fq)
	}
}

func TestMergeInheritFlagsPreservesHomeGuideCompletion(t *testing.T) {
	stored := []byte(`{"userid":1,"_inherit_flags":{"家园引导":2,"other":1}}`)
	uploaded := []byte(`{"userid":1,"_inherit_flags":{"家园引导":0,"other":9}}`)
	doc, err := decodeRoleDocument(uploaded)
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.mergeServerFields(stored); err != nil {
		t.Fatal(err)
	}
	encoded, err := doc.encode()
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatal(err)
	}
	flags, _ := fields["_inherit_flags"].(map[string]any)
	if flags["家园引导"] != float64(2) || flags["other"] != float64(9) {
		t.Fatalf("inherit flags merge = %#v", flags)
	}
}
