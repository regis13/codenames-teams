package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func testLibrary(t *testing.T, words int) *Library {
	t.Helper()
	var b strings.Builder
	b.WriteString("# name: Test\n# lang: ru\n")
	for i := range words {
		fmt.Fprintf(&b, "слово%d\n", i)
	}
	pics := fstest.MapFS{"words/test.txt": {Data: []byte(b.String())}, "pictures/pics/set.txt": {Data: []byte("# name: Pics\n")}}
	for i := range 30 {
		pics[fmt.Sprintf("pictures/pics/%d.webp", i)] = &fstest.MapFile{Data: []byte("x")}
	}
	lib, err := loadLibrary(pics)
	if err != nil {
		t.Fatal(err)
	}
	return lib
}

// table is a room with a clock that the test moves.
type table struct {
	*testing.T
	r     *Room
	clock time.Time
	p     map[string]*Player
	c     map[string]*conn
}

func newTable(t *testing.T, change func(*Settings)) *table {
	lib := testLibrary(t, 60)
	s := defaultSettings(lib)
	s.Sets = []string{"test"}
	if change != nil {
		change(&s)
	}
	if err := s.check(lib); err != nil {
		t.Fatal(err)
	}
	x := &table{T: t, clock: time.Unix(1e9, 0), p: map[string]*Player{}, c: map[string]*conn{}}
	x.r = newRoom("room", lib, s, func() time.Time { return x.clock })
	for _, n := range []string{"rc", "r1", "r2", "bc", "b1", "w"} {
		x.enter(n)
	}
	x.ok("rc", Action{Type: "captain", Team: Red})
	x.ok("bc", Action{Type: "captain", Team: Blue})
	x.ok("r1", Action{Type: "team", Team: Red})
	x.ok("r2", Action{Type: "team", Team: Red})
	x.ok("b1", Action{Type: "team", Team: Blue})
	return x
}

func (x *table) enter(n string) {
	x.Helper()
	p, c, err := x.r.connect("token-"+n, n)
	if err != nil {
		x.Fatal(err)
	}
	x.p[n], x.c[n] = p, c
}
func (x *table) drain() {
	for _, c := range x.c {
		for !c.closed && len(c.out) > 0 {
			<-c.out
		}
	}
}
func (x *table) ok(who string, a Action) {
	x.Helper()
	x.drain()
	if err := x.r.do(x.p[who], a); err != nil {
		x.Fatalf("%s %+v: %v", who, a, err)
	}
}
func (x *table) no(want error, who string, a Action) {
	x.Helper()
	x.drain()
	if err := x.r.do(x.p[who], a); err == nil || err.Error() != want.Error() {
		x.Fatalf("%s %+v: got %v, want %v", who, a, err, want)
	}
}
func (x *table) wait(d time.Duration) {
	x.drain()
	x.r.mu.Lock()
	x.clock = x.clock.Add(d)
	x.r.changed()
	x.r.mu.Unlock()
}

// begin starts a game in which red has the first turn.
func (x *table) begin() *Game {
	x.Helper()
	for {
		x.ok("rc", Action{Type: "start"})
		if x.r.game.first == Red {
			return x.r.game
		}
		x.ok("rc", Action{Type: "stop"})
	}
}
func (x *table) find(c Color) int {
	x.Helper()
	for i, k := range x.r.game.cards {
		if k.Color == c && !k.Open {
			return i
		}
	}
	x.Fatal("no card ", c)
	return 0
}
func (x *table) reveal(i int) {
	x.Helper()
	x.ok("r1", Action{Type: "pick", Card: i})
	x.ok("r2", Action{Type: "pick", Card: i})
	x.wait(pickDelay)
}
func (x *table) view(who string) stateView {
	x.Helper()
	x.r.mu.Lock()
	defer x.r.mu.Unlock()
	var v stateView
	if err := json.Unmarshal(x.r.state(x.p[who], x.clock), &v); err != nil {
		x.Fatal(err)
	}
	return v
}

func TestCardCounts(t *testing.T) {
	for _, c := range []struct{ rows, cols, first, second, black, neutral int }{{5, 5, 9, 8, 1, 7}, {6, 6, 12, 11, 1, 12}, {4, 5, 7, 6, 1, 6}, {3, 3, 3, 2, 1, 3}, {7, 8, 18, 17, 1, 20}} {
		x := newTable(t, func(s *Settings) { s.Rows, s.Cols = c.rows, c.cols })
		n := map[Color]int{}
		for _, k := range x.begin().cards {
			n[k.Color]++
		}
		if n[Red] != c.first || n[Blue] != c.second || n[Black] != c.black || n[Neutral] != c.neutral {
			t.Errorf("%d×%d: %v", c.rows, c.cols, n)
		}
	}
}

func TestWholeTeamMustAgree(t *testing.T) {
	x := newTable(t, nil)
	g := x.begin()
	x.no(errPhase, "r1", Action{Type: "pick", Card: 0})
	x.no(errTurn, "bc", Action{Type: "hint", Text: "зима", Number: 2})
	x.no(errTurn, "r1", Action{Type: "hint", Text: "зима", Number: 2})
	x.ok("rc", Action{Type: "hint", Text: "зима", Number: 2})
	i := x.find(Red)
	x.no(errSaw, "rc", Action{Type: "pick", Card: i})
	x.no(errTurn, "b1", Action{Type: "pick", Card: i})
	x.no(errTurn, "w", Action{Type: "pick", Card: i})
	x.ok("r1", Action{Type: "pick", Card: i})
	x.wait(10 * time.Second)
	if g.cards[i].Open {
		t.Fatal("one player opened the card")
	}
	x.ok("r2", Action{Type: "pick", Card: i})
	x.wait(pickDelay - time.Millisecond)
	if g.cards[i].Open {
		t.Fatal("opened too early")
	}
	x.ok("r2", Action{Type: "pick", Card: i}) // changes the mind
	x.wait(5 * time.Second)
	if g.cards[i].Open {
		t.Fatal("opened without agreement")
	}
	x.ok("r2", Action{Type: "pick", Card: i})
	x.wait(pickDelay)
	if !g.cards[i].Open || g.left[Red] != 8 || g.turn != Red || g.guesses != 2 {
		t.Fatalf("left %v turn %v guesses %d", g.left, g.turn, g.guesses)
	}
	x.no(errCard, "r1", Action{Type: "pick", Card: i})
}

func TestAbsentPlayerDoesNotBlock(t *testing.T) {
	x := newTable(t, nil)
	g := x.begin()
	x.ok("rc", Action{Type: "hint", Text: "зима", Number: 1})
	i := x.find(Red)
	x.ok("r1", Action{Type: "pick", Card: i})
	x.r.disconnect(x.p["r2"], x.c["r2"])
	x.wait(graceTime - time.Millisecond)
	if g.pending != nil {
		t.Fatal("a reload of the page counts as absence")
	}
	x.wait(time.Millisecond)
	x.wait(pickDelay)
	if !g.cards[i].Open {
		t.Fatal("an absent player blocks the team")
	}
	old := x.p["r2"]
	x.enter("r2")
	if x.p["r2"] != old || old.Team != Red {
		t.Fatal("the player did not come back to the same place")
	}
}

func TestLimitNeutralPassAndTime(t *testing.T) {
	x := newTable(t, nil)
	g := x.begin()
	x.ok("rc", Action{Type: "hint", Text: "зима", Number: 1})
	x.reveal(x.find(Red))
	x.reveal(x.find(Red))
	if g.turn != Blue || g.log[len(g.log)-1].Kind != "limit" {
		t.Fatal("number + 1 guesses must end the turn")
	}
	x.ok("bc", Action{Type: "hint", Text: "лето", Number: 3})
	x.ok("b1", Action{Type: "pick", Card: x.find(Neutral)})
	x.wait(pickDelay)
	if g.turn != Red || g.hint != nil {
		t.Fatal("a neutral card must end the turn")
	}
	x.ok("rc", Action{Type: "hint", Text: "море", Number: 2})
	x.reveal(passPick)
	if g.turn != Blue || g.log[len(g.log)-1].Kind != "pass" {
		t.Fatal("the team can end the turn")
	}
	x.wait(59 * time.Second)
	if g.turn != Blue {
		t.Fatal("too early")
	}
	x.wait(time.Second)
	if g.turn != Red || g.log[len(g.log)-1].Kind != "time" {
		t.Fatal("the time must end the turn")
	}
}

func TestNoLimitNoTimer(t *testing.T) {
	x := newTable(t, func(s *Settings) { s.Limit, s.Timer, s.HintMode = false, false, "text" })
	g := x.begin()
	if !g.next().IsZero() {
		t.Fatal("there is a clock")
	}
	x.wait(10 * time.Hour)
	x.ok("rc", Action{Type: "hint", Text: "очень холодная зима", Number: 1})
	for range 5 {
		x.reveal(x.find(Red))
	}
	if g.turn != Red || g.left[Red] != 4 {
		t.Fatalf("turn %v left %v", g.turn, g.left)
	}
}

func TestZeroAndInfinityHaveNoLimit(t *testing.T) {
	for _, n := range []int{0, noLimit} {
		x := newTable(t, nil)
		g := x.begin()
		x.ok("rc", Action{Type: "hint", Text: "зима", Number: n})
		for range 4 {
			x.reveal(x.find(Red))
		}
		if g.turn != Red {
			t.Fatalf("number %d has a limit", n)
		}
	}
}

func TestBonusAndPause(t *testing.T) {
	x := newTable(t, nil)
	g := x.begin()
	if got := g.deadline.Sub(x.clock); got != 120*time.Second {
		t.Fatal(got)
	}
	x.ok("rc", Action{Type: "hint", Text: "зима", Number: 3})
	x.reveal(x.find(Red))
	if got := g.deadline.Sub(x.clock); got != 75*time.Second-pickDelay {
		t.Fatal(got)
	}
	x.no(errHost, "r1", Action{Type: "pause", On: true})
	x.ok("rc", Action{Type: "pause", On: true})
	x.no(errPhase, "r1", Action{Type: "pick", Card: x.find(Red)})
	x.wait(time.Hour)
	x.ok("rc", Action{Type: "pause", On: false})
	if got := g.deadline.Sub(x.clock); got != 75*time.Second-pickDelay {
		t.Fatal(got)
	}
}

func TestEnds(t *testing.T) {
	x := newTable(t, func(s *Settings) { s.Limit = false })
	g := x.begin()
	x.ok("rc", Action{Type: "hint", Text: "зима", Number: 1})
	x.reveal(x.find(Black))
	if g.winner != Blue || x.r.wins[Blue] != 1 {
		t.Fatal("black must lose")
	}
	x.no(errPhase, "r1", Action{Type: "pick", Card: 0})
	if v := x.view("w"); !v.Game.Key || v.Game.Cards[0].Color == "" {
		t.Fatal("all colors are visible at the end")
	}
	x.ok("r1", Action{Type: "team", Team: Blue}) // the teams are free again
	x.ok("r1", Action{Type: "team", Team: Red})

	g = x.begin()
	x.ok("rc", Action{Type: "hint", Text: "зима", Number: 1})
	for range 9 {
		x.reveal(x.find(Red))
	}
	if g.winner != Red {
		t.Fatal("all cards must win")
	}
	// the last card of the other team gives it the victory
	g = x.begin()
	for range 8 {
		x.ok("rc", Action{Type: "hint", Text: "зима", Number: 1})
		x.reveal(x.find(Blue))
		if g.winner == "" {
			x.ok("rc", Action{Type: "skip"})
		}
	}
	if g.winner != Blue {
		t.Fatal(g.winner)
	}
}

func TestOnlyCaptainsSeeTheKey(t *testing.T) {
	x := newTable(t, nil)
	x.begin()
	for who, key := range map[string]bool{"rc": true, "bc": true, "r1": false, "b1": false, "w": false} {
		for _, c := range x.view(who).Game.Cards {
			if (c.Color != "") != key {
				t.Fatalf("%s sees color %q", who, c.Color)
			}
		}
	}
	// a captain who goes away keeps the secret: this player can not guess in this game
	x.ok("rc", Action{Type: "team", Team: Red})
	x.ok("r1", Action{Type: "captain", Team: Red})
	x.ok("r1", Action{Type: "hint", Text: "зима", Number: 1})
	x.no(errSaw, "rc", Action{Type: "pick", Card: 0})
	x.ok("r2", Action{Type: "pick", Card: x.find(Red)})
	x.wait(pickDelay)
	if x.r.game.left[Red] != 8 {
		t.Fatal("the former captain blocks the team")
	}
}

func TestTeamsDuringTheGame(t *testing.T) {
	x := newTable(t, nil)
	x.begin()
	x.no(errLocked, "r1", Action{Type: "team", Team: Blue})
	x.ok("r1", Action{Type: "team"})
	x.no(errLocked, "r1", Action{Type: "team", Team: Blue}) // not through the spectators
	x.no(errSeat, "w", Action{Type: "captain", Team: Blue})
	x.ok("w", Action{Type: "team", Team: Blue}) // a late player selects once
	x.no(errLocked, "w", Action{Type: "team", Team: Red})
	x.no(errLocked, "rc", Action{Type: "shuffle"})
	x.no(errLocked, "rc", Action{Type: "settings", Settings: raw(x.r.settings)})
	x.r.disconnect(x.p["bc"], x.c["bc"])
	x.wait(graceTime)
	x.ok("w", Action{Type: "captain", Team: Blue}) // the seat of an absent captain
}

func TestStartNeedsTeams(t *testing.T) {
	x := newTable(t, nil)
	x.no(errHost, "r1", Action{Type: "start"})
	x.ok("b1", Action{Type: "team"})
	x.no(errPlayers, "rc", Action{Type: "start"})
	x.no(errSeat, "b1", Action{Type: "captain", Team: Red})
}

func TestHints(t *testing.T) {
	x := newTable(t, nil)
	g := x.begin()
	g.cards[0].Text, g.cards[1].Text = "Ёлка", "ледяной дом"
	for _, a := range []struct {
		text   string
		number int
		want   error
	}{{"", 1, errHint}, {"два слова", 1, errHint}, {strings.Repeat("я", 61), 1, errHint}, {"зима", 10, errNumber}, {"зима", -2, errNumber}, {"елка", 1, errOnCard}, {" ЁЛКА ", 1, errOnCard}} {
		x.no(a.want, "rc", Action{Type: "hint", Text: a.text, Number: a.number})
	}
	g.set.HintMode = "text"
	x.no(errOnCard, "rc", Action{Type: "hint", Text: "наша ёлка, зимой", Number: 1})
	x.no(errOnCard, "rc", Action{Type: "hint", Text: "ледяной  дом", Number: 1})
	x.ok("rc", Action{Type: "hint", Text: "елочный дом", Number: 1})
	x.no(errPhase, "rc", Action{Type: "hint", Text: "ещё", Number: 1})
}

func raw(s Settings) json.RawMessage {
	b, _ := json.Marshal(s)
	return b
}

func TestOnlySentSettingsChange(t *testing.T) {
	x := newTable(t, nil)
	x.ok("rc", Action{Type: "settings", Settings: json.RawMessage(`{"firstTime":11,"ownWords":"а\nб"}`)})
	x.ok("rc", Action{Type: "settings", Settings: json.RawMessage(`{"captainTime":12}`)})
	if s := x.r.settings; s.FirstTime != 11 || s.CaptainTime != 12 || s.TeamTime != 60 || s.OwnWords != "а\nб" || len(s.Sets) != 1 {
		t.Fatalf("%+v", s)
	}
	for _, bad := range []string{`{"sets":["nope"]}`, `{"rows":"x"}`, `[]`, ``} {
		if err := x.r.do(x.p["rc"], Action{Type: "settings", Settings: json.RawMessage(bad)}); err == nil {
			t.Fatal(bad)
		}
		if s := x.r.settings; s.Sets[0] != "test" || s.Rows != 5 {
			t.Fatalf("a refused change stays: %+v", s)
		}
	}
}

func TestSettings(t *testing.T) {
	x := newTable(t, nil)
	try := func(want string, f func(*Settings)) {
		t.Helper()
		s := x.r.settings
		f(&s)
		x.drain()
		if err := x.r.do(x.p["rc"], Action{Type: "settings", Settings: raw(s)}); (err == nil) != (want == "") || err != nil && err.Error() != want {
			t.Fatalf("got %v, want %q", err, want)
		}
	}
	try("settings", func(s *Settings) { s.Rows = 9 })
	try("settings", func(s *Settings) { s.Cols = 2 })
	try("settings", func(s *Settings) { s.TeamTime = -1 })
	try("settings", func(s *Settings) { s.Kind = "x" })
	try("sets", func(s *Settings) { s.Sets = []string{"pics"} })
	try("cards", func(s *Settings) { s.AutoCards, s.Base = false, 13 })
	try("", func(s *Settings) { s.AutoCards, s.Base, s.Extra, s.Black = false, 6, 2, 3 })
	try("", func(s *Settings) { s.Kind, s.Sets, s.AutoCards = "pictures", []string{"pics"}, true })
	x.ok("rc", Action{Type: "start"})
	if c := x.r.game.cards[0]; c.Image == "" || c.Text != "" {
		t.Fatal(c)
	}
	x.ok("rc", Action{Type: "stop"})
	try("", func(s *Settings) { s.Rows, s.Cols = 6, 6 })
	x.no(errFew, "rc", Action{Type: "start"}) // 30 pictures only
}

func TestOwnWordsStaySecretAndNoRepeats(t *testing.T) {
	x := newTable(t, nil)
	s := x.r.settings
	s.Sets, s.OwnWords = nil, ""
	for i := range 50 {
		s.OwnWords += fmt.Sprintf("Тайна%d\n тайна%d \n", i, i)
	}
	x.ok("rc", Action{Type: "settings", Settings: raw(s)})
	if v := x.view("rc"); v.Own != 50 || v.Pool != 50 || v.Settings.OwnWords != "" {
		t.Fatal(v.Own, v.Pool)
	}
	s.OwnWords = ""
	x.ok("rc", Action{Type: "settings", Settings: json.RawMessage(`{"timer":true}`)})
	seen := map[string]bool{}
	for range 2 {
		x.ok("rc", Action{Type: "start"})
		for _, c := range x.r.game.cards {
			if seen[c.Text] {
				t.Fatal("repeated: ", c.Text)
			}
			seen[c.Text] = true
		}
		x.ok("rc", Action{Type: "stop"})
	}
	x.ok("rc", Action{Type: "start"}) // all are used: begin again
}

func TestHostAndKick(t *testing.T) {
	x := newTable(t, nil)
	x.no(errHost, "r1", Action{Type: "kick", Player: x.p["w"].ID})
	x.ok("rc", Action{Type: "kick", Player: x.p["w"].ID})
	if !x.c["w"].kicked || !x.c["w"].closed {
		t.Fatal("the connection is open")
	}
	x.no(errAction, "w", Action{Type: "team", Team: Red})
	x.r.disconnect(x.p["rc"], x.c["rc"])
	x.wait(hostTime)
	if x.r.host != x.p["r1"].ID {
		t.Fatal("no new host")
	}
	x.wait(forgetTime)
	if x.r.sweep() || x.r.player(x.p["rc"].ID) != nil || x.r.captain[Red] != "" {
		t.Fatal("the absent player is still in the list")
	}
	for _, n := range []string{"r1", "r2", "bc", "b1"} {
		x.r.disconnect(x.p[n], x.c[n])
	}
	x.clock = x.clock.Add(roomTime + time.Second)
	if !x.r.sweep() {
		t.Fatal("the empty room stays")
	}
}

func TestShuffleAndNames(t *testing.T) {
	x := newTable(t, nil)
	x.ok("rc", Action{Type: "shuffle"})
	n := map[Color]int{}
	for _, p := range x.r.players {
		n[p.Team]++
	}
	if n[Red]+n[Blue] != 5 || n[""] != 1 || x.r.captain[Red] == "" || x.r.captain[Blue] == "" {
		t.Fatal(n, x.r.captain)
	}
	x.ok("w", Action{Type: "name", Name: "  R1\u202e\n"})
	if got := x.p["w"].Name; got != "R1 2" {
		t.Fatalf("%q", got)
	}
	x.ok("w", Action{Type: "name", Name: strings.Repeat("ї", 50)})
	if len([]rune(x.p["w"].Name)) != maxName {
		t.Fatal(x.p["w"].Name)
	}
}

func TestLibraryRefusesBadSets(t *testing.T) {
	for name, text := range map[string]string{"words/no-name.txt": "а\nб\n", "words/Bad.txt": "# name: x\n" + strings.Repeat("а\n", 30), "words/few.txt": "# name: x\nа\n"} {
		if _, err := loadLibrary(fstest.MapFS{name: {Data: []byte(text)}}); err == nil {
			t.Error(name)
		}
	}
}

func TestHistoryHasALimit(t *testing.T) {
	x := newTable(t, nil)
	g := x.begin()
	for range 3 * maxLog {
		x.ok("rc", Action{Type: "skip"})
	}
	if len(g.log) != maxLog || g.events != 3*maxLog {
		t.Fatal(len(g.log), g.events)
	}
	if v := x.view("w"); len(v.Game.Log) != maxLog || v.Game.Events != 3*maxLog {
		t.Fatal(len(v.Game.Log), v.Game.Events)
	}
}

func TestSlowBrowserGetsTheNewestState(t *testing.T) {
	x := newTable(t, nil)
	x.drain()
	for i := range 50 {
		if err := x.r.do(x.p["w"], Action{Type: "name", Name: fmt.Sprint("n", i)}); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(x.c["b1"].out); n != 1 {
		t.Fatal(n, "states wait")
	}
	if msg := string(<-x.c["b1"].out); !strings.Contains(msg, `"n49"`) {
		t.Fatal(msg)
	}
}

func TestNoNewCountdownAfterTheTime(t *testing.T) {
	x := newTable(t, func(s *Settings) { s.Timer, s.FirstTime, s.TeamTime = true, 0, 5 })
	g := x.begin()
	x.ok("rc", Action{Type: "hint", Text: "подсказка", Number: 2})
	x.ok("r2", Action{Type: "team"}) // r1 is the only guesser
	for i := range 20 {
		x.wait(time.Second)
		if g.turn != Red {
			break
		}
		x.ok("r1", Action{Type: "pick", Card: i % 2})
	}
	if g.turn != Blue || x.clock.After(g.deadline) || g.log[len(g.log)-1].Kind != "time" {
		t.Fatal(g.turn, g.log)
	}
}

func TestKickedCaptainStillKnowsTheKey(t *testing.T) {
	x := newTable(t, nil)
	x.ok("rc", Action{Type: "host", Player: x.p["w"].ID})
	x.ok("w", Action{Type: "start"})
	x.ok("w", Action{Type: "kick", Player: x.p["rc"].ID})
	x.enter("rc")
	x.no(errLocked, "rc", Action{Type: "team", Team: Blue})
	x.ok("rc", Action{Type: "team", Team: Red})
	x.no(errSaw, "rc", Action{Type: "pick", Card: 0})
}

func TestInvisibleCharactersInHints(t *testing.T) {
	x := newTable(t, nil)
	g := x.begin()
	word := g.cards[0].Text
	for _, bad := range []string{word + "\u200b", word[:2] + "\u200d" + word[2:], word + "\u034f", "\u3164" + word, "\x01" + word} {
		x.no(errOnCard, "rc", Action{Type: "hint", Text: bad, Number: 1})
	}
	for _, bad := range []string{"\u200b", "\u200d", "\u3164", "\u2800"} {
		x.no(errHint, "rc", Action{Type: "hint", Text: bad, Number: 1})
	}
	if normalize("и\u0306оё") != normalize("йое") || normalize("ї") != normalize("і\u0308") {
		t.Fatal("two forms of the same letter are different")
	}
}

func leveled(t *testing.T) *Library {
	t.Helper()
	b := "# name: Levels\n# lang: ru\n"
	for i := range 400 {
		b += fmt.Sprintf("л%d\teasy\tТ%d\nс%d\tnormal\tТ%d; Х\nт%d\thard\n", i, i%30, i, i%30, i)
	}
	plain := "# name: Plain\nл1\n"
	for i := range 400 {
		plain += fmt.Sprintf("п%d\n", i)
	}
	few := "# name: Few\n"
	for i := range 400 {
		few += fmt.Sprintf("м%d\t%s\n", i, []string{"easy", "easy", "hard", "easy"}[i%4])
	}
	lib, err := loadLibrary(fstest.MapFS{"words/lev.txt": {Data: []byte(b)}, "words/plain.txt": {Data: []byte(plain)}, "words/few.txt": {Data: []byte(few)}})
	if err != nil {
		t.Fatal(err)
	}
	return lib
}

func TestLevelsAndMix(t *testing.T) {
	lib := leveled(t)
	if s := lib.byID["lev"]; s.Levels["hard"] != 400 || !s.Themes || lib.byID["plain"].Levels != nil || lib.byID["plain"].Themes {
		t.Fatalf("%+v", s)
	}
	for _, c := range []struct {
		mix    string
		levels []string
		sets   []string
		want   [4]float64 // plain, easy, normal, hard
	}{
		{"even", levelNames, []string{"lev"}, [4]float64{0, 1. / 3, 1. / 3, 1. / 3}},
		{"natural", levelNames, []string{"few"}, [4]float64{0, .75, 0, .25}},
		{"natural", levelNames, []string{"few", "plain"}, [4]float64{400. / 800, 300. / 800, 0, 100. / 800}},
		{"easier", levelNames, []string{"lev"}, [4]float64{0, .5, .3, .2}},
		{"harder", levelNames, []string{"lev"}, [4]float64{0, .2, .3, .5}},
		{"harder", []string{"easy", "hard"}, []string{"lev"}, [4]float64{0, .3, 0, .7}},
		{"easier", []string{"hard"}, []string{"lev"}, [4]float64{0, 0, 0, 1}},
		{"harder", []string{"normal", "hard"}, []string{"lev", "plain"}, [4]float64{401. / 1201, 0, 800. / 1201 * .3, 800. / 1201 * .7}},
	} {
		s := defaultSettings(lib)
		s.Mix, s.Levels, s.Sets = c.mix, c.levels, c.sets
		if err := s.check(lib); err != nil {
			t.Fatal(err)
		}
		var n [4]float64
		for range 1000 {
			for _, it := range deal(lib.pool(s), 25, s, map[string]bool{}) {
				n[it.level] += 1. / 25000
			}
		}
		for i := range n {
			if d := n[i] - c.want[i]; d > .03 || d < -.03 || c.want[i] == 0 && n[i] > 0 {
				t.Errorf("%s %v: %v, want %v", c.mix, c.levels, n, c.want)
				break
			}
		}
	}
}

func TestDealRepeatsAndThemes(t *testing.T) {
	lib := leveled(t)
	s := defaultSettings(lib)
	s.Sets, s.Levels, s.Mix = []string{"lev"}, []string{"easy", "normal"}, "even"
	used := map[string]bool{}
	for game := range 40 { // 1000 cards from 800: the levels begin again
		seen, themes := map[string]bool{}, map[string]int{}
		for _, it := range deal(lib.pool(s), 25, s, used) {
			if seen[it.key] {
				t.Fatal("two equal cards on a field: ", it.text)
			}
			seen[it.key] = true
			for _, th := range it.themes {
				themes[th]++
			}
		}
		if len(seen) != 25 {
			t.Fatal(len(seen))
		}
		for th, n := range themes {
			if n > 3 && th != "Х" && game < 20 { // each normal word has the theme Х; later a level can have too few new words
				t.Errorf("game %d: %d × %s", game, n, th)
			}
		}
	}
	// no repeats before a level is empty
	used, seen := map[string]bool{}, map[string]bool{}
	s.Levels = []string{"easy"}
	for range 16 {
		for _, it := range deal(lib.pool(s), 25, s, used) {
			if seen[it.key] {
				t.Fatal("repeated: ", it.text)
			}
			seen[it.key] = true
		}
	}
	// the last cards of the pool: all of them, one time each
	if got := deal(lib.pool(s)[:25], 25, s, used); len(got) != 25 {
		t.Fatal(len(got))
	}
}

func TestSimilarWords(t *testing.T) {
	s := defaultSettings(leveled(t))
	var pool []item // 30 pairs, a group of 10, 20 single words
	for i := range 90 {
		it := item{text: fmt.Sprint(i), key: fmt.Sprint(i), level: 1 + i%3}
		if i < 60 {
			it.similar = []int64{int64(i / 2)}
		} else if i < 70 {
			it.similar = []int64{100, int64(i)}
		}
		pool = append(pool, it)
	}
	used, all := map[string]bool{}, map[string]bool{}
	for range 200 {
		groups := map[int64]bool{}
		for _, it := range deal(slices.Clone(pool), 25, s, used) {
			all[it.key] = true
			for _, id := range it.similar {
				if groups[id] {
					t.Fatal("two similar words on a field")
				}
				groups[id] = true
			}
		}
	}
	if len(all) != len(pool) {
		t.Fatal("some words never come: ", len(all))
	}
	for i := range pool { // all words are similar: the field is full in any case
		pool[i].similar = []int64{1}
	}
	if n := len(deal(pool, 25, s, used)); n != 25 {
		t.Fatal(n)
	}
}

func TestLevelsOfOtherSets(t *testing.T) {
	lib := leveled(t)
	s := defaultSettings(lib)
	s.Sets, s.Levels, s.OwnWords = []string{"lev", "plain"}, []string{"hard"}, "с1"
	has := map[string]bool{}
	for _, it := range lib.pool(s) {
		has[it.text] = true
	}
	// л1 is easy and is also in "plain"; с1 is normal, but it is an own word
	if len(has) != 801 || has["л1"] || !has["с1"] || !has["п1"] || !has["т1"] {
		t.Fatal(len(has), has["л1"], has["с1"])
	}
	many := "# name: x\n" + strings.Repeat("а\n", 30) + "б\teasy\t"
	for i := range 30 {
		many += fmt.Sprintf("т%d;", i)
	}
	if _, err := loadLibrary(fstest.MapFS{"words/bad.txt": {Data: []byte(many)}}); err == nil {
		t.Error("too many themes")
	}
}

func TestLevelSettings(t *testing.T) {
	lib := leveled(t)
	for name, f := range map[string]func(*Settings){
		"mix": func(s *Settings) { s.Mix = "x" }, "no level": func(s *Settings) { s.Levels = nil }, "level": func(s *Settings) { s.Levels = []string{"easy", "x"} }} {
		s := defaultSettings(lib)
		if f(&s); s.check(lib) == nil {
			t.Error(name)
		}
	}
	if _, err := loadLibrary(fstest.MapFS{"words/bad.txt": {Data: []byte("# name: x\n" + strings.Repeat("а\n", 30) + "б\tэasy\n")}}); err == nil {
		t.Error("an unknown level")
	}
}

func TestWithoutAdultWords(t *testing.T) {
	marked, plain := "# name: Marked\n", "# name: Plain\n"
	for i := range 30 {
		marked += fmt.Sprintf("м%d\t%s\tТ\t%s\n", i, levelNames[i%3], []string{"18+", "", ""}[i%3]) // the easy words
		plain += fmt.Sprintf("м%d\nп%d\n", i, i)
	}
	lib, err := loadLibrary(fstest.MapFS{"words/marked.txt": {Data: []byte(marked)}, "words/plain.txt": {Data: []byte(plain + "только\t\t\t18+\n")}})
	if err != nil {
		t.Fatal(err)
	}
	if a, b := lib.byID["marked"], lib.byID["plain"]; a.AdultWords != 10 || a.Adult || b.AdultWords != 1 || a.Levels["easy"] != 10 {
		t.Fatalf("%+v %+v", a, b)
	}
	s := defaultSettings(lib)
	if s.NoAdult {
		t.Error("the setting is on by default")
	}
	for _, c := range []struct {
		sets    []string
		own     string
		all, no int
		marked  int
	}{{[]string{"marked"}, "", 30, 20, 10}, {[]string{"plain"}, "", 61, 60, 1}, {[]string{"marked", "plain"}, "", 61, 50, 11}, {[]string{"marked"}, "м0\nсвоё", 31, 22, 10}} {
		s.Sets, s.OwnWords, s.NoAdult = c.sets, c.own, false
		all := len(lib.pool(s))
		s.NoAdult = true
		if no := len(lib.pool(s)); all != c.all || no != c.no {
			t.Errorf("%v: %d and %d cards", c.sets, all, no)
		}
		if n := len(lib.adult(s)); n != c.marked {
			t.Errorf("%v: %d marked words", c.sets, n)
		}
	}
	twice := s
	twice.Sets = []string{"marked", "again"}
	again := newSet(Set{ID: "again", Kind: "words", Name: "Again"}, lib.byID["marked"].items)
	if n := len(lib.withWords([]*Set{lib.byID["marked"], again}).adult(twice)); n != 10 {
		t.Error("a word of two sets counts twice: ", n)
	}
	for _, set := range lib.sets {
		for _, word := range set.Some {
			if i := slices.IndexFunc(set.items, func(it item) bool { return it.text == word }); len(set.Some) != 6 || set.items[i].adult {
				t.Error("a marked word is an example: ", set.ID, word)
			}
		}
	}
	s.OwnWords, s.Levels = "", []string{"easy"}
	if n := len(lib.pool(s)); n != 0 {
		t.Error("easy words without 18+: ", n)
	}
	if _, err := loadLibrary(fstest.MapFS{"words/bad.txt": {Data: []byte("# name: x\n" + strings.Repeat("а\n", 30) + "б\teasy\t\t16+\n")}}); err == nil {
		t.Error("an unknown mark")
	}
}
