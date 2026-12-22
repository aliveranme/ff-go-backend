package anniversary

import (
	"encoding/json"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

type cyclicState struct {
	Claimed    int `json:"claimed"`
	Claimable  int `json:"claimable"`
	Accumulate int `json:"accumulate"`
}

type state struct {
	Days       int            `json:"days"`
	Today      string         `json:"today"`
	Cyclic     cyclicState    `json:"cyclic"`
	Cumulative map[string]int `json:"cumulative"`
}

func loadState(role *roledata.Role) state {
	var st state
	if raw := role.String(stateKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &st)
	}
	if st.Cumulative == nil {
		st.Cumulative = map[string]int{}
	}
	return st
}

func saveState(role *roledata.Role, st state) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	role.SetString(stateKey, string(raw))
	return nil
}
