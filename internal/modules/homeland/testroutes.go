package homeland

import (
	"context"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// AddDailyLoyal implements the GET /test_add_loyal backdoor: it applies
// Employee::addDailyLoyal to every servant. A person whose last_add_date is
// missing starts counting today; afterwards each elapsed calendar day adds
// speedZhongCheng to defaultZhongCheng (capped at 4000) and updates traits when
// the fidelity level rises, like Employee::updateAttrAndLoyal(type 1).
func (s *Service) AddDailyLoyal(ctx context.Context, accountID string, userID int64) ([]any, error) {
	today := s.today()
	now := s.nowUnix()
	var rows []any
	err := s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		rows = make([]any, 0, len(st.Employees))
		for _, employee := range st.Employees {
			last := strings.TrimSpace(empString(employee, "last_add_date"))
			days := int64(0)
			if last != "" {
				if parsed, err := time.ParseInLocation("2006-01-02", last, s.now().Location()); err == nil {
					days = dateDaysBetween(parsed.Unix(), now)
				}
			}
			if days > 0 {
				old := empInt(employee, "defaultZhongCheng")
				speed := empInt(employee, "speedZhongCheng")
				if speed <= 0 {
					speed = 1
				}
				grow := old + days*speed
				if grow > zhongChengMax {
					grow = zhongChengMax
				}
				if grow > old {
					employee["defaultZhongCheng"] = grow
					if fidelityLevel(float64(grow)) > fidelityLevel(float64(old)) {
						s.growTraits(employee)
					}
				}
			}
			employee["last_add_date"] = today
			rows = append(rows, map[string]any{
				"rwId":              empString(employee, "rwId"),
				"objId":             empString(employee, "objId"),
				"mid":               empString(employee, "mid"),
				"name":              empString(employee, "name"),
				"jobType":           empString(employee, "jobType"),
				"defaultZhongCheng": empInt(employee, "defaultZhongCheng"),
				"speedZhongCheng":   empInt(employee, "speedZhongCheng"),
				"last_add_date":     today,
				"trait1":            empString(employee, "trait1"),
				"trait2":            empString(employee, "trait2"),
				"trait3":            empString(employee, "trait3"),
			})
		}
		st.bumpVer()
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// growTraits fills the empty trait slots after a fidelity level-up, mirroring
// the trait unlock branch of Employee::updateAttrAndLoyal.
func (s *Service) growTraits(employee map[string]any) {
	for _, id := range s.rollTraits(float64(empInt(employee, "traitVal")), empString(employee, "jobType")) {
		if id == "" {
			continue
		}
		for slot := 1; slot <= 3; slot++ {
			key := "trait" + itoa(slot)
			if empString(employee, key) == "" {
				employee[key] = id
				break
			}
		}
	}
}

// InheritAffair implements GET /test_inherit_affair. The official test method
// hands uid 1006's affairs, user maps, lands and homeland options to 2333; a
// role-document server already owns its homes, so only the affair owner and
// sender ids can be transferred here.
func (s *Service) InheritAffair(ctx context.Context, accountID string, userID int64) (any, error) {
	err := s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		for _, home := range st.Homes {
			if home == nil {
				continue
			}
			for _, row := range home.Affairs {
				if row == nil {
					continue
				}
				if row.UserID == "1006" {
					row.UserID = "2333"
				}
				if row.FromID == "1006" {
					row.FromID = "2333"
				}
			}
		}
		st.bumpVer()
		return nil
	})
	if err != nil {
		return nil, err
	}
	return nil, nil
}

// InheritYinpiao implements GET /test_inherit_yinpiao. The official method
// only renames the daily exchange counters and the produced-total option;
// exchange_yinpiao lives in the economy domain and the role's yinpiao balance
// already follows the role save, so this test route has nothing to move.
func (s *Service) InheritYinpiao(_ context.Context, _ string, _ int64) (any, error) {
	return nil, nil
}
