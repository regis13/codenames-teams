package main

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func testServer(t *testing.T) *httptest.Server {
	own, _ := fs.Sub(ownData, "data")
	lib, err := loadLibrary(own) // also makes sure that the sets of this repository are correct
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer((&Hub{lib: lib, rooms: map[string]*Room{}}).handler())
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
	if res.StatusCode != 200 || !strings.Contains(body, "app.js") || res.Header.Get("Content-Security-Policy") == "" {
		t.Fatal(res.Status)
	}
	if k := res.Cookies(); len(k) != 1 || !k[0].HttpOnly || k[0].SameSite != http.SameSiteLaxMode {
		t.Fatal(k)
	}
	var v struct{ Sets []Set }
	_, body = get("/api/sets")
	if json.Unmarshal([]byte(body), &v); len(v.Sets) < 3 {
		t.Fatal(body)
	}
	for path, want := range map[string]int{"/web/app.js": 200, "/healthz": 200, "/pics/drawings/set.txt": 404, "/pics/nope/a.webp": 404, "/pics/drawings/..%2f..%2fwords%2fru-basic.webp": 400, "/x": 404} {
		if res, _ := get(path); res.StatusCode != want {
			t.Errorf("%s: %d", path, res.StatusCode)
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
		return websocket.Dial(ctx, s.URL+"/ws/"+room+"?name=Ira", &websocket.DialOptions{HTTPClient: c, HTTPHeader: h})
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
