package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTasksystemConfigPartialCheck(t *testing.T) {
	base := filepath.Join("..", "..", "template", "src", "game-server-109", "fzjh.android.app.production", "res")
	files := map[string][]byte{}
	for _, rel := range []string{
		"activity/limitedTimeActivity.json",
		"activity/limitedTimeExperience.json",
		"activity/limitedTimeGfit.json",
		"activity/limitedTimeGfitPZ.json",
	} {
		raw, err := os.ReadFile(filepath.Join(base, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		files["backend/"+rel] = raw
	}
	if err := checkTasksystemConfigPartial(filepath.Join("..", ".."), files); err != nil {
		t.Fatal(err)
	}
}
