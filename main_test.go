package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
)

func testServer(t *testing.T) *httptest.Server {
	own, _ := fs.Sub(ownData, "data")
	lib, err := loadLibrary(own) // also makes sure that the sets of this repository are correct
	if err != nil {
		t.Fatal(err)
	}
	h := newHub(lib)
	h.web = fstest.MapFS{ // the tests do not need the build of the page
		"index.html":            {Data: []byte(`<meta name="csp-nonce" content="__NONCE__"><script src="/web/assets/app-1a2b.js">`)},
		"icon.svg":              {Data: []byte("<svg/>")},
		"assets/app-1a2b.js":    {Data: []byte("plain")},
		"assets/app-1a2b.js.gz": {Data: []byte("packed")},
	}
	s := httptest.NewServer(h.handler())
	t.Cleanup(s.Close)
	return s
}

func browser() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar}
}

func createRoom(t *testing.T, c *http.Client, url, body string) string {
	t.Helper()
	res, err := c.Post(url+"/api/rooms", "application/json", strings.NewReader(body))
	if err != nil || res.StatusCode != 201 {
		t.Fatal(err, res)
	}
	defer res.Body.Close()
	var v struct{ Room string }
	json.NewDecoder(res.Body).Decode(&v)
	return v.Room
}

func TestPagesAndFiles(t *testing.T) {
	s := testServer(t)
	c := browser()
	get := func(path string) (*http.Response, string) {
		res, err := c.Get(s.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, string(b)
	}
	res, body := get("/r/abcdef")
	nonce := func(res *http.Response, body string) string {
		_, rest, _ := strings.Cut(res.Header.Get("Content-Security-Policy"), "style-src 'self' 'nonce-")
		n, _, _ := strings.Cut(rest, "'")
		if len(n) < 20 || !strings.Contains(body, `content="`+n+`"`) {
			t.Fatal("no nonce: ", res.Header, body)
		}
		return n
	}
	if res.StatusCode != 200 || !strings.Contains(body, "app-1a2b.js") || strings.Contains(res.Header.Get("Content-Security-Policy"), "unsafe") {
		t.Fatal(res.Status, res.Header)
	}
	if again, body2 := get("/r/abcdef"); nonce(res, body) == nonce(again, body2) {
		t.Fatal("two page loads have the same nonce")
	}
	if k := res.Cookies(); len(k) != 1 || !k[0].HttpOnly || k[0].SameSite != http.SameSiteLaxMode {
		t.Fatal(k)
	}
	var v struct{ Sets []Set }
	_, body = get("/api/sets")
	if json.Unmarshal([]byte(body), &v); len(v.Sets) < 3 {
		t.Fatal(body)
	}
	for path, want := range map[string]int{"/web/assets/app-1a2b.js": 200, "/web/assets/app-1a2b.js.gz": 404, "/web/assets/": 404, "/web/": 404, "/web/index.html": 404, "/web/icon.svg": 200, "/favicon.ico": 200, "/healthz": 200, "/rules": 200, "/pics/drawings/set.txt": 404, "/pics/nope/a.webp": 404, "/pics/drawings/..%2f..%2fwords%2fru-basic.webp": 400, "/x": 404} {
		if res, _ := get(path); res.StatusCode != want {
			t.Errorf("%s: %d", path, res.StatusCode)
		}
	}
	for encoding, want := range map[string]string{"gzip, br": "packed", "identity": "plain"} {
		req, _ := http.NewRequest("GET", s.URL+"/web/assets/app-1a2b.js", nil)
		req.Header.Set("Accept-Encoding", encoding)
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if string(b) != want || (res.Header.Get("Content-Encoding") == "gzip") != (want == "packed") || !strings.Contains(res.Header.Get("Cache-Control"), "immutable") || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/javascript") {
			t.Error(encoding, string(b), res.Header)
		}
	}
	for _, set := range v.Sets {
		if set.Kind == "pictures" {
			if res, _ := get("/pics/" + set.Some[0]); res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/webp" {
				t.Error(set.ID, res.Status, res.Header.Get("Content-Type"))
			}
		}
	}
	if res, _ := c.Post(s.URL+"/api/rooms", "text/plain", strings.NewReader("{}")); res.StatusCode != 415 {
		t.Error("a form of another site can make a room")
	}
}

func TestSocket(t *testing.T) {
	s := testServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c := browser()
	dial := func(c *http.Client, room, origin string) (*websocket.Conn, *http.Response, error) {
		h := http.Header{}
		if origin != "" {
			h.Set("Origin", origin)
		}
		return websocket.Dial(ctx, s.URL+"/ws/"+room, &websocket.DialOptions{HTTPClient: c, HTTPHeader: h})
	}
	room := createRoom(t, c, s.URL, `{"kind":"words","sets":["uk-basic"],"rows":6,"cols":6,"autoCards":true,"hintMode":"text"}`)
	if _, res, err := dial(c, room, ""); err == nil || res.StatusCode != 403 {
		t.Fatal("a browser without the page can connect")
	}
	c.Get(s.URL + "/")
	if _, res, err := dial(c, room, "https://evil.example"); err == nil || res.StatusCode != 403 {
		t.Fatal("another site can connect")
	}
	ws, _, err := dial(c, "zzzzzz", s.URL)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = ws.Read(ctx); websocket.CloseStatus(err) != closeNoRoom {
		t.Fatal(err)
	}
	ws, _, err = dial(c, room, s.URL)
	if err != nil {
		t.Fatal(err)
	}
	ws.Write(ctx, websocket.MessageText, []byte(`{"type":"hello","name":"Ira"}`))
	read := func() (v struct {
		stateView
		Error string
	}) {
		t.Helper()
		_, b, err := ws.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		json.Unmarshal(b, &v)
		return v
	}
	if v := read(); v.Players[0].Name != "Ira" || v.Settings.Rows != 6 || v.Settings.HintMode != "text" || v.Host != v.You {
		t.Fatalf("%+v", v)
	}
	ws.Write(ctx, websocket.MessageText, []byte(`{"type":"start"}`))
	if v := read(); v.Type != "error" || v.Error != "need-captain" {
		t.Fatalf("%+v", v)
	}
	ws.Write(ctx, websocket.MessageText, []byte(`{"type":"captain","team":"red"}`))
	if v := read(); !v.Players[0].Captain {
		t.Fatalf("%+v", v)
	}
}

func TestLimits(t *testing.T) {
	lib := testLibrary(t, 60)
	h := newHub(lib)
	set := defaultSettings(lib)
	used := h.create(set, "a")
	p, c, _ := used.connect("a", "a")
	left := h.create(set, "b")
	q, d, _ := left.connect("b", "b")
	left.disconnect(q, d)
	for range 2 * maxRooms { // one client who makes many rooms pushes out only the own ones
		if h.create(set, "x") == nil {
			t.Fatal("full")
		}
	}
	if len(h.rooms) != maxEmpty+2 || h.room(used.id) == nil || h.room(left.id) == nil {
		t.Fatal(len(h.rooms), h.room(used.id), h.room(left.id))
	}
	later := time.Now().Add(unusedTime + time.Second)
	for _, r := range h.rooms {
		r.now = func() time.Time { return later }
	}
	h.sweep()
	if len(h.rooms) != 2 {
		t.Fatal(len(h.rooms))
	}
	used.disconnect(p, c)
	later = later.Add(roomTime + time.Second)
	h.sweep()
	if _, _, err := used.connect("a", "a"); len(h.rooms) != 0 || err != errGone {
		t.Fatal(len(h.rooms), err)
	}

	s := httptest.NewServer(h.handler())
	defer s.Close()
	b := browser()
	b.Get(s.URL + "/")
	h.conns = maxSockets
	if res, err := b.Get(s.URL + "/ws/abcdef"); err != nil || res.StatusCode != 503 {
		t.Fatal(res, err)
	}
	h.conns = 0
	for i := range maxAddress + 1 {
		if h.enter("a") != (i < maxAddress) {
			t.Fatal(i)
		}
	}
	if !h.enter("b") {
		t.Fatal("one address stops another one")
	}
	h.leave("b")
	for range maxAddress {
		h.leave("a")
	}
	if h.conns != 0 || len(h.from) != 0 {
		t.Fatal(h.conns, h.from)
	}
}

func TestEvictSparesNewRooms(t *testing.T) {
	lib := testLibrary(t, 60)
	h := newHub(lib)
	set := defaultSettings(lib)
	for i := range maxRooms - 1 { // clients with many addresses make rooms and enter each of them once
		r := h.create(set, fmt.Sprint(i/10))
		p, c, _ := r.connect("a", "a")
		r.disconnect(p, c)
	}
	friend := h.create(set, "friend")
	for i := range 100 {
		h.create(set, fmt.Sprint("y", i))
	}
	if h.room(friend.id) == nil || len(h.rooms) != maxRooms {
		t.Fatal("the new room is gone before its host comes", len(h.rooms))
	}
	later := time.Now().Add(enterTime)
	for _, r := range h.rooms {
		r.now = func() time.Time { return later }
	}
	h.create(set, "z")
	if h.room(friend.id) != nil {
		t.Fatal("a room that nobody entered must go first")
	}
}

func TestManyRoomsAtTheSameTime(t *testing.T) {
	lib := testLibrary(t, 60)
	h := newHub(lib)
	set := defaultSettings(lib)
	for i := range maxRooms {
		h.create(set, fmt.Sprint(i/10))
	}
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			if h.create(set, fmt.Sprint(i)) == nil {
				t.Error("full")
			}
		})
	}
	wg.Wait()
}

func TestSlowRequestEnds(t *testing.T) {
	srv := newServer("", (newHub(testLibrary(t, 60))).handler())
	srv.ReadTimeout = time.Second
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(l)
	defer srv.Close()
	c, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(c, "POST /api/rooms HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nContent-Length: 60000\r\n\r\n{")
	time.Sleep(50 * time.Millisecond)
	for range maxCreate - 1 { // the same from many clients
		d, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		io.WriteString(d, "POST /api/rooms HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nContent-Length: 60000\r\n\r\n{")
	}
	time.Sleep(100 * time.Millisecond)
	if res, err := http.Post("http://"+l.Addr().String()+"/api/rooms", "application/json", strings.NewReader("{}")); err != nil || res.StatusCode != 503 {
		t.Fatal(res, err)
	}
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.ReadAll(c); err != nil {
		t.Fatal("the server waits for the body: ", err)
	}
}

func TestAddress(t *testing.T) {
	for _, c := range []struct {
		proxy               bool
		remote, header, key string
	}{
		{false, "192.0.2.1:5", "198.51.100.7", "192.0.2.1"}, // without a proxy the header is an invention of the client
		{true, "192.0.2.1:5", "203.0.113.9, 198.51.100.7", "198.51.100.7"},
		{true, "192.0.2.1:5", "nonsense", "192.0.2.1"},
		{true, "192.0.2.1:5", "", "192.0.2.1"},
		{true, "192.0.2.1:5", "::ffff:198.51.100.7", "198.51.100.7"},
		{false, "[2001:db8:1:2:aaaa::1]:5", "", "2001:db8:1:2::/64"},
		{true, "192.0.2.1:5", "2001:db8:1:2:bbbb::9", "2001:db8:1:2::/64"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.header != "" {
			r.Header.Set("X-Forwarded-For", c.header)
		}
		if got := (&Hub{proxy: c.proxy}).address(r); got != c.key {
			t.Errorf("%+v: %s", c, got)
		}
	}
}

func TestSavedSettings(t *testing.T) {
	hub := newHub(testLibrary(t, 60))
	s := httptest.NewServer(hub.handler())
	defer s.Close()
	settings := func(body string) Settings {
		t.Helper()
		return hub.rooms[createRoom(t, browser(), s.URL, body)].settings
	}
	first := settings("{}")
	if len(first.Sets) != 1 || len(first.Levels) != 3 || first.Mix != "natural" || !first.Themes {
		t.Fatalf("%+v", first)
	}
	// saved by an earlier version, with a set that does not exist now: only this set is forgotten
	old := settings(`{"kind":"words","sets":["gone","` + first.Sets[0] + `"],"rows":6,"cols":6,"autoCards":true,"hintMode":"text"}`)
	if old.Rows != 6 || old.HintMode != "text" || len(old.Sets) != 1 || old.Sets[0] != first.Sets[0] || len(old.Levels) != 3 {
		t.Fatalf("%+v", old)
	}
	if only := settings(`{"sets":["gone"],"rows":4}`); only.Rows != 4 || len(only.Sets) != 1 || only.Sets[0] != first.Sets[0] {
		t.Fatalf("%+v", only)
	}
	if bad := settings(`{"rows":4,"cols":"x"}`); bad.Rows != 5 {
		t.Fatalf("%+v", bad)
	}
}
