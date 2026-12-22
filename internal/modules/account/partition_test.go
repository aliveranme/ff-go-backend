package account

import "testing"

func TestMigratePackageRejectsUnknownEmail(t *testing.T) {
	env := newExtraEnv(t)
	for _, path := range []string{"/api/v5/migrate_to_new_package", "/api/v5/migrate_to_new_package2"} {
		invalid := env.call("POST", path, "acct-migrate", 1, map[string]any{
			"email": "not-an-email", "verify_code": 1234,
		})
		if code, _ := invalid["errcode"].(float64); int(code) == 0 {
			t.Fatalf("%s invalid email accepted: %v", path, invalid)
		}
		missing := env.call("POST", path, "acct-migrate", 1, map[string]any{
			"email": "user@example.com", "verify_code": 1234,
		})
		if code, _ := missing["errcode"].(float64); int(code) == 0 {
			t.Fatalf("%s unknown email accepted: %v", path, missing)
		}
	}
}
