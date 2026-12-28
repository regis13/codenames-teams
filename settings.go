package main

import (
	"errors"
	"slices"
)

const (
	minSide, maxSide = 3, 8
	maxSeconds       = 1800
	maxSets          = 30
	maxOwnWords      = 2000
	maxOwnText       = 40000
)

// Settings of a room. The host changes them between the games.
type Settings struct {
	Kind        string   `json:"kind"` // words, pictures
	Sets        []string `json:"sets"`
	Levels      []string `json:"levels"`   // of the sets that have levels
	Mix         string   `json:"mix"`      // natural, easier, even, harder: the shares of the levels
	Themes      bool     `json:"themes"`   // few cards of one theme on a field
	NoAdult     bool     `json:"noAdult"`  // without the words that have the mark 18+
	OwnWords    string   `json:"ownWords"` // one per line; used with kind "words" when it is not empty
	Rows        int      `json:"rows"`
	Cols        int      `json:"cols"`
	AutoCards   bool     `json:"autoCards"`
	Base        int      `json:"base"`  // cards of each team
	Extra       int      `json:"extra"` // more cards for the first team
	Black       int      `json:"black"`
	HintMode    string   `json:"hintMode"` // word, text
	Limit       bool     `json:"limit"`    // number + 1 guesses
	Timer       bool     `json:"timer"`
	FirstTime   int      `json:"firstTime"` // seconds, 0 = no limit
	CaptainTime int      `json:"captainTime"`
	TeamTime    int      `json:"teamTime"`
	BonusTime   int      `json:"bonusTime"`
}

func defaultSettings(lib *Library) Settings {
	s := Settings{Kind: "words", Levels: slices.Clone(levelNames), Mix: "natural", Themes: true, Rows: 5, Cols: 5, AutoCards: true, Base: 8, Extra: 1, Black: 1, HintMode: "word", Limit: true,
		Timer: true, FirstTime: 120, CaptainTime: 60, TeamTime: 60, BonusTime: 15}
	if set := lib.first("words"); set != nil {
		s.Sets = []string{set.ID}
	}
	return s
}

// cardCounts gives 9/8/1 on 5x5 and 12/11/1 on 6x6, and the same share on other fields.
func (s Settings) cardCounts() (base, extra, black int) {
	if s.AutoCards {
		return max(1, s.Rows*s.Cols*8/25), 1, 1
	}
	return s.Base, s.Extra, s.Black
}

var errSettings = errors.New("settings")

func (s *Settings) check(lib *Library) error {
	between := func(v, low, high int) bool { return v >= low && v <= high }
	if s.Kind != "words" && s.Kind != "pictures" || s.HintMode != "word" && s.HintMode != "text" ||
		!between(s.Rows, minSide, maxSide) || !between(s.Cols, minSide, maxSide) ||
		mixShares[s.Mix] == nil || len(s.Levels) == 0 || len(s.Sets) > maxSets || len(s.OwnWords) > maxOwnText {
		return errSettings
	}
	var levels []string // without repeats, the easiest first
	for _, name := range levelNames {
		if slices.Contains(s.Levels, name) {
			levels = append(levels, name)
		}
	}
	if len(levels) != len(s.Levels) {
		return errSettings
	}
	s.Levels = levels
	for _, t := range []int{s.FirstTime, s.CaptainTime, s.TeamTime, s.BonusTime} {
		if !between(t, 0, maxSeconds) {
			return errSettings
		}
	}
	base, extra, black := s.cardCounts()
	if !between(base, 1, 64) || !between(extra, 0, 64) || !between(black, 0, 64) || 2*base+extra+black > s.Rows*s.Cols {
		return errors.New("cards")
	}
	s.Sets = append(make([]string, 0, len(s.Sets)), s.Sets...) // the room does not keep a large array of the decoder
	slices.Sort(s.Sets)
	s.Sets = slices.Compact(s.Sets)
	for _, id := range s.Sets {
		if set := lib.byID[id]; set == nil || set.Kind != s.Kind {
			return errors.New("sets")
		}
	}
	if len(splitWords(s.OwnWords)) > maxOwnWords {
		return errSettings
	}
	return nil
}
