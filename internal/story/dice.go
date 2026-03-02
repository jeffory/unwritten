package story

import (
	"crypto/rand"
	"fmt"
	"math/big"
)

type DiceType string

const (
	D20 DiceType = "d20"
	D12 DiceType = "d12"
	D10 DiceType = "d10"
	D8  DiceType = "d8"
	D6  DiceType = "d6"
	D4  DiceType = "d4"
)

type RollResult struct {
	DiceType       DiceType `json:"dice_type"`
	Rolls          []int    `json:"rolls"`
	Modifier       int      `json:"modifier"`
	Total          int      `json:"total"`
	IsAdvantage    bool     `json:"is_advantage"`
	IsDisadvantage bool     `json:"is_disadvantage"`
}

func Roll(d DiceType, modifier int) (*RollResult, error) {
	sides, err := getSides(d)
	if err != nil {
		return nil, err
	}

	rolls := make([]int, 1)
	for i := range rolls {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(sides)))
		if err != nil {
			return nil, err
		}
		rolls[i] = int(n.Int64()) + 1
	}

	total := rolls[0] + modifier

	return &RollResult{
		DiceType: d,
		Rolls:    rolls,
		Modifier: modifier,
		Total:    total,
	}, nil
}

func RollWithAdvantage(d DiceType, modifier int) (*RollResult, error) {
	sides, err := getSides(d)
	if err != nil {
		return nil, err
	}

	roll1, err := rand.Int(rand.Reader, big.NewInt(int64(sides)))
	if err != nil {
		return nil, err
	}
	roll2, err := rand.Int(rand.Reader, big.NewInt(int64(sides)))
	if err != nil {
		return nil, err
	}

	r1 := int(roll1.Int64()) + 1
	r2 := int(roll2.Int64()) + 1

	var chosen int
	if r1 >= r2 {
		chosen = r1
	} else {
		chosen = r2
	}

	total := chosen + modifier

	return &RollResult{
		DiceType:    d,
		Rolls:       []int{r1, r2},
		Modifier:    modifier,
		Total:       total,
		IsAdvantage: true,
	}, nil
}

func RollWithDisadvantage(d DiceType, modifier int) (*RollResult, error) {
	sides, err := getSides(d)
	if err != nil {
		return nil, err
	}

	roll1, err := rand.Int(rand.Reader, big.NewInt(int64(sides)))
	if err != nil {
		return nil, err
	}
	roll2, err := rand.Int(rand.Reader, big.NewInt(int64(sides)))
	if err != nil {
		return nil, err
	}

	r1 := int(roll1.Int64()) + 1
	r2 := int(roll2.Int64()) + 1

	var chosen int
	if r1 <= r2 {
		chosen = r1
	} else {
		chosen = r2
	}

	total := chosen + modifier

	return &RollResult{
		DiceType:       d,
		Rolls:          []int{r1, r2},
		Modifier:       modifier,
		Total:          total,
		IsDisadvantage: true,
	}, nil
}

func (r *RollResult) String() string {
	rollStr := fmt.Sprintf("%v", r.Rolls)
	if r.IsAdvantage {
		rollStr = fmt.Sprintf("(%v) using advantage", r.Rolls)
	} else if r.IsDisadvantage {
		rollStr = fmt.Sprintf("(%v) using disadvantage", r.Rolls)
	}

	if r.Modifier != 0 {
		return fmt.Sprintf("Roll: %s %s + %d = %d", r.DiceType, rollStr, r.Modifier, r.Total)
	}
	return fmt.Sprintf("Roll: %s %s = %d", r.DiceType, rollStr, r.Total)
}

func getSides(d DiceType) (int, error) {
	switch d {
	case D20:
		return 20, nil
	case D12:
		return 12, nil
	case D10:
		return 10, nil
	case D8:
		return 8, nil
	case D6:
		return 6, nil
	case D4:
		return 4, nil
	default:
		return 0, fmt.Errorf("unknown dice type: %s", d)
	}
}

func IsCriticalSuccess(roll int) bool {
	return roll == 20
}

func IsCriticalFailure(roll int) bool {
	return roll == 1
}
