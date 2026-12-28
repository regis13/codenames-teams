// codenames-teams is a server for a word game of two teams in the browser: captains, hints, agreement of the team, timer.
package main

import (
	"bytes"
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
	"net"
	"net/http"
	"net/netip"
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

// The page: "npm run build" in web/ makes it. Without it the program and its tests can be built, but there is no page.
//
//go:embed all:web/dist
var webFiles embed.FS

//go:embed data
var ownData embed.FS

var version = "dev"

const (
	maxRooms   = 300
	maxSockets = 300 // connections of all rooms together
	maxAddress = 60  // connections from one address: a family or a dormitory
	sockBuffer = 32 << 10
	maxEmpty   = 20 // empty rooms that one address made; more of them push out its own rooms, not the rooms of others
	maxCreate  = 50 // requests for a new room at the same time; each can hold maxMessage
	maxMessage = 64 << 10
	pingEvery  = 15 * time.Second
	cookieName = "codenames-player"
	csp        = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; " +
		"manifest-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
)

type Hub struct {
	web    fs.FS // the built page
	lib    atomic.Pointer[Library]
	mu     sync.Mutex
	rooms  map[string]*Room
	making sync.Mutex // one new room at a time
	proxy  bool       // trust X-Forwarded-For

	count sync.Mutex
	conns int
	from  map[string]int // connections of each address
}

func newHub(lib *Library) *Hub {
	web, _ := fs.Sub(webFiles, "web/dist")
	h := &Hub{rooms: map[string]*Room{}, web: web}
	h.lib.Store(lib)
	return h
}

// use gives a new library to the start page and to all rooms.
func (h *Hub) use(lib *Library) {
	lib.id = h.lib.Load().id + 1
	h.lib.Store(lib) // first: a room that is made now has the new library or is already in the list
	for _, r := range h.list() {
		r.use(lib)
	}
}

// enter counts a connection; leave must follow if the answer is true.
func (h *Hub) enter(address string) bool {
	h.count.Lock()
	defer h.count.Unlock()
	if h.conns >= maxSockets || h.from[address] >= maxAddress {
		return false
	}
	if h.from == nil {
		h.from = map[string]int{}
	}
	h.conns++
	h.from[address]++
	return true
}

func (h *Hub) leave(address string) {
	h.count.Lock()
	defer h.count.Unlock()
	h.conns--
	if h.from[address]--; h.from[address] == 0 {
		delete(h.from, address)
	}
}

// address is the key for the connection limit: the IPv4 address or the /64 network of an IPv6 client.
// Only behind a proxy that always adds the client to X-Forwarded-For the last entry of this header is used.
func (h *Hub) address(r *http.Request) string {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if list := r.Header.Values("X-Forwarded-For"); h.proxy && len(list) > 0 {
		all := strings.Split(list[len(list)-1], ",")
		if last := strings.TrimSpace(all[len(all)-1]); isAddress(last) {
			host = last
		}
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	if ip = ip.Unmap().WithZone(""); ip.Is6() {
		return netip.PrefixFrom(ip, 64).Masked().String()
	}
	return ip.String()
}

func isAddress(s string) bool {
	_, err := netip.ParseAddr(s)
	return err == nil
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

// evict removes one empty room. The order: rooms that nobody entered in enterTime, rooms that everybody left,
// new rooms, whose host is perhaps on the way. In each group the room goes that is empty for the longest time.
func (h *Hub) evict(rooms []*Room) {
	var oldest *Room
	var since time.Time
	var group int
	for _, r := range rooms {
		r.mu.Lock()
		empty, n := r.empty, 0
		if r.entered {
			n = 1
		} else if r.now().Sub(empty) < enterTime {
			n = 2
		}
		r.mu.Unlock()
		if !empty.IsZero() && (oldest == nil || n < group || n == group && empty.Before(since)) {
			oldest, since, group = r, empty, n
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

func (h *Hub) create(s Settings, from string) *Room {
	h.making.Lock()
	defer h.making.Unlock()
	all := h.list()
	own := slices.DeleteFunc(slices.Clone(all), func(r *Room) bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.from != from || r.empty.IsZero()
	})
	if len(own) >= maxEmpty {
		h.evict(own)
	} else if len(all) >= maxRooms {
		h.evict(all)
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
			lib := h.lib.Load() // perhaps not the library that checked the settings
			s.Sets = lib.known(s.Kind, s.Sets)
			r := newRoom(string(id), lib, s, time.Now)
			r.from = from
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
		return strings.Clone(c.Value) // not a part of the complete Cookie header, which would stay in the memory
	}
	t := crand.Text()
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: t, Path: "/", MaxAge: 365 * 24 * 3600, HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: r.Header.Get("X-Forwarded-Proto") == "https"})
	return t
}

func (h *Hub) handler() http.Handler {
	mux := http.NewServeMux()
	index, err := fs.ReadFile(h.web, "index.html")
	if err != nil {
		index = []byte("The page is not built: npm run build in web/")
	}
	page := func(w http.ResponseWriter, r *http.Request) {
		token(w, r)
		// The components make their style tags in the browser. Each page load has its own nonce for them.
		nonce := crand.Text()
		w.Header().Set("Content-Security-Policy", strings.Replace(csp, "style-src 'self'", "style-src 'self' 'nonce-"+nonce+"'", 1))
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(bytes.ReplaceAll(index, []byte("__NONCE__"), []byte(nonce)))
	}
	mux.HandleFunc("GET /{$}", page)
	mux.HandleFunc("GET /r/{room}", page)
	mux.HandleFunc("GET /rules", page)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok " + version + "\n")) })
	mux.HandleFunc("GET /web/assets/{file}", h.asset)
	icon := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, h.web, "icon.svg")
	}
	mux.HandleFunc("GET /web/icon.svg", icon)
	mux.HandleFunc("GET /favicon.ico", icon)
	mux.HandleFunc("GET /pics/{set}/{file}", func(w http.ResponseWriter, r *http.Request) {
		dir, file := h.lib.Load().pics[r.PathValue("set")], r.PathValue("file")
		if ext := path.Ext(file); dir == nil || ext != ".webp" && ext != ".png" && ext != ".jpg" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "private, max-age=604800")
		http.ServeFileFS(w, r, dir, file)
	})
	mux.HandleFunc("GET /api/sets", func(w http.ResponseWriter, _ *http.Request) {
		lib := h.lib.Load()
		writeJSON(w, 200, map[string]any{"sets": lib.sets, "lib": lib.id, "version": version, "home": os.Getenv("HOME_URL")})
	})
	creating := make(chan struct{}, maxCreate)
	mux.HandleFunc("POST /api/rooms", func(w http.ResponseWriter, r *http.Request) {
		select {
		case creating <- struct{}{}:
			defer func() { <-creating }()
		default:
			w.Header().Set("Connection", "close") // do not wait for the body
			writeJSON(w, 503, map[string]string{"error": "full"})
			return
		}
		if r.Header.Get("Content-Type") != "application/json" { // a form of another site can not send this type
			writeJSON(w, 415, map[string]string{"error": "action"})
			return
		}
		lib := h.lib.Load()
		s := defaultSettings(lib)
		saved := s // a setting that the browser does not know yet keeps its default
		saved.Sets, saved.Levels = slices.Clone(s.Sets), slices.Clone(s.Levels)
		err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxMessage)).Decode(&saved)
		saved.Sets = lib.known(saved.Kind, saved.Sets)
		if err == nil && saved.check(lib) == nil {
			s = saved // the last settings of this host
		}
		room := h.create(s, h.address(r))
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

// asset gives a script or a style of the page. Its name has a checksum of the content, so the browser never asks again.
// The build also makes a compressed copy of each file.
func (h *Hub) asset(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	kind := map[string]string{".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8"}[path.Ext(file)]
	name := "assets/" + file
	if _, err := fs.Stat(h.web, name); kind == "" || err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("Vary", "Accept-Encoding")
	if _, err := fs.Stat(h.web, name+".gz"); err == nil && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		name += ".gz"
	}
	http.ServeFileFS(w, r, h.web, name)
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
	from := h.address(r)
	if !h.enter(from) {
		http.Error(w, "full", http.StatusServiceUnavailable) // the page tries again
		return
	}
	defer h.leave(from)
	ws, err := websocket.Accept(w, r, nil) // refuses other origins
	if err != nil {
		return
	}
	defer ws.CloseNow()
	if tcp, ok := r.Context().Value(tcpKey{}).(*net.TCPConn); ok {
		tcp.SetLinger(0) // the kernel does not keep unsent data after the end of the connection
	}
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
	player, link, err := room.connect(strings.Clone(c.Value), hello.Name)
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

type tcpKey struct{}

// newServer has limits for slow clients. The timeouts end at the upgrade to a WebSocket, which has its own.
func newServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{Addr: addr, Handler: handler, MaxHeaderBytes: 32 << 10,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 30 * time.Second,
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			if tcp, ok := c.(*net.TCPConn); ok { // the memory of the kernel also counts in the limit of the container
				tcp.SetWriteBuffer(sockBuffer)
				tcp.SetReadBuffer(sockBuffer)
			}
			return context.WithValue(ctx, tcpKey{}, c)
		}}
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
	h := newHub(lib)
	h.proxy = os.Getenv("BEHIND_PROXY") == "1"
	go func() {
		for range time.Tick(time.Minute) {
			h.sweep()
		}
	}()
	stop, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if db := os.Getenv("WORDS_DB"); db != "" {
		config, err := wordsConfig(db)
		if err != nil {
			log.Fatal(err)
		}
		go h.followWords(stop, config, os.Getenv("WORDS_DB_PASSWORD_FILE"), lib)
	}
	srv := newServer(*addr, h.handler())
	go func() {
		<-stop.Done()
		srv.Close() // open games are only in the memory
	}()
	log.Printf("codenames-teams %s: %d card sets, listening on %s", version, len(lib.sets), *addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
