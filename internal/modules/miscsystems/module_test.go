package miscsystems

import (
	"testing"

	"aliveranme.io/ff-go-backend/internal/officialapi"
)

func TestOfficialPatternsExistInOfficialInventory(t *testing.T) {
	patterns := new(Module).OfficialPatterns()
	if len(patterns) != 32 {
		t.Fatalf("OfficialPatterns() = %d, want 32", len(patterns))
	}
	known := make(map[string]struct{}, len(officialapi.Routes)*2)
	for _, route := range officialapi.Routes {
		for _, pattern := range route.Patterns {
			known[officialapi.Key(route.Method, pattern)] = struct{}{}
		}
	}
	for _, pattern := range patterns {
		if _, ok := known[pattern]; !ok {
			t.Fatalf("pattern %q not in official route inventory", pattern)
		}
	}
}

func TestSkippedArchiveDeviceRoutesAreNotRegistered(t *testing.T) {
	patterns := new(Module).OfficialPatterns()
	for _, pattern := range patterns {
		switch pattern {
		case "POST /api/v5/login_device", "POST /api/v5/logout_device":
			t.Fatalf("archive-owned route %q must not be registered by miscsystems", pattern)
		}
	}
}
