package main

import (
	"errors"
	"math/rand/v2"
	"slices"
	"strings"
	"time"
	"unicode"
)

// The rules of one game. No I/O and no clock: every call gets the present time, so the tests do not wait.

type Color string

const (
	Red     Color = "red"
	Blue    Color = "blue"
	Neutral Color = "neutral"
	Black   Color = "black"
)

func (c Color) other() Color {
	if c == Red {
		return Blue
	}
	return Red
}

const (
	pickDelay = 1500 * time.Millisecond // time to change the mind after the whole team agrees
	passPick  = -1                      // the pick "end the turn"
	noLimit   = -1
	maxHint   = 60
	maxNumber = 9
	maxLog    = 200 // events of the history; more than any normal game has
)

type Card struct {
	Text  string `json:"text,omitempty"`
	Image string `json:"image,omitempty"`
	Color Color  `json:"color,omitempty"`
	Open  bool   `json:"open,omitempty"`
}

type Hint struct {
	Text   string `json:"text"`
	Number int    `json:"number"` // noLimit = ∞
}

// Event is one line of the game history. Kinds: hint, open, pass, limit, time, skip, win.
type Event struct {
	Kind  string `json:"kind"`
	Team  Color  `json:"team"`
	Hint  *Hint  `json:"hint,omitempty"`
	Card  int    `json:"card"`
	Color Color  `json:"color,omitempty"`
	By    string `json:"by,omitempty"`
}

type pending struct {
	target int
	at     time.Time
}

type Game struct {
	cards       []Card
	left        map[Color]int
	turn, first Color
	hint        *Hint // nil: the captain thinks
	guesses     int   // guesses left, noLimit = no limit
	picks       map[string]int
	pending     *pending
	deadline    time.Time // zero = no limit
	pausedAt    time.Time // zero = not paused
	winner      Color
	log         []Event         // the last maxLog events
	events      int             // number of all events
	saw         map[string]bool // browsers (tokens) that saw the key can not guess in this game
	set         Settings
}

var (
	errPhase  = errors.New("phase")
	errTurn   = errors.New("turn")
	errHint   = errors.New("hint")
	errOnCard = errors.New("hint-on-card")
	errNumber = errors.New("number")
	errCard   = errors.New("card")
)

func newGame(set Settings, faces []Card, now time.Time) *Game {
	g := &Game{cards: faces, first: Red, picks: map[string]int{}, saw: map[string]bool{}, set: set}
	if rand.IntN(2) == 0 {
		g.first = Blue
	}
	g.turn = g.first
	base, extra, black := set.cardCounts()
	g.left = map[Color]int{g.first: base + extra, g.first.other(): base}
	colors := make([]Color, 0, len(faces))
	for range base + extra {
		colors = append(colors, g.first)
	}
	for range base {
		colors = append(colors, g.first.other())
	}
	for range black {
		colors = append(colors, Black)
	}
	for len(colors) < len(faces) {
		colors = append(colors, Neutral)
	}
	rand.Shuffle(len(colors), func(i, j int) { colors[i], colors[j] = colors[j], colors[i] })
	for i := range g.cards {
		g.cards[i].Color, g.cards[i].Open = colors[i], false
	}
	g.startClock(now, set.FirstTime)
	return g
}

func (g *Game) over() bool   { return g.winner != "" }
func (g *Game) paused() bool { return !g.pausedAt.IsZero() }

func (g *Game) startClock(now time.Time, seconds int) {
	g.deadline = time.Time{}
	if g.set.Timer && seconds > 0 {
		g.deadline = now.Add(time.Duration(seconds) * time.Second)
	}
}

func (g *Game) setPause(on bool, now time.Time) {
	if g.over() || on == g.paused() {
		return
	}
	if on {
		g.pausedAt, g.pending = now, nil
		return
	}
	if !g.deadline.IsZero() {
		g.deadline = g.deadline.Add(now.Sub(g.pausedAt))
	}
	g.pausedAt = time.Time{}
}

func (g *Game) add(e Event) {
	g.events++
	g.log = append(g.log, e)
	if n := len(g.log) - maxLog; n > 0 {
		g.log = slices.Delete(g.log, 0, n)
	}
}

// clean makes one line of a text and removes invisible characters. It keeps the joiner in emoji.
func clean(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(c rune) rune {
		if unicode.IsControl(c) && !unicode.IsSpace(c) || unicode.Is(unicode.Cf, c) && c != '\u200d' {
			return -1
		}
		return c
	}, s)), " ")
}

var composed = strings.NewReplacer("ё", "е", "е\u0308", "е", "и\u0306", "й", "і\u0308", "ї", "у\u0306", "ў")

// normalize gives the form in which words are compared: no case, accents, apostrophes or invisible characters, ё = е.
func normalize(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		switch r {
		case '\'', '’', 'ʼ', '`', '\u115f', '\u1160', '\u2800', '\u3164', '\uffa0':
			return -1
		}
		if unicode.In(r, unicode.Cf, unicode.Mn) {
			return -1
		}
		return r
	}, composed.Replace(strings.ToLower(clean(s))))), " ")
}

func isSeparator(r rune) bool { return strings.ContainsRune(" ,.;:!?\"«»()/", r) }

func (g *Game) giveHint(team Color, text string, number int, by string, now time.Time) error {
	if g.over() || g.paused() || g.hint != nil {
		return errPhase
	}
	if team != g.turn {
		return errTurn
	}
	text = clean(text)
	if normalize(text) == "" || len([]rune(text)) > maxHint {
		return errHint
	}
	if g.set.HintMode == "word" && strings.ContainsFunc(text, isSeparator) {
		return errHint
	}
	if number != noLimit && (number < 0 || number > maxNumber) {
		return errNumber
	}
	whole := normalize(text)
	parts := strings.FieldsFunc(whole, isSeparator)
	for _, c := range g.cards {
		if w := normalize(c.Text); w != "" && !c.Open && (w == whole || slices.Contains(parts, w)) {
			return errOnCard
		}
	}
	g.hint = &Hint{strings.Clone(text), number}
	g.guesses = noLimit
	if g.set.Limit && number > 0 {
		g.guesses = number + 1
	}
	g.add(Event{Kind: "hint", Team: team, Hint: g.hint, Card: -1, By: by})
	g.picks = map[string]int{}
	g.startClock(now, g.set.TeamTime)
	return nil
}

// pick selects a card (or passPick) for one player; the same pick again removes it.
func (g *Game) pick(player string, team Color, target int) error {
	if g.over() || g.paused() || g.hint == nil {
		return errPhase
	}
	if team != g.turn {
		return errTurn
	}
	if target != passPick && (target < 0 || target >= len(g.cards) || g.cards[target].Open) {
		return errCard
	}
	if old, ok := g.picks[player]; ok && old == target {
		delete(g.picks, player)
	} else {
		g.picks[player] = target
	}
	return nil
}

// agree looks at the picks of the present guessers and starts or stops the countdown.
func (g *Game) agree(guessers []string, now time.Time) {
	if g.over() || g.paused() || g.hint == nil {
		g.pending = nil
		return
	}
	for p := range g.picks {
		if !slices.Contains(guessers, p) {
			delete(g.picks, p)
		}
	}
	if len(guessers) == 0 || len(g.picks) != len(guessers) {
		g.pending = nil
		return
	}
	target := g.picks[guessers[0]]
	for _, t := range g.picks {
		if t != target {
			g.pending = nil
			return
		}
	}
	if g.pending == nil || g.pending.target != target {
		g.pending = nil
		if g.deadline.IsZero() || now.Before(g.deadline) { // after the end of the time no new countdown starts
			g.pending = &pending{target, now.Add(pickDelay)}
		}
	}
}

// advance does what the clock makes necessary. It reports whether something changed.
func (g *Game) advance(now time.Time) bool {
	if g.over() || g.paused() {
		return false
	}
	if g.pending != nil {
		if now.Before(g.pending.at) {
			return false // an agreed card opens also when the time ends during the countdown
		}
		target := g.pending.target
		g.pending, g.picks = nil, map[string]int{}
		if target == passPick {
			g.endTurn("pass", now)
		} else {
			g.open(target, now)
		}
		return true
	}
	if !g.deadline.IsZero() && !now.Before(g.deadline) {
		g.endTurn("time", now)
		return true
	}
	return false
}

// next is the time at which advance must run again (zero = never).
func (g *Game) next() time.Time {
	if g.over() || g.paused() {
		return time.Time{}
	}
	if g.pending != nil {
		return g.pending.at
	}
	return g.deadline
}

func (g *Game) open(i int, now time.Time) {
	c := &g.cards[i]
	c.Open = true
	g.add(Event{Kind: "open", Team: g.turn, Card: i, Color: c.Color})
	if c.Color == Black {
		g.win(g.turn.other())
		return
	}
	if c.Color != Neutral {
		g.left[c.Color]--
		if g.left[c.Color] == 0 {
			g.win(c.Color)
			return
		}
	}
	if c.Color != g.turn {
		g.endTurn("", now)
		return
	}
	if g.guesses != noLimit {
		g.guesses--
		if g.guesses == 0 {
			g.endTurn("limit", now)
			return
		}
	}
	if !g.deadline.IsZero() {
		g.deadline = g.deadline.Add(time.Duration(g.set.BonusTime) * time.Second)
	}
}

func (g *Game) win(team Color) {
	g.winner = team
	g.deadline, g.pending, g.hint = time.Time{}, nil, nil
	g.picks = map[string]int{}
	g.add(Event{Kind: "win", Team: team, Card: -1})
}

// endTurn gives the turn to the other team. An empty reason is not written: the opened card explains it.
func (g *Game) endTurn(reason string, now time.Time) {
	if reason != "" {
		g.add(Event{Kind: reason, Team: g.turn, Card: -1})
	}
	g.turn = g.turn.other()
	g.hint, g.pending, g.guesses = nil, nil, 0
	g.picks = map[string]int{}
	g.startClock(now, g.set.CaptainTime)
}
