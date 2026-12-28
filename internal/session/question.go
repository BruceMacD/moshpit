package session

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// A question set belongs to one live turn. Only the harness knows its native
// request IDs and how to map option indices back to provider values.
type QuestionSet struct {
	ID        int
	Questions []Question
}

type Question struct {
	Header, Text string
	Options      []Option `json:",omitempty"`
	Multiple     bool     `json:",omitempty"`
	AllowOther   bool     `json:",omitempty"`
	Optional     bool     `json:",omitempty"`
	Placeholder  string   `json:",omitempty"`
	Prefill      string   `json:",omitempty"`
	Selected     []int    `json:",omitempty"`
	Number       string   `json:",omitempty"` // "integer" or "number" for numeric fields.
	Min, Max     *float64 `json:",omitempty"` // Numeric value, character count or selection count.
}

type Option struct {
	Label, Description string
}

// Answers are in question order. An empty answer list skips the whole request.
type Answer struct {
	Selected []int  `json:",omitempty"`
	Text     string `json:",omitempty"`
}

func (q Question) Validate(a Answer) error {
	n := len(a.Selected)
	for i, index := range a.Selected {
		if index < 0 || index >= len(q.Options) || i > 0 && a.Selected[i-1] >= index {
			return errors.New("invalid option selection")
		}
	}
	if a.Text != "" {
		if len(q.Options) != 0 && !q.AllowOther {
			return errors.New("choose a listed option")
		}
		if strings.TrimSpace(a.Text) == "" {
			return errors.New("enter an answer")
		}
		n++
	}
	if n == 0 {
		if q.Optional {
			return nil
		}
		if len(q.Options) > 0 {
			return errors.New("choose an option")
		}
		return errors.New("enter an answer")
	}
	if n > 1 && !q.Multiple {
		return errors.New("choose only one option")
	}
	value, unit := float64(n), "options"
	switch {
	case q.Number != "":
		num, err := strconv.ParseFloat(strings.TrimSpace(a.Text), 64)
		if err != nil || math.IsNaN(num) || math.IsInf(num, 0) {
			return errors.New("enter a number")
		}
		if q.Number == "integer" && math.Trunc(num) != num {
			return errors.New("enter a whole number")
		}
		value, unit = num, "value"
	case len(q.Options) == 0:
		value, unit = float64(utf8.RuneCountInString(a.Text)), "characters"
	}
	if q.Min != nil && value < *q.Min {
		return fmt.Errorf("minimum %s is %g", unit, *q.Min)
	}
	if q.Max != nil && value > *q.Max {
		return fmt.Errorf("maximum %s is %g", unit, *q.Max)
	}
	return nil
}

func (q Question) Labels(a Answer) []string {
	values := make([]string, 0, len(a.Selected)+1)
	for _, index := range a.Selected {
		values = append(values, q.Options[index].Label)
	}
	if a.Text != "" {
		values = append(values, a.Text)
	}
	return values
}
