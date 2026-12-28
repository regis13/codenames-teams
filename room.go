package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	graceTime  = 5 * time.Second  // a reload of the page is not an absence
	hostTime   = 30 * time.Second // an absent host loses the role
	forgetTime = 3 * time.Minute  // absent players leave the list when no game runs
	roomTime   = 2 * time.Hour    // an empty room is removed
	unusedTime = 3 * time.Minute  // a room that nobody entered is removed
	enterTime  = 10 * time.Second // the time that a host needs to enter the new room
	maxPlayers = 40
	maxConns   = 6 // browser tabs per player
	maxName    = 20
)

type conn struct {
	out    chan []byte // holds only the newest state
	kicked bool
	closed bool
}

// send replaces a state that the browser did not take yet. Only the owner of the room lock may call it.
func (c *conn) send(msg []byte) {
	select {
	case <-c.out:
	default:
	}
	c.out <- msg
}

type Player struct {
	ID, Name string
	Team     Color
	token    string
	conns    map[*conn]bool
	gone     time.Time // when the last connection ended
}

func (p *Player) online(now time.Time) bool { return len(p.conns) > 0 || now.Sub(p.gone) < graceTime }

type Room struct {
	id  string
	lib *Library
	now func() time.Time

	mu       sync.Mutex
	players  []*Player // in the order of arrival
	number   int
	host     string
	captain  map[Color]string
	settings Settings
	game     *Game
	pool     int              // number of cards in the selected sets
	adult    int              // number of different words with the mark 18+ in them
	own      int              // number of own words
	bound    map[string]Color // the team of each browser (token) in the present game
	used     map[string]bool  // cards of earlier games
	wins     map[Color]int
	empty    time.Time // since when nobody is connected
	from     string    // the address of the client who made the room
	entered  bool      // somebody was here
	dead     bool      // the server removed this room
	timer    *time.Timer
}

var (
	errHost    = errors.New("host")
	errLocked  = errors.New("locked")
	errSeat    = errors.New("seat")
	errSaw     = errors.New("saw")
	errCaptain = errors.New("need-captain")
	errPlayers = errors.New("need-players")
	errFew     = errors.New("few-cards")
	errFull    = errors.New("full")
	errGone    = errors.New("gone")
	errAction  = errors.New("action")
)

func newRoom(id string, lib *Library, settings Settings, now func() time.Time) *Room {
	r := &Room{id: id, lib: lib, now: now, captain: map[Color]string{}, bound: map[string]Color{},
		used: map[string]bool{}, wins: map[Color]int{Red: 0, Blue: 0}, empty: now()}
	r.configure(settings)
	return r
}

func (r *Room) configure(s Settings) {
	r.settings, r.pool, r.adult, r.own = s, len(r.lib.pool(s)), len(r.lib.adult(s)), len(splitWords(s.OwnWords))
}

// use takes a new library. The sets that it does not have disappear from the settings; a running game does not change.
func (r *Room) use(lib *Library) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lib = lib
	r.settings.Sets = lib.known(r.settings.Kind, r.settings.Sets)
	r.configure(r.settings)
	r.changed()
}

func (r *Room) player(id string) *Player {
	for _, p := range r.players {
		if p.ID == id {
			return p
		}
	}
	return nil
}

func (r *Room) running() bool { return r.game != nil && !r.game.over() }

func cleanName(s string) string {
	s = clean(s)
	if n := []rune(s); len(n) > maxName {
		s = strings.TrimSpace(string(n[:maxName]))
	}
	return s
}

// setName gives the name to the player; a second player with the same name gets a number.
func (r *Room) setName(p *Player, name string) {
	name = cleanName(name)
	if name == "" {
		name = "Player " + strings.TrimPrefix(p.ID, "p")
	}
	free := func(n string) bool {
		for _, o := range r.players {
			if o != p && strings.EqualFold(o.Name, n) {
				return false
			}
		}
		return true
	}
	p.Name = name
	for i := 2; !free(p.Name); i++ {
		p.Name = fmt.Sprintf("%s %d", name, i)
	}
}

// connect adds a connection. The same browser (token) stays the same player.
func (r *Room) connect(token, name string) (*Player, *conn, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.dead {
		return nil, nil, errGone
	}
	var p *Player
	for _, o := range r.players {
		if o.token == token {
			p = o
		}
	}
	if p == nil {
		if len(r.players) >= maxPlayers {
			return nil, nil, errFull
		}
		r.number++
		p = &Player{ID: fmt.Sprintf("p%d", r.number), token: token, conns: map[*conn]bool{}}
		r.players = append(r.players, p)
		r.setName(p, name)
	}
	if len(p.conns) >= maxConns {
		return nil, nil, errFull
	}
	c := &conn{out: make(chan []byte, 1)}
	p.conns[c], r.entered = true, true
	if r.player(r.host) == nil {
		r.host = p.ID
	}
	r.changed()
	return p, c, nil
}

func (r *Room) disconnect(p *Player, c *conn) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.drop(p, c)
	r.changed()
}

func (r *Room) drop(p *Player, c *conn) {
	if !c.closed {
		c.closed = true
		close(c.out)
	}
	if p.conns[c] {
		delete(p.conns, c)
		p.gone = r.now()
	}
}

// guessers are the present players of the team whose picks count.
func (r *Room) guessers(team Color) []string {
	var ids []string
	for _, p := range r.players {
		if p.Team == team && r.captain[team] != p.ID && p.online(r.now()) && !(r.running() && r.game.saw[p.token]) {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

// changed brings the game up to date, sends the state to everyone and sets the next alarm.
func (r *Room) changed() {
	if r.dead {
		return // an alarm can wait for the lock while the room ends
	}
	now := r.now()
	present := false
	for _, p := range r.players {
		present = present || len(p.conns) > 0
	}
	if present {
		r.empty = time.Time{}
	} else if r.empty.IsZero() {
		r.empty = now
	}
	if h := r.player(r.host); h == nil || len(h.conns) == 0 && now.Sub(h.gone) >= hostTime {
		for _, p := range r.players {
			if len(p.conns) > 0 {
				r.host = p.ID
				break
			}
		}
	}
	if g := r.game; g != nil {
		for {
			g.agree(r.guessers(g.turn), now)
			if !g.advance(now) {
				break
			}
			if g.over() {
				r.wins[g.winner]++
			}
		}
	}
	for _, p := range r.players {
		if len(p.conns) == 0 {
			continue
		}
		msg := r.state(p, now)
		for c := range p.conns {
			c.send(msg)
		}
	}
	r.arm(now)
}

func (r *Room) arm(now time.Time) {
	var next time.Time
	soonest := func(t time.Time) {
		if t.After(now) && (next.IsZero() || t.Before(next)) {
			next = t
		}
	}
	if r.game != nil {
		soonest(r.game.next())
	}
	if r.empty.IsZero() {
		for _, p := range r.players {
			if len(p.conns) == 0 {
				soonest(p.gone.Add(graceTime))
				if p.ID == r.host {
					soonest(p.gone.Add(hostTime))
				}
			}
		}
	}
	if r.timer != nil {
		r.timer.Stop()
	}
	if !next.IsZero() {
		r.timer = time.AfterFunc(next.Sub(now)+time.Millisecond, func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.changed()
		})
	}
}

// sweep removes players who left and reports whether the room itself is old.
func (r *Room) sweep() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	if limit := map[bool]time.Duration{true: roomTime, false: unusedTime}[r.entered]; !r.empty.IsZero() && now.Sub(r.empty) > limit {
		return r.close()
	}
	if !r.running() && r.empty.IsZero() {
		before := len(r.players)
		for _, p := range append([]*Player(nil), r.players...) {
			if len(p.conns) == 0 && now.Sub(p.gone) > forgetTime {
				r.remove(p)
			}
		}
		if len(r.players) != before {
			r.changed()
		}
	}
	return false
}

// close ends an empty room; the caller holds the lock.
func (r *Room) close() bool {
	if r.empty.IsZero() {
		return false
	}
	if r.timer != nil {
		r.timer.Stop()
	}
	r.dead = true
	return true
}

func (r *Room) remove(p *Player) {
	for c := range p.conns {
		c.kicked = true
		r.drop(p, c)
	}
	for t, id := range r.captain {
		if id == p.ID {
			delete(r.captain, t)
		}
	}
	for i, o := range r.players {
		if o == p {
			r.players = append(r.players[:i:i], r.players[i+1:]...)
			break
		}
	}
}

type Action struct {
	Type     string          `json:"type"`
	Name     string          `json:"name"`
	Team     Color           `json:"team"`
	Player   string          `json:"player"`
	Text     string          `json:"text"`
	Number   int             `json:"number"`
	Card     int             `json:"card"`
	On       bool            `json:"on"`
	Settings json.RawMessage `json:"settings"` // only the changed fields
}

func (r *Room) do(p *Player, a Action) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.player(p.ID) != p {
		return errAction
	}
	if err := r.act(p, a, r.now()); err != nil {
		return err
	}
	r.changed()
	return nil
}

func (r *Room) act(p *Player, a Action, now time.Time) error {
	switch a.Type {
	case "settings", "start", "stop", "shuffle", "pause", "skip", "host", "kick":
		if p.ID != r.host {
			return errHost
		}
	}
	isCaptain := p.Team != "" && r.captain[p.Team] == p.ID
	switch a.Type {
	case "name":
		r.setName(p, a.Name)
	case "team":
		return r.join(p, a.Team, false, now)
	case "captain":
		return r.join(p, a.Team, true, now)
	case "settings":
		if r.running() {
			return errLocked
		}
		s := r.settings
		s.Sets, s.Levels = slices.Clone(s.Sets), slices.Clone(s.Levels) // the decoder writes into the old array
		if len(a.Settings) == 0 || json.Unmarshal(a.Settings, &s) != nil {
			return errSettings
		}
		if err := s.check(r.lib); err != nil {
			return err
		}
		r.configure(s)
	case "start":
		return r.start(now)
	case "stop":
		if r.game == nil {
			return errPhase
		}
		r.game = nil
	case "shuffle":
		if r.running() {
			return errLocked
		}
		r.shuffle(now)
	case "pause":
		if !r.running() {
			return errPhase
		}
		r.game.setPause(a.On, now)
	case "skip":
		if !r.running() || r.game.paused() {
			return errPhase
		}
		r.game.endTurn("skip", now)
	case "host":
		if o := r.player(a.Player); o == nil || !o.online(now) {
			return errAction
		}
		r.host = a.Player
	case "kick":
		o := r.player(a.Player)
		if o == nil || o == p {
			return errAction
		}
		r.remove(o)
	case "hint":
		if r.game == nil {
			return errPhase
		}
		if !isCaptain {
			return errTurn
		}
		return r.game.giveHint(p.Team, a.Text, a.Number, p.Name, now)
	case "pick":
		if r.game == nil {
			return errPhase
		}
		if r.game.saw[p.token] {
			return errSaw
		}
		if p.Team == "" || isCaptain {
			return errTurn
		}
		return r.game.pick(p.ID, p.Team, a.Card)
	default:
		return errAction
	}
	return nil
}

// join puts the player into a team, as a captain or as a guesser. "" = spectator.
// During a game a player keeps the team; a player without a team can select one.
func (r *Room) join(p *Player, team Color, captain bool, now time.Time) error {
	if team != Red && team != Blue && (team != "" || captain) {
		return errAction
	}
	if r.running() {
		if old := r.bound[p.token]; old != "" && team != "" && team != old {
			return errLocked
		}
	}
	if captain {
		if c := r.player(r.captain[team]); c != nil && c != p && c.online(now) {
			return errSeat
		}
	}
	for t, id := range r.captain {
		if id == p.ID {
			delete(r.captain, t)
		}
	}
	p.Team = team
	if captain {
		r.captain[team] = p.ID
	}
	if r.running() {
		if team != "" {
			r.bound[p.token] = team
		}
		if captain {
			r.game.saw[p.token] = true
		}
	}
	return nil
}

func (r *Room) shuffle(now time.Time) {
	var in []*Player
	for _, p := range r.players {
		if p.Team != "" && p.online(now) {
			in = append(in, p)
		}
	}
	if len(in) == 0 {
		for _, p := range r.players {
			if p.online(now) {
				in = append(in, p)
			}
		}
	}
	rand.Shuffle(len(in), func(i, j int) { in[i], in[j] = in[j], in[i] })
	for _, p := range r.players {
		p.Team = ""
	}
	r.captain = map[Color]string{}
	teams := []Color{Red, Blue}
	if rand.IntN(2) == 0 {
		teams = []Color{Blue, Red}
	}
	for i, p := range in {
		p.Team = teams[i%2]
		if i < 2 {
			r.captain[p.Team] = p.ID
		}
	}
}

func (r *Room) start(now time.Time) error {
	if r.running() {
		return errLocked
	}
	for _, t := range []Color{Red, Blue} {
		if c := r.player(r.captain[t]); c == nil || !c.online(now) {
			return errCaptain
		}
	}
	if len(r.guessers(Red)) == 0 || len(r.guessers(Blue)) == 0 {
		return errPlayers
	}
	n := r.settings.Rows * r.settings.Cols
	pool := r.lib.pool(r.settings)
	if len(pool) < n {
		return errFew
	}
	cards := make([]Card, 0, n)
	for _, it := range deal(pool, n, r.settings, r.used) {
		cards = append(cards, Card{Text: it.text, Image: it.image})
	}
	r.game = newGame(r.settings, cards, now)
	r.bound = map[string]Color{}
	for _, p := range r.players {
		if p.Team != "" {
			r.bound[p.token] = p.Team
		}
	}
	for _, id := range r.captain {
		r.game.saw[r.player(id).token] = true
	}
	return nil
}

type playerView struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Team    Color  `json:"team"`
	Captain bool   `json:"captain,omitempty"`
	Online  bool   `json:"online"`
	Saw     bool   `json:"saw,omitempty"`
}

type gameView struct {
	Cards   []Card         `json:"cards"`
	Left    map[Color]int  `json:"left"`
	Turn    Color          `json:"turn"`
	Hint    *Hint          `json:"hint"`
	Guesses int            `json:"guesses"`
	Picks   map[string]int `json:"picks"`
	Agreed  *int           `json:"agreed"`  // the card (or -1) with the running countdown
	AgreeMs int64          `json:"agreeMs"` // rest of the countdown
	ClockMs *int64         `json:"clockMs"` // rest of the turn, null = no limit
	Paused  bool           `json:"paused"`
	Winner  Color          `json:"winner"`
	Log     []Event        `json:"log"`    // the last events
	Events  int            `json:"events"` // number of all events
	Rows    int            `json:"rows"`
	Cols    int            `json:"cols"`
	Key     bool           `json:"key"` // this player sees all colors
}

type stateView struct {
	Type     string        `json:"type"`
	Room     string        `json:"room"`
	You      string        `json:"you"`
	Host     string        `json:"host"`
	Players  []playerView  `json:"players"`
	Settings Settings      `json:"settings"`
	Own      int           `json:"own"`   // number of own words
	Pool     int           `json:"pool"`  // number of cards in the selected sets
	Adult    int           `json:"adult"` // number of different words with the mark 18+ in them
	Lib      int64         `json:"lib"`
	Wins     map[Color]int `json:"wins"`
	Game     *gameView     `json:"game"`
}

func (r *Room) state(p *Player, now time.Time) []byte {
	v := stateView{Type: "state", Room: r.id, You: p.ID, Host: r.host, Settings: r.settings, Wins: r.wins,
		Own: r.own, Pool: r.pool, Adult: r.adult, Lib: r.lib.id, Players: []playerView{}}
	v.Settings.OwnWords = ""
	for _, o := range r.players {
		v.Players = append(v.Players, playerView{o.ID, o.Name, o.Team, o.Team != "" && r.captain[o.Team] == o.ID, o.online(now),
			r.running() && r.game.saw[o.token]})
	}
	if g := r.game; g != nil {
		key := g.over() || p.Team != "" && r.captain[p.Team] == p.ID
		w := &gameView{Cards: append([]Card(nil), g.cards...), Left: g.left, Turn: g.turn, Hint: g.hint, Guesses: g.guesses,
			Picks: g.picks, Paused: g.paused(), Winner: g.winner, Log: g.log, Events: g.events, Rows: g.set.Rows, Cols: g.set.Cols, Key: key}
		if w.Log == nil {
			w.Log = []Event{}
		}
		if !key {
			for i := range w.Cards {
				if !w.Cards[i].Open {
					w.Cards[i].Color = ""
				}
			}
		}
		if g.pending != nil {
			w.Agreed = &g.pending.target
			w.AgreeMs = max(0, g.pending.at.Sub(now).Milliseconds())
		}
		if !g.deadline.IsZero() {
			at := now
			if g.paused() {
				at = g.pausedAt
			}
			ms := max(0, g.deadline.Sub(at).Milliseconds())
			w.ClockMs = &ms
		}
		v.Game = w
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false) // the page makes only text from it; "<" must not become 6 characters
	if err := e.Encode(v); err != nil {
		panic(err)
	}
	return b.Bytes()
}
