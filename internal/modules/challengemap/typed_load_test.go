package challengemap

import (
	"encoding/json"
	"testing"
)

func TestDecodeMapsTypedPayloadShapes(t *testing.T) {
	raw := []byte(`{
		"withArray": {
			"id": "withArray", "name": "阵列", "type": 2, "level": 1, "strain": 0,
			"section": [7, 2], "expend": [["zongheng", 1]], "awardId": "a1", "cleanId": "",
			"rsesources": [], "sign": null, "startTime": "2024010100", "endTime": "2024010200",
			"activity": 5, "daily": 2,
			"notcleaningtime": ["20240101000000", "20240102000000"]
		},
		"absentFields": {
			"id": "absentFields", "name": "缺省", "type": 1, "level": 0, "strain": 0,
			"section": [], "awardId": "", "cleanId": "", "rsesources": [],
			"startTime": "", "endTime": "", "activity": 0, "daily": 0
		}
	}`)
	decoded, err := decodeMapsTyped(raw)
	if err != nil {
		t.Fatalf("decodeMapsTyped() error = %v", err)
	}
	withArray := decoded["withArray"]
	if string(withArray.Expend) != `[["zongheng", 1]]` {
		t.Fatalf("Expend raw = %s", withArray.Expend)
	}
	if string(withArray.Sign) != "null" {
		t.Fatalf("Sign raw = %s, want explicit null", withArray.Sign)
	}
	start, end, ok := withArray.nonSweepWindow()
	if !ok || start.IsZero() || end.IsZero() {
		t.Fatalf("nonSweepWindow() = %v, %v, %v", start, end, ok)
	}

	absent := decoded["absentFields"]
	if len(absent.Expend) != 0 || len(absent.Sign) != 0 || len(absent.NotCleaningRaw) != 0 {
		t.Fatalf("absent payloads should stay nil: expend=%q sign=%q notcleaning=%q",
			absent.Expend, absent.Sign, absent.NotCleaningRaw)
	}
	if _, _, ok := absent.nonSweepWindow(); ok {
		t.Fatal("absent notcleaningtime should not produce a window")
	}
}

func TestDecodeMapsTypedExpendObject(t *testing.T) {
	raw := []byte(`{"mapObj":{"id":"mapObj","name":"对象","type":1,"level":0,"strain":0,
		"section":[],"expend":{},"awardId":"","cleanId":"","rsesources":[],"sign":{},
		"startTime":"","endTime":"","activity":0,"daily":0,"notcleaningtime":{}}}`)
	decoded, err := decodeMapsTyped(raw)
	if err != nil {
		t.Fatalf("decodeMapsTyped() error = %v", err)
	}
	row := decoded["mapObj"]
	if string(row.Expend) != "{}" || string(row.Sign) != "{}" || string(row.NotCleaningRaw) != "{}" {
		t.Fatalf("unexpected raw payloads: %q %q %q", row.Expend, row.Sign, row.NotCleaningRaw)
	}
	if got := row.ExpendPayload(); got == nil {
		t.Fatal("ExpendPayload() returned nil")
	} else if encoded, _ := json.Marshal(got); string(encoded) != "{}" {
		t.Fatalf("ExpendPayload() = %s", encoded)
	}
}
