package contentmeta

import (
	"encoding/json"
	"fmt"
)

// JSON tuples are fixed-length heterogeneous arrays. Generated table types use
// these generic wrappers so callers keep position types instead of []any.

type Tuple2[A, B any] struct {
	First  A
	Second B
}

func (t *Tuple2[A, B]) UnmarshalJSON(raw []byte) error {
	parts, err := splitTuple(raw, 2)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(parts[0], &t.First); err != nil {
		return fmt.Errorf("tuple[0]: %w", err)
	}
	if err := json.Unmarshal(parts[1], &t.Second); err != nil {
		return fmt.Errorf("tuple[1]: %w", err)
	}
	return nil
}

func (t Tuple2[A, B]) MarshalJSON() ([]byte, error) {
	return json.Marshal([]any{t.First, t.Second})
}

type Tuple3[A, B, C any] struct {
	First   A
	Second  B
	Third   C
}

func (t *Tuple3[A, B, C]) UnmarshalJSON(raw []byte) error {
	parts, err := splitTuple(raw, 3)
	if err != nil {
		return err
	}
	targets := []any{&t.First, &t.Second, &t.Third}
	for i, target := range targets {
		if err := json.Unmarshal(parts[i], target); err != nil {
			return fmt.Errorf("tuple[%d]: %w", i, err)
		}
	}
	return nil
}

func (t Tuple3[A, B, C]) MarshalJSON() ([]byte, error) {
	return json.Marshal([]any{t.First, t.Second, t.Third})
}

type Tuple4[A, B, C, D any] struct {
	First  A
	Second B
	Third  C
	Fourth D
}

func (t *Tuple4[A, B, C, D]) UnmarshalJSON(raw []byte) error {
	parts, err := splitTuple(raw, 4)
	if err != nil {
		return err
	}
	targets := []any{&t.First, &t.Second, &t.Third, &t.Fourth}
	for i, target := range targets {
		if err := json.Unmarshal(parts[i], target); err != nil {
			return fmt.Errorf("tuple[%d]: %w", i, err)
		}
	}
	return nil
}

func (t Tuple4[A, B, C, D]) MarshalJSON() ([]byte, error) {
	return json.Marshal([]any{t.First, t.Second, t.Third, t.Fourth})
}

type Tuple5[A, B, C, D, E any] struct {
	First  A
	Second B
	Third  C
	Fourth D
	Fifth  E
}

func (t *Tuple5[A, B, C, D, E]) UnmarshalJSON(raw []byte) error {
	parts, err := splitTuple(raw, 5)
	if err != nil {
		return err
	}
	targets := []any{&t.First, &t.Second, &t.Third, &t.Fourth, &t.Fifth}
	for i, target := range targets {
		if err := json.Unmarshal(parts[i], target); err != nil {
			return fmt.Errorf("tuple[%d]: %w", i, err)
		}
	}
	return nil
}

func (t Tuple5[A, B, C, D, E]) MarshalJSON() ([]byte, error) {
	return json.Marshal([]any{t.First, t.Second, t.Third, t.Fourth, t.Fifth})
}

type Tuple6[A, B, C, D, E, F any] struct {
	First  A
	Second B
	Third  C
	Fourth D
	Fifth  E
	Sixth  F
}

func (t *Tuple6[A, B, C, D, E, F]) UnmarshalJSON(raw []byte) error {
	parts, err := splitTuple(raw, 6)
	if err != nil {
		return err
	}
	targets := []any{&t.First, &t.Second, &t.Third, &t.Fourth, &t.Fifth, &t.Sixth}
	for i, target := range targets {
		if err := json.Unmarshal(parts[i], target); err != nil {
			return fmt.Errorf("tuple[%d]: %w", i, err)
		}
	}
	return nil
}

func (t Tuple6[A, B, C, D, E, F]) MarshalJSON() ([]byte, error) {
	return json.Marshal([]any{t.First, t.Second, t.Third, t.Fourth, t.Fifth, t.Sixth})
}

func splitTuple(raw []byte, want int) ([]json.RawMessage, error) {
	var parts []json.RawMessage
	if err := json.Unmarshal(raw, &parts); err != nil {
		return nil, err
	}
	if len(parts) != want {
		return nil, fmt.Errorf("got %d tuple elements, want %d", len(parts), want)
	}
	return parts, nil
}
