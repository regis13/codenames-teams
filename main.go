// codenames-teams is a server for a word game of two teams in the browser: captains, hints, agreement of the team, timer.
package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"math/rand/v2"
	"net/http"
	"os"
	"os/signal"
	"path"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	crand "crypto/rand"

	"github.com/coder/websocket"
)

//go:embed web
var webFiles embed.FS

//go:embed data
var ownData embed.FS

var version = "dev"

const (
	maxRooms   = 300
	maxSockets = 300 // connections of all rooms together
	maxMessage = 64 << 10
	pingEvery  = 15 * time.Second
	cookieName = "codenames-player"
	csp        = "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; " +
		"manifest-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
)

type Hub struct {
	lib   *Library
	mu    sync.Mutex
	rooms map[string]*Room
	conns atomic.Int32
}

func (h *Hub) room(id string) *Room {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.rooms[id]
}

const roomChars = "abcdefghjkmnpqrstuvwxyz23456789"

func (h *Hub) list() []*Room {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Collect(maps.Values(h.rooms))
}

func (h *Hub) forget(r *Room) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.rooms, r.id)
}

// evict removes one empty room: a room that nobody entered, if there is one, or the room that is empty for the longest time.
func (h *Hub) evict() {
	var oldest *Room
	var since time.Time
	var used bool
	for _, r := range h.list() {
		r.mu.Lock()
		empty, entered := r.empty, r.entered
		r.mu.Unlock()
		if !empty.IsZero() && (oldest == nil || used && !entered || used == entered && empty.Before(since)) {
			oldest, since, used = r, empty, entered
		}
	}
	if oldest == nil {
		return
	}
	oldest.mu.Lock()
	closed := oldest.close()
	oldest.mu.Unlock()
	if closed {
		h.forget(oldest)
	}
}

func (h *Hub) create(s Settings) *Room {
	h.mu.Lock()
	full := len(h.rooms) >= maxRooms
	h.mu.Unlock()
	if full {
		h.evict()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.rooms) >= maxRooms {
		return nil
	}
	for {
		id := make([]byte, 6)
		for i := range id {
			id[i] = roomChars[rand.IntN(len(roomChars))]
		}
		if h.rooms[string(id)] == nil {
			r := newRoom(string(id), h.lib, s, time.Now)
			h.rooms[r.id] = r
			return r
		}
	}
}

func (h *Hub) sweep() {
	for _, r := range h.list() {
		if r.sweep() {
			h.forget(r)
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// token returns the secret of this browser and makes one if necessary.
func token(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie(cookieName); err == nil && len(c.Value) == 26 {
		return c.Value
	}
	t := crand.Text()
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: t, Path: "/", MaxAge: 365 * 24 * 3600, HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: r.Header.Get("X-Forwarded-Proto") == "https"})
	return t
}

func (h *Hub) handler() http.Handler {
	mux := http.NewServeMux()
	web, _ := fs.Sub(webFiles, "web")
	page := func(w http.ResponseWriter, r *http.Request) {
		token(w, r)
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, web, "index.html")
	}
	mux.HandleFunc("GET /{$}", page)
	mux.HandleFunc("GET /r/{room}", page)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok " + version + "\n")) })
	mux.Handle("GET /web/", http.StripPrefix("/web/", noCache(http.FileServerFS(web))))
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) { http.ServeFileFS(w, r, web, "icon.svg") })
	mux.HandleFunc("GET /pics/{set}/{file}", func(w http.ResponseWriter, r *http.Request) {
		dir, file := h.lib.pics[r.PathValue("set")], r.PathValue("file")
		if ext := path.Ext(file); dir == nil || ext != ".webp" && ext != ".png" && ext != ".jpg" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "private, max-age=604800")
		http.ServeFileFS(w, r, dir, file)
	})
	mux.HandleFunc("GET /api/sets", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, map[string]any{"sets": h.lib.sets, "version": version, "home": os.Getenv("HOME_URL")})
	})
	mux.HandleFunc("POST /api/rooms", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/json" { // a form of another site can not send this type
			writeJSON(w, 415, map[string]string{"error": "action"})
			return
		}
		s := defaultSettings(h.lib)
		var saved Settings
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, maxMessage)).Decode(&saved) == nil && saved.check(h.lib) == nil {
			s = saved // the last settings of this host
		}
		room := h.create(s)
		if room == nil {
			writeJSON(w, 503, map[string]string{"error": "full"})
			return
		}
		writeJSON(w, 201, map[string]string{"room": room.id})
	})
	mux.HandleFunc("GET /ws/{room}", h.socket)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", csp)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		mux.ServeHTTP(w, r)
	})
}

func noCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		next.ServeHTTP(w, r)
	})
}

// Close codes that the page understands.
const (
	closeNoRoom = 4404
	closeKicked = 4403
	closeFull   = 4429
)

func (h *Hub) socket(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(cookieName)
	if err != nil || len(c.Value) != 26 {
		http.Error(w, "open the page first", http.StatusForbidden)
		return
	}
	defer h.conns.Add(-1)
	if h.conns.Add(1) > maxSockets {
		http.Error(w, "full", http.StatusServiceUnavailable) // the page tries again
		return
	}
	ws, err := websocket.Accept(w, r, nil) // refuses other origins
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(maxMessage)
	room := h.room(r.PathValue("room"))
	if room == nil {
		ws.Close(closeNoRoom, "no room")
		return
	}
	var hello Action // the first message has the name: it must not be in the URL, which proxies write to their logs
	first, stop := context.WithTimeout(r.Context(), 10*time.Second)
	_, data, err := ws.Read(first)
	stop()
	if err != nil || json.Unmarshal(data, &hello) != nil || hello.Type != "hello" {
		return
	}
	player, link, err := room.connect(c.Value, hello.Name)
	if err == errGone {
		ws.Close(closeNoRoom, "no room")
		return
	}
	if err != nil {
		ws.Close(closeFull, "full")
		return
	}
	defer room.disconnect(player, link)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	errs := make(chan string, 4)
	go func() { // the only writer
		defer cancel()
		ping := time.NewTicker(pingEvery)
		defer ping.Stop()
		write := func(msg []byte) bool {
			ctx, done := context.WithTimeout(ctx, 10*time.Second)
			defer done()
			return ws.Write(ctx, websocket.MessageText, msg) == nil
		}
		for {
			select {
			case msg, ok := <-link.out:
				if !ok {
					if link.kicked {
						ws.Close(closeKicked, "kicked")
					}
					return
				}
				if !write(msg) {
					return
				}
			case code := <-errs:
				msg, _ := json.Marshal(map[string]string{"type": "error", "error": code})
				if !write(msg) {
					return
				}
			case <-ping.C:
				ctx, done := context.WithTimeout(ctx, 10*time.Second)
				err := ws.Ping(ctx)
				done()
				if err != nil {
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()

	tokens, last := 30.0, time.Now()
	for {
		_, data, err := ws.Read(ctx)
		if err != nil {
			return
		}
		now := time.Now()
		tokens, last = min(30, tokens+now.Sub(last).Seconds()*10), now
		if tokens--; tokens < 0 {
			return // no person clicks so fast
		}
		var a Action
		if json.Unmarshal(data, &a) != nil {
			return
		}
		if err := room.do(player, a); err != nil {
			select {
			case errs <- err.Error():
			default:
			}
		}
	}
}

func main() {
	addr := flag.String("listen", ":8080", "address")
	dirs := flag.String("data", os.Getenv("DATA_DIRS"), "more data directories, separated by commas")
	show := flag.Bool("version", false, "print the version and stop")
	flag.Parse()
	if *show {
		fmt.Println(version)
		return
	}
	own, _ := fs.Sub(ownData, "data")
	sources := []fs.FS{own}
	for dir := range strings.SplitSeq(*dirs, ",") {
		if dir != "" {
			sources = append(sources, os.DirFS(dir))
		}
	}
	lib, err := loadLibrary(sources...)
	if err != nil {
		log.Fatal(err)
	}
	h := &Hub{lib: lib, rooms: map[string]*Room{}}
	go func() {
		for range time.Tick(time.Minute) {
			h.sweep()
		}
	}()
	srv := &http.Server{Addr: *addr, Handler: h.handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 32 << 10}
	stop, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go func() {
		<-stop.Done()
		srv.Close() // open games are only in the memory
	}()
	log.Printf("codenames-teams %s: %d card sets, listening on %s", version, len(lib.sets), *addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
